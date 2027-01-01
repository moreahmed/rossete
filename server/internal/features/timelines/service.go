package timelines

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"rossete/internal/features/accounts"
	"rossete/internal/features/cards"
	"rossete/internal/features/worlds"
	"time"
)

type WorldAccess interface {
	Get(context.Context, string) (worlds.World, error)
	GetMembership(context.Context, string, string) (worlds.Membership, error)
}
type CardAccess interface {
	GetCard(context.Context, accounts.Principal, string, string) (cards.Card, *cards.ServiceError)
}
type MediaAccess interface {
	ResolveContentMedia(context.Context, accounts.Principal, string, string) (bool, error)
}
type DocumentAccess interface {
	CanReadDocument(context.Context, accounts.Principal, string, string) (bool, error)
	CanWriteDocument(context.Context, accounts.Principal, string, string) (bool, error)
}
type Service struct {
	repo      *Repository
	worlds    WorldAccess
	cards     CardAccess
	media     MediaAccess
	documents DocumentAccess
}

func NewService(repo *Repository, w WorldAccess, c CardAccess, m MediaAccess, d DocumentAccess) *Service {
	return &Service{repo, w, c, m, d}
}
func (s *Service) authorize(ctx context.Context, a accounts.Principal, w string, write bool) *APIError {
	if a.AccountID == "" || (a.Status != "" && a.Status != accounts.StatusActive) {
		return problem(401, "unauthorized", "An active account is required.")
	}
	if !validID(w) {
		return problem(400, "invalid_id", "World ID must be a UUID.")
	}
	world, err := s.worlds.Get(ctx, w)
	if errors.Is(err, worlds.ErrWorldNotFound) {
		return missing()
	}
	if err != nil {
		return unavailable()
	}
	if world.Status != worlds.StatusActive {
		return missing()
	}
	member, err := s.worlds.GetMembership(ctx, w, a.AccountID)
	if err != nil && !errors.Is(err, worlds.ErrMembershipNotFound) {
		return unavailable()
	}
	owner := a.AccountID == world.OwnerAccountID || a.PlatformRole == accounts.RoleSuperAdmin
	active := err == nil && member.Status == worlds.MembershipActive
	if !owner && !active {
		return missing()
	}
	if write && !owner && member.RoleID != worlds.RoleOwner && member.RoleID != worlds.RoleAdmin && member.RoleID != worlds.RoleEditor {
		return problem(403, "forbidden", "You do not have permission to edit timelines.")
	}
	return nil
}
func (s *Service) embedded(ctx context.Context, q queryer, a accounts.Principal, w, id, doc string, write bool) *APIError {
	if doc == "" {
		return nil
	}
	if !validID(doc) {
		return problem(400, "invalid_document_id", "Document ID must be a UUID.")
	}
	if s.documents == nil {
		return unavailable()
	}
	var ok bool
	var err error
	if write {
		readable, readErr := s.documents.CanReadDocument(ctx, a, w, doc)
		if readErr != nil {
			return unavailable()
		}
		if !readable {
			return missing()
		}
		ok, err = s.documents.CanWriteDocument(ctx, a, w, doc)
	} else {
		ok, err = s.documents.CanReadDocument(ctx, a, w, doc)
	}
	if err != nil {
		return unavailable()
	}
	if !ok {
		return missing()
	}
	err = q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM document_content_blocks WHERE world_id=$1 AND document_id=$2 AND type='timeline' AND schema_version=1 AND data->'config'->>'timelineId'=$3)`, w, doc, id).Scan(&ok)
	if err != nil {
		return unavailable()
	}
	if !ok {
		return missing()
	}
	return nil
}
func (s *Service) project(ctx context.Context, a accounts.Principal, w string, e Entry) (Entry, *APIError) {
	ids := []string{}
	for _, id := range e.CardIDs {
		if s.cards == nil {
			return e, unavailable()
		}
		_, err := s.cards.GetCard(ctx, a, w, id)
		if err != nil {
			if err.Status >= 500 {
				return e, unavailable()
			}
			continue
		}
		ids = append(ids, id)
	}
	e.CardIDs = ids
	if e.ImageMediaID != nil {
		if s.media == nil {
			return e, unavailable()
		}
		ok, err := s.media.ResolveContentMedia(ctx, a, w, *e.ImageMediaID)
		if err != nil {
			return e, unavailable()
		}
		if !ok {
			e.ImageMediaID = nil
		}
	}
	return e, nil
}
func (s *Service) references(ctx context.Context, q queryer, a accounts.Principal, w string, e Entry) *APIError {
	// Lock lifecycle rows until commit, then use canonical services for visibility.
	ids := append([]string{}, e.CardIDs...)
	for _, id := range ids {
		var version int
		if err := q.QueryRowContext(ctx, `SELECT version FROM cards WHERE world_id=$1 AND id=$2 AND status='active' FOR SHARE`, w, id).Scan(&version); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return invalid("cardIds", "Choose active, readable Cards in this World.")
			}
			return unavailable()
		}
		if s.cards == nil {
			return unavailable()
		}
		_, err := s.cards.GetCard(ctx, a, w, id)
		if err != nil {
			if err.Status >= 500 {
				return unavailable()
			}
			return invalid("cardIds", "Choose active, readable Cards in this World.")
		}
	}
	if e.ImageMediaID != nil {
		var version int
		err := q.QueryRowContext(ctx, `SELECT version FROM media_assets WHERE world_id=$1 AND id=$2 AND status='active' FOR SHARE`, w, *e.ImageMediaID).Scan(&version)
		if errors.Is(err, sql.ErrNoRows) {
			return invalid("imageMediaId", "Choose an active image from this World.")
		}
		if err != nil || s.media == nil {
			return unavailable()
		}
		ok, err := s.media.ResolveContentMedia(ctx, a, w, *e.ImageMediaID)
		if err != nil {
			return unavailable()
		}
		if !ok {
			return invalid("imageMediaId", "Choose an active image from this World.")
		}
	}
	return nil
}
func patch(dst any, object map[string]json.RawMessage, allowed ...string) *APIError {
	if len(object) == 0 {
		return problem(400, "invalid_json", "Provide a nonempty JSON object.")
	}
	keys := map[string]bool{}
	for _, k := range allowed {
		keys[k] = true
	}
	raw, _ := json.Marshal(dst)
	var current map[string]json.RawMessage
	json.Unmarshal(raw, &current)
	for k, v := range object {
		if !keys[k] {
			return problem(400, "unknown_field", "Unknown or immutable field: "+k)
		}
		if string(v) == "null" && k != "description" && k != "imageMediaId" && k != "color" && k != "icon" {
			return invalid(k, "This field cannot be null.")
		}
		current[k] = v
	}
	raw, _ = json.Marshal(current)
	fresh := reflect.New(reflect.ValueOf(dst).Elem().Type())
	if err := json.Unmarshal(raw, fresh.Interface()); err != nil {
		return problem(400, "invalid_json", "A field has the wrong JSON type.")
	}
	reflect.ValueOf(dst).Elem().Set(fresh.Elem())
	return nil
}
func precondition(match string, v int) *APIError {
	if match == "" {
		return problem(428, "precondition_required", "Reload the latest resource before saving.")
	}
	if match != etag(v) {
		return problem(412, "precondition_failed", "This timeline has changed. Reload before retrying; your draft can be retained.")
	}
	return nil
}

type mutation struct {
	World, Timeline, Entry, Document, Match, Key, Correlation string
	Method, Resource                                          string
	Object                                                    map[string]json.RawMessage
}
type result struct {
	Value   any
	Version int
	Status  int
}

func (s *Service) mutate(ctx context.Context, a accounts.Principal, in mutation) (out result, api *APIError) {
	if api = validateInput(in.Object, in.Resource, in.Method); api != nil && in.Method != "DELETE" {
		return
	}
	if api = s.authorize(ctx, a, in.World, true); api != nil {
		return
	}
	for _, id := range []string{in.Timeline, in.Entry, in.Document, in.Key} {
		if id != "" && !validID(id) {
			return out, problem(400, "invalid_id", "Resource IDs and idempotency keys must be UUIDs.")
		}
	}
	request, _ := json.Marshal(in.Object)
	scope := in.Resource + ":" + in.Timeline
	err := s.repo.transact(ctx, func(tx *sql.Tx) error {
		out = result{Status: 200}
		create := in.Method == "POST"
		remove := in.Method == "DELETE"
		now := time.Now().UTC()
		if in.Timeline != "" {
			if e := s.embedded(ctx, tx, a, in.World, in.Timeline, in.Document, true); e != nil {
				return e
			}
		}
		if create && in.Key != "" {
			if _, e := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, in.World+":"+a.AccountID+":"+in.Key); e != nil {
				return e
			}
			var stored []byte
			var same bool
			var version int
			err := tx.QueryRowContext(ctx, `SELECT scope=$4 AND request=$5::jsonb,response,version FROM timeline_creation_keys WHERE world_id=$1 AND actor_id=$2 AND key=$3`, in.World, a.AccountID, in.Key, scope, string(request)).Scan(&same, &stored, &version)
			if err == nil {
				if !same {
					return problem(409, "idempotency_conflict", "This key was used for another request.")
				}
				if in.Resource == "entry" {
					var entry Entry
					if err := json.Unmarshal(stored, &entry); err != nil {
						return err
					}
					current, err := getTimeline(ctx, tx, in.World, in.Timeline, false)
					if err != nil {
						return err
					}
					var exists bool
					if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM timeline_entries WHERE world_id=$1 AND timeline_id=$2 AND id=$3 AND deleted_at IS NULL)`, in.World, in.Timeline, entry.ID).Scan(&exists); err != nil {
						return err
					}
					if !exists {
						return missing()
					}
					out = result{entry, current.Version, 201}
				} else {
					var timeline Timeline
					if err := json.Unmarshal(stored, &timeline); err != nil {
						return err
					}
					current, err := getTimeline(ctx, tx, in.World, timeline.ID, false)
					if err != nil {
						return err
					}
					out = result{current, current.Version, 201}
				}
				return nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		action := "timeline.updated"
		if in.Resource == "timeline" && create {
			t := Timeline{ID: uuid(), WorldID: in.World, CreatedAt: now, UpdatedAt: now, Version: 1, Eras: []Era{}}
			if e := patch(&t, in.Object, "name", "description", "timeMode", "calendar", "eras"); e != nil {
				return e
			}
			if e := validateTimeline(&t); e != nil {
				return e
			}
			if e := s.validatePreset(ctx, tx, in.World, t.Calendar); e != nil {
				return e
			}
			if err := saveTimeline(ctx, tx, t, a.AccountID, true); err != nil {
				return err
			}
			out = result{t, t.Version, 201}
			action = "timeline.created"
		} else {
			t, err := getTimeline(ctx, tx, in.World, in.Timeline, true)
			if err != nil {
				return err
			}
			if e := precondition(in.Match, t.Version); e != nil {
				return e
			}
			all, err := entries(ctx, tx, in.World, t.ID)
			if err != nil {
				return err
			}
			if in.Resource == "timeline" || in.Resource == "eras" {
				oldIDs := map[string]bool{}
				for _, era := range t.Eras {
					oldIDs[era.ID] = true
				}
				if remove {
					t.DeletedAt = &now
					action = "timeline.deleted"
				} else {
					allowed := []string{"name", "description", "timeMode", "calendar", "eras"}
					if in.Resource == "eras" {
						allowed = []string{"eras"}
					}
					if raw, ok := in.Object["eras"]; ok {
						var proposed []Era
						if json.Unmarshal(raw, &proposed) != nil {
							return invalid("eras", "Provide valid Eras.")
						}
						for _, era := range proposed {
							if era.ID != "" && !oldIDs[era.ID] {
								return invalid("eras", "Existing Era IDs must belong to this timeline; omit IDs for new Eras.")
							}
						}
					}
					if e := patch(&t, in.Object, allowed...); e != nil {
						return e
					}
					if e := validateTimeline(&t); e != nil {
						return e
					}
					if _, changed := in.Object["calendar"]; changed {
						if e := s.validatePreset(ctx, tx, in.World, t.Calendar); e != nil {
							return e
						}
					}
					for _, entry := range all {
						if e := validateEntry(t, &entry); e != nil {
							e.Status = 409
							e.Code = "incompatible_calendar_or_eras"
							return e
						}
					}
				}
				t.Version++
				t.UpdatedAt = now
				if err := saveTimeline(ctx, tx, t, a.AccountID, false); err != nil {
					return err
				}
				if !remove {
					for _, entry := range all {
						if err := saveEntry(ctx, tx, t, entry, a.AccountID, false); err != nil {
							return err
						}
					}
				}
				out = result{t, t.Version, 200}
				if in.Resource == "eras" {
					out.Value = map[string]any{"eras": t.Eras}
				}
			} else {
				if create && len(all) >= 10000 {
					return problem(413, "entry_limit", "A timeline supports at most 10000 active entries.")
				}
				e := Entry{ID: uuid(), TimelineID: t.ID, CreatedAt: now, UpdatedAt: now, Version: 1, CardIDs: []string{}}
				if !create {
					found := false
					for _, candidate := range all {
						if candidate.ID == in.Entry {
							e = candidate
							found = true
							break
						}
					}
					if !found {
						return missing()
					}
				}
				if remove {
					e.DeletedAt = &now
					action = "timeline_entry.deleted"
				} else {
					allowed := []string{"name", "description", "imageMediaId", "color", "icon", "cardIds", "displayOrder", "date", "startDate", "endDate"}
					if create {
						allowed = append(allowed, "kind")
					}
					if err := patch(&e, in.Object, allowed...); err != nil {
						return err
					}
					if err := validateEntry(t, &e); err != nil {
						return err
					}
					refs := e
					if !create {
						if _, changed := in.Object["cardIds"]; !changed {
							refs.CardIDs = nil
						}
						if _, changed := in.Object["imageMediaId"]; !changed {
							refs.ImageMediaID = nil
						}
					}
					if err := s.references(ctx, tx, a, in.World, refs); err != nil {
						return err
					}
					action = "timeline_entry.updated"
					if create {
						action = "timeline_entry.created"
					}
				}
				if !create {
					e.Version++
				}
				e.UpdatedAt = now
				if err := saveEntry(ctx, tx, t, e, a.AccountID, create); err != nil {
					return err
				}
				t.Version++
				t.UpdatedAt = now
				if err := saveTimeline(ctx, tx, t, a.AccountID, false); err != nil {
					return err
				}
				out = result{e, t.Version, 200}
				if create {
					out.Status = 201
				}
			}
			if remove {
				out.Status = 204
			}
		}
		resourceID := in.Timeline
		if t, ok := out.Value.(Timeline); ok {
			resourceID = t.ID
		}
		if err := audit(ctx, tx, in.World, resourceID, a.AccountID, action, in.Correlation); err != nil {
			return err
		}
		if create && in.Key != "" {
			response, _ := json.Marshal(out.Value)
			_, err := tx.ExecContext(ctx, `INSERT INTO timeline_creation_keys(world_id,actor_id,key,scope,request,response,version) VALUES($1,$2,$3,$4,$5,$6,$7)`, in.World, a.AccountID, in.Key, scope, string(request), string(response), out.Version)
			return err
		}
		return nil
	})
	if err != nil {
		return result{}, repositoryError(err)
	}
	if entry, ok := out.Value.(Entry); ok && out.Status != 204 {
		projected, err := s.project(ctx, a, in.World, entry)
		if err != nil {
			return result{}, err
		}
		out.Value = projected
	}
	return out, nil
}
func (s *Service) validatePreset(ctx context.Context, q queryer, w string, c Calendar) *APIError {
	if c.PresetID == nil {
		return nil
	}
	for _, p := range builtins() {
		if p.ID == *c.PresetID {
			return nil
		}
	}
	var ok bool
	if err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM world_calendar_presets WHERE world_id=$1 AND id=$2 AND deleted_at IS NULL)`, w, *c.PresetID).Scan(&ok); err != nil {
		return unavailable()
	}
	if !ok {
		return invalid("calendar.presetId", "Choose a preset from this World.")
	}
	return nil
}
