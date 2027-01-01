package relationships

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"rossete/internal/features/accounts"
	"rossete/internal/features/cards"
	"rossete/internal/platform/httpx"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

type Service struct {
	repo  Repository
	cards CardAccess
}

func NewService(repo Repository, cardAccess CardAccess) *Service {
	return &Service{repo: repo, cards: cardAccess}
}
func (s *Service) endpoint(ctx context.Context, a accounts.Principal, w, id string, write bool, tx transaction) (CardSummary, *APIError) {
	if s.cards == nil {
		return CardSummary{}, unavailable()
	}
	// Lock before authorizing so endpoint lifecycle/context cannot move underneath
	// a mutation; comparing versions also detects a newer committed snapshot.
	var locked int
	if tx != nil {
		v, e := tx.LockCard(ctx, w, id)
		if e != nil {
			return CardSummary{}, repositoryError(e)
		}
		locked = v
	}
	c, e := s.cards.AuthorizeRelationshipCard(ctx, a, w, id, write)
	if e != nil {
		return CardSummary{}, cardError(e)
	}
	if tx != nil && c.Version != locked {
		return CardSummary{}, unavailable()
	}
	return CardSummary{ID: c.ID, Name: c.Name, TypeID: c.TypeID}, nil
}
func (s *Service) hydrate(ctx context.Context, a accounts.Principal, r Relationship, write bool, tx transaction) (Relationship, *APIError) {
	ids := []string{r.SourceCardID, r.TargetCardID}
	sort.Strings(ids)
	for _, id := range ids {
		c, e := s.endpoint(ctx, a, r.WorldID, id, write, tx)
		if e != nil {
			return Relationship{}, e
		}
		if id == r.SourceCardID {
			r.SourceCard = c
		} else {
			r.TargetCard = c
		}
	}
	return r, nil
}
func validPath(w, id string) *APIError {
	if !validID(w) || !validID(id) {
		return problem(400, "invalid_id", "World and resource IDs must be valid UUIDs.")
	}
	return nil
}
func (s *Service) Get(ctx context.Context, a accounts.Principal, w, id string) (Relationship, *APIError) {
	w = strings.ToLower(w)
	id = strings.ToLower(id)
	if e := validPath(w, id); e != nil {
		return Relationship{}, e
	}
	r, e := s.repo.Get(ctx, w, id)
	if e != nil {
		return Relationship{}, repositoryError(e)
	}
	if r.DeletedAt != nil {
		return Relationship{}, missing()
	}
	return s.hydrate(ctx, a, r, false, nil)
}
func encodeCursor(c cursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}
func decodeCursor(raw, w, id string, in ListRequest) (*cursor, *APIError) {
	if raw == "" {
		return nil, nil
	}
	bad := problem(400, "invalid_cursor", "Cursor is invalid for this list.")
	if len(raw) > 2048 {
		return nil, bad
	}
	b, e := base64.RawURLEncoding.DecodeString(raw)
	if e != nil {
		return nil, bad
	}
	var c cursor
	if json.Unmarshal(b, &c) != nil || c.WorldID != w || c.CardID != id || c.Direction != in.Direction || c.Type != in.Type || !validID(c.ID) || c.UpdatedAt.IsZero() {
		return nil, bad
	}
	return &c, nil
}
func (s *Service) List(ctx context.Context, a accounts.Principal, w, id string, in ListRequest) (Page, *APIError) {
	w = strings.ToLower(w)
	id = strings.ToLower(id)
	out := Page{Items: []Relationship{}}
	if e := validPath(w, id); e != nil {
		return out, e
	}
	if in.Limit == 0 {
		in.Limit = 25
	}
	if in.Limit < 1 || in.Limit > 100 || (in.Direction != "" && in.Direction != "directed" && in.Direction != "undirected") || utf8.RuneCountInString(in.Type) > 100 {
		return out, problem(400, "invalid_filter", "Invalid relationship list filters.")
	}
	if _, e := s.endpoint(ctx, a, w, id, false, nil); e != nil {
		return out, e
	}
	after, e := decodeCursor(in.Cursor, w, id, in)
	if e != nil {
		return out, e
	}
	// Fill pages after authorization filtering; hidden endpoints never leave
	// placeholders or truncate a page that still has visible records.
	for {
		batch := in
		batch.Limit = 100
		rows, err := s.repo.List(ctx, w, id, batch, after)
		if err != nil {
			return out, repositoryError(err)
		}
		for _, r := range rows {
			hydrated, err := s.hydrate(ctx, a, r, false, nil)
			if err != nil {
				if err.Status == 404 || err.Status == 403 {
					after = &cursor{w, id, in.Direction, in.Type, r.UpdatedAt, r.ID}
					continue
				}
				return out, err
			}
			if len(out.Items) == in.Limit {
				last := out.Items[len(out.Items)-1]
				c := encodeCursor(cursor{w, id, in.Direction, in.Type, last.UpdatedAt, last.ID})
				out.NextCursor = &c
				return out, nil
			}
			hydrated.Orientation = "outgoing"
			if r.Direction == "undirected" {
				hydrated.Orientation = "undirected"
			} else if r.TargetCardID == id {
				hydrated.Orientation = "incoming"
			}
			out.Items = append(out.Items, hydrated)
			after = &cursor{w, id, in.Direction, in.Type, r.UpdatedAt, r.ID}
		}
		if len(rows) < 100 {
			return out, nil
		}
	}
}
func validate(in *Input, source string) *APIError {
	in.Type = strings.TrimSpace(in.Type)
	fields := []cards.FieldError{}
	if !validID(in.TargetCardID) {
		fields = append(fields, cards.FieldError{Field: "targetCardId", Message: "Select a Card in this World."})
	} else {
		in.TargetCardID = strings.ToLower(in.TargetCardID)
		if in.TargetCardID == source {
			fields = append(fields, cards.FieldError{Field: "targetCardId", Message: "A Card cannot be related to itself."})
		}
	}
	if n := utf8.RuneCountInString(in.Type); n < 1 || n > 100 {
		fields = append(fields, cards.FieldError{Field: "type", Message: "Enter a relationship label of 1–100 characters."})
	}
	if in.Direction != "directed" && in.Direction != "undirected" {
		fields = append(fields, cards.FieldError{Field: "direction", Message: "Choose directed or undirected."})
	}
	if in.Description != nil && utf8.RuneCountInString(*in.Description) > 2000 {
		fields = append(fields, cards.FieldError{Field: "description", Message: "Description must be at most 2,000 characters."})
	}
	if len(fields) > 0 {
		return &APIError{Status: 422, Code: "validation_error", Message: "Check the relationship fields.", FieldErrors: fields}
	}
	return nil
}
func (s *Service) Create(ctx context.Context, a accounts.Principal, w, source, key string, in Input) (Relationship, *APIError) {
	w = strings.ToLower(w)
	source = strings.ToLower(source)
	key = strings.ToLower(key)
	var result Relationship
	if e := validPath(w, source); e != nil {
		return result, e
	}
	if key != "" && !validID(key) {
		return result, problem(400, "invalid_idempotency_key", "Idempotency-Key must be a UUID.")
	}
	if in.Direction == "" {
		in.Direction = "directed"
	}
	if e := validate(&in, source); e != nil {
		return result, e
	}
	request, _ := json.Marshal(struct {
		Source string `json:"source"`
		Input  Input  `json:"input"`
	}{source, in})
	err := s.repo.Transact(ctx, func(tx transaction) error {
		replay, e := tx.Replay(ctx, w, a.AccountID, key, request)
		if e != nil {
			return e
		}
		if replay != nil {
			if _, e := s.hydrate(ctx, a, *replay, true, tx); e != nil {
				return e
			}
			result = *replay
			return nil
		}
		now := time.Now().UTC()
		result = Relationship{ID: uuid(), WorldID: w, SourceCardID: source, TargetCardID: in.TargetCardID, Type: in.Type, Direction: in.Direction, Description: in.Description, CreatedBy: a.AccountID, UpdatedBy: a.AccountID, CreatedAt: now, UpdatedAt: now, Version: 1}
		var api *APIError
		result, api = s.hydrate(ctx, a, result, true, tx)
		if api != nil {
			return api
		}
		if e := tx.Save(ctx, result, true, "created", httpx.CorrelationID(ctx)); e != nil {
			return e
		}
		return tx.Remember(ctx, w, a.AccountID, key, request, result)
	})
	if err != nil {
		return Relationship{}, repositoryError(err)
	}
	return result, nil
}
func checkMatch(raw string, version int) *APIError {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return problem(428, "precondition_required", "If-Match with the latest relationship ETag is required.")
	}
	if raw != etag(version) {
		return problem(412, "precondition_failed", "This relationship changed. Reload it and review your draft before retrying.")
	}
	return nil
}
func (s *Service) Mutate(ctx context.Context, a accounts.Principal, w, id, match string, patch map[string]json.RawMessage, remove bool) (Relationship, *APIError) {
	w = strings.ToLower(w)
	id = strings.ToLower(id)
	match = strings.TrimSpace(match)
	var result Relationship
	if e := validPath(w, id); e != nil {
		return result, e
	}
	err := s.repo.Transact(ctx, func(tx transaction) error {
		current, e := tx.Get(ctx, w, id)
		if e != nil {
			return e
		}
		current, api := s.hydrate(ctx, a, current, true, tx)
		if api != nil {
			return api
		}
		if current.DeletedAt != nil {
			if !remove {
				return missing()
			}
			if match == "" {
				return checkMatch(match, current.Version)
			}
			if match == etag(current.Version) || match == etag(current.Version-1) {
				result = current
				return nil
			}
			return checkMatch(match, current.Version)
		}
		if e := checkMatch(match, current.Version); e != nil {
			return e
		}
		result = current
		if remove {
			now := time.Now().UTC()
			result.DeletedAt = &now
		} else {
			in := Input{TargetCardID: current.TargetCardID, Type: current.Type, Direction: current.Direction, Description: current.Description}
			if e := applyPatch(&in, patch); e != nil {
				return e
			}
			if e := validate(&in, current.SourceCardID); e != nil {
				return e
			}
			result.TargetCardID = in.TargetCardID
			result.Type = in.Type
			result.Direction = in.Direction
			result.Description = in.Description
			result, api = s.hydrate(ctx, a, result, true, tx)
			if api != nil {
				return api
			}
		}
		result.Version++
		result.UpdatedAt = time.Now().UTC()
		result.UpdatedBy = a.AccountID
		action := "updated"
		if remove {
			action = "deleted"
		}
		return tx.Save(ctx, result, false, action, httpx.CorrelationID(ctx))
	})
	if err != nil {
		return Relationship{}, repositoryError(err)
	}
	return result, nil
}
func applyPatch(in *Input, patch map[string]json.RawMessage) *APIError {
	if len(patch) == 0 {
		return problem(422, "validation_error", "Provide at least one relationship field.")
	}
	for key, raw := range patch {
		var e error
		switch key {
		case "targetCardId", "type", "direction":
			var v string
			if string(raw) == "null" {
				e = errors.New("null")
			} else {
				e = json.Unmarshal(raw, &v)
			}
			if e == nil {
				switch key {
				case "targetCardId":
					in.TargetCardID = v
				case "type":
					in.Type = v
				case "direction":
					in.Direction = v
				}
			}
		case "description":
			e = json.Unmarshal(raw, &in.Description)
		default:
			e = errors.New("unknown field")
		}
		if e != nil {
			return &APIError{Status: 422, Code: "validation_error", Message: "Check the relationship fields.", FieldErrors: []cards.FieldError{{Field: key, Message: "Invalid or unsupported field value."}}}
		}
	}
	return nil
}
