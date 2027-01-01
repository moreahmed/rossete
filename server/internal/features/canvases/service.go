package canvases

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"rossete/internal/features/accounts"
	"rossete/internal/features/cards"
	"rossete/internal/features/worlds"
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

type Service struct {
	repo   canvasRepository
	worlds WorldAccess
	cards  CardAccess
	media  MediaAccess
	now    func() time.Time
	newID  func() string
}

func NewService(repo canvasRepository, worldStore WorldAccess, cardAccess CardAccess, mediaAccess MediaAccess) *Service {
	return &Service{repo: repo, worlds: worldStore, cards: cardAccess, media: mediaAccess, now: time.Now, newID: newUUID}
}

func (s *Service) authorize(ctx context.Context, actor accounts.Principal, worldID string, write, lifecycleAdmin bool) *APIError {
	if actor.AccountID == "" || (actor.Status != "" && actor.Status != accounts.StatusActive) {
		return problem(http.StatusUnauthorized, "unauthorized", "An active account is required.")
	}
	if !validUUID(worldID) {
		return problem(http.StatusBadRequest, "invalid_id", "World ID must be a UUID.")
	}
	if s.worlds == nil {
		return unavailable()
	}
	world, err := s.worlds.Get(ctx, normalizeID(worldID))
	if errors.Is(err, worlds.ErrWorldNotFound) {
		return missing()
	}
	if err != nil {
		return unavailable()
	}
	if world.Status != worlds.StatusActive {
		return missing()
	}
	member, err := s.worlds.GetMembership(ctx, normalizeID(worldID), normalizeID(actor.AccountID))
	hasMembership := err == nil
	if err != nil && !errors.Is(err, worlds.ErrMembershipNotFound) {
		return unavailable()
	}
	active := hasMembership && strings.EqualFold(strings.TrimSpace(member.Status), worlds.MembershipActive)
	super := actor.PlatformRole == accounts.RoleSuperAdmin
	owner := normalizeID(world.OwnerAccountID) == normalizeID(actor.AccountID) ||
		(active && strings.EqualFold(strings.TrimSpace(member.RoleID), worlds.RoleOwner))
	if !super && !owner && !active {
		return missing()
	}
	if write {
		role := strings.ToLower(strings.TrimSpace(member.RoleID))
		allowed := super || owner || (active && (role == worlds.RoleOwner || role == worlds.RoleAdmin || role == worlds.RoleEditor))
		if lifecycleAdmin {
			allowed = super || owner || (active && (role == worlds.RoleOwner || role == worlds.RoleAdmin))
		}
		if !allowed {
			return problem(http.StatusForbidden, "forbidden", "You do not have permission to change Canvases in this World.")
		}
	}
	return nil
}

func (s *Service) List(ctx context.Context, actor accounts.Principal, worldID, status, cursor, query string, limit int) (CanvasList, *APIError) {
	archived := status == "archived"
	if archived {
		if api := s.authorize(ctx, actor, worldID, true, true); api != nil {
			return CanvasList{}, api
		}
	} else {
		if api := s.authorize(ctx, actor, worldID, false, false); api != nil {
			return CanvasList{}, api
		}
		if status != "active" {
			return CanvasList{}, problem(400, "invalid_status", "Status must be active or archived.")
		}
	}
	if utf8.RuneCountInString(query) > 200 {
		return CanvasList{}, problem(400, "invalid_query", "Search must be at most 200 characters.")
	}
	if limit < 1 || limit > 100 {
		return CanvasList{}, problem(400, "invalid_limit", "Limit must be between 1 and 100.")
	}
	var cursorTime time.Time
	cursorID := ""
	hasCursor := cursor != ""
	if hasCursor {
		var err error
		cursorTime, cursorID, err = parseCursor(cursor)
		if err != nil {
			return CanvasList{}, problem(400, "invalid_cursor", "Cursor is invalid or expired.")
		}
	}
	rows, err := s.repo.list(ctx, normalizeID(worldID), archived, strings.TrimSpace(query), cursorTime, cursorID, hasCursor, limit+1)
	if err != nil {
		return CanvasList{}, mapRepositoryError(err)
	}
	page := CanvasList{Items: make([]Canvas, 0, minInt(limit, len(rows)))}
	if len(rows) > limit {
		page.Items = append(page.Items, rows[:limit]...)
		next := encodeCursor(rows[limit-1])
		page.NextCursor = &next
	} else {
		page.Items = append(page.Items, rows...)
	}
	return page, nil
}

func (s *Service) Create(ctx context.Context, actor accounts.Principal, worldID string, request CreateRequest, key, correlation string) (Canvas, *APIError) {
	if api := s.authorize(ctx, actor, worldID, true, false); api != nil {
		return Canvas{}, api
	}
	if key != "" && !validUUID(key) {
		return Canvas{}, problem(400, "invalid_idempotency_key", "Idempotency-Key must be a UUID.")
	}
	request.Name = strings.TrimSpace(request.Name)
	if api := validateCreate(request); api != nil {
		return Canvas{}, api
	}
	now := s.now().UTC()
	id := s.newID()
	canvas := Canvas{
		ID: id, WorldID: normalizeID(worldID), Name: request.Name, Description: request.Description,
		CreatedBy: normalizeID(actor.AccountID), UpdatedBy: normalizeID(actor.AccountID),
		CreatedAt: now, UpdatedAt: now, MetadataVersion: 1, SceneVersion: 1,
	}
	scene := newEmptyScene(id)
	requestJSON, _ := json.Marshal(request)
	stored, err := s.repo.create(ctx, canvas, scene, normalizeID(actor.AccountID), normalizeID(key), string(requestJSON), correlation)
	if err != nil {
		return Canvas{}, mapRepositoryError(err)
	}
	return stored, nil
}

func (s *Service) Get(ctx context.Context, actor accounts.Principal, worldID, canvasID string) (Canvas, *APIError) {
	if api := s.authorize(ctx, actor, worldID, false, false); api != nil {
		return Canvas{}, api
	}
	if !validUUID(canvasID) {
		return Canvas{}, problem(400, "invalid_id", "Canvas ID must be a UUID.")
	}
	canvas, archived, err := s.repo.getAny(ctx, normalizeID(worldID), normalizeID(canvasID))
	if err != nil {
		return Canvas{}, mapRepositoryError(err)
	}
	if archived {
		if api := s.authorize(ctx, actor, worldID, true, true); api != nil {
			if api.Status == http.StatusForbidden {
				return Canvas{}, missing()
			}
			return Canvas{}, api
		}
	}
	return canvas, nil
}

func (s *Service) Update(ctx context.Context, actor accounts.Principal, worldID, canvasID, match string, request UpdateRequest, correlation string) (Canvas, *APIError) {
	if api := s.authorize(ctx, actor, worldID, true, false); api != nil {
		return Canvas{}, api
	}
	if !validUUID(canvasID) {
		return Canvas{}, problem(400, "invalid_id", "Canvas ID must be a UUID.")
	}
	expected, ok := parseStrongETag(match, "metadata")
	if strings.TrimSpace(match) == "" {
		return Canvas{}, problem(428, "precondition_required", "Reload the latest Canvas before saving.")
	}
	if !ok {
		return Canvas{}, problem(400, "invalid_if_match", "If-Match must contain a strong Canvas metadata ETag.")
	}
	current, err := s.repo.get(ctx, normalizeID(worldID), normalizeID(canvasID), false)
	if err != nil {
		return Canvas{}, mapRepositoryError(err)
	}
	if expected != current.MetadataVersion {
		return Canvas{}, problem(412, "precondition_failed", "This Canvas has changed. Reload before retrying; retain your draft.")
	}
	name := current.Name
	if request.Name != nil {
		name = strings.TrimSpace(*request.Name)
	}
	description := current.Description
	if request.DescriptionSet {
		description = request.Description
	}
	if name == current.Name && sameString(description, current.Description) {
		return current, nil
	}
	if name == "" || utf8.RuneCountInString(name) > 200 {
		return Canvas{}, invalid("name", "Name must contain between 1 and 200 characters.")
	}
	if description != nil && utf8.RuneCountInString(*description) > 10000 {
		return Canvas{}, invalid("description", "Description must be at most 10000 characters.")
	}
	updated, err := s.repo.updateMetadata(ctx, normalizeID(worldID), normalizeID(canvasID), expected, name, description,
		normalizeID(actor.AccountID), correlation, s.now().UTC())
	if err != nil {
		return Canvas{}, mapRepositoryError(err)
	}
	return updated, nil
}

func (s *Service) Archive(ctx context.Context, actor accounts.Principal, worldID, canvasID, match, correlation string) *APIError {
	return s.changeLifecycle(ctx, actor, worldID, canvasID, match, correlation, true)
}

func (s *Service) Restore(ctx context.Context, actor accounts.Principal, worldID, canvasID, match, correlation string) (Canvas, *APIError) {
	canvas, api := s.changeLifecycleResult(ctx, actor, worldID, canvasID, match, correlation, false)
	return canvas, api
}

func (s *Service) changeLifecycle(ctx context.Context, actor accounts.Principal, worldID, canvasID, match, correlation string, archive bool) *APIError {
	_, api := s.changeLifecycleResult(ctx, actor, worldID, canvasID, match, correlation, archive)
	return api
}

func (s *Service) changeLifecycleResult(ctx context.Context, actor accounts.Principal, worldID, canvasID, match, correlation string, archive bool) (Canvas, *APIError) {
	if api := s.authorize(ctx, actor, worldID, true, true); api != nil {
		return Canvas{}, api
	}
	if !validUUID(canvasID) {
		return Canvas{}, problem(400, "invalid_id", "Canvas ID must be a UUID.")
	}
	expected, ok := parseStrongETag(match, "metadata")
	if strings.TrimSpace(match) == "" {
		return Canvas{}, problem(428, "precondition_required", "Reload the latest Canvas before saving.")
	}
	if !ok {
		return Canvas{}, problem(400, "invalid_if_match", "If-Match must contain a strong Canvas metadata ETag.")
	}
	current, err := s.repo.get(ctx, normalizeID(worldID), normalizeID(canvasID), !archive)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			_, _, anyErr := s.repo.getAny(ctx, normalizeID(worldID), normalizeID(canvasID))
			if anyErr == nil {
				return Canvas{}, conflict("invalid_state", "The Canvas is not in the requested lifecycle state.")
			}
			if !errors.Is(anyErr, sql.ErrNoRows) {
				return Canvas{}, mapRepositoryError(anyErr)
			}
		}
		return Canvas{}, mapRepositoryError(err)
	}
	if current.MetadataVersion != expected {
		return Canvas{}, problem(412, "precondition_failed", "This Canvas has changed. Reload before retrying.")
	}
	action := "canvas.archived"
	if !archive {
		action = "canvas.restored"
	}
	updated, err := s.repo.lifecycle(ctx, normalizeID(worldID), normalizeID(canvasID), expected, normalizeID(actor.AccountID),
		correlation, action, archive, s.now().UTC())
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Canvas{}, conflict("invalid_state", "The Canvas is not in the requested lifecycle state.")
		}
		return Canvas{}, mapRepositoryError(err)
	}
	return updated, nil
}

func (s *Service) GetScene(ctx context.Context, actor accounts.Principal, worldID, canvasID string) (Scene, *APIError) {
	if api := s.authorize(ctx, actor, worldID, false, false); api != nil {
		return Scene{}, api
	}
	if !validUUID(canvasID) {
		return Scene{}, problem(400, "invalid_id", "Canvas ID must be a UUID.")
	}
	scene, err := s.repo.getScene(ctx, normalizeID(worldID), normalizeID(canvasID))
	if err != nil {
		return Scene{}, mapRepositoryError(err)
	}
	return scene, nil
}

func (s *Service) ReplaceScene(ctx context.Context, actor accounts.Principal, worldID, canvasID, match string, scene Scene, correlation string) (Scene, *APIError) {
	if api := s.authorize(ctx, actor, worldID, true, false); api != nil {
		return Scene{}, api
	}
	if !validUUID(canvasID) {
		return Scene{}, problem(400, "invalid_id", "Canvas ID must be a UUID.")
	}
	expected, ok := parseStrongETag(match, "scene")
	if strings.TrimSpace(match) == "" {
		return Scene{}, problem(428, "precondition_required", "Reload the latest scene before saving.")
	}
	if !ok {
		return Scene{}, problem(400, "invalid_if_match", "If-Match must contain a strong Canvas scene ETag.")
	}
	if !validUUID(scene.CanvasID) || normalizeID(scene.CanvasID) != normalizeID(canvasID) {
		return Scene{}, invalid("canvasId", "Scene canvasId must match the Canvas in the request path.")
	}
	if api := validateScene(&scene); api != nil {
		return Scene{}, api
	}
	if expected != scene.SceneVersion {
		return Scene{}, problem(412, "precondition_failed", "This scene has changed. Reload before retrying; retain your draft.")
	}
	var referenceAPI *APIError
	updated, err := s.repo.replaceScene(ctx, normalizeID(worldID), normalizeID(canvasID), expected, scene,
		normalizeID(actor.AccountID), correlation, s.now().UTC(), func(tx *sql.Tx) *APIError {
			referenceAPI = s.validateReferences(ctx, tx, actor, normalizeID(worldID), normalizeID(canvasID), scene.references)
			return referenceAPI
		})
	if err != nil {
		if referenceAPI != nil {
			return Scene{}, referenceAPI
		}
		return Scene{}, mapRepositoryError(err)
	}
	return updated, nil
}

func (s *Service) validateReferences(ctx context.Context, tx *sql.Tx, actor accounts.Principal, worldID, canvasID string, refs []sceneReference) *APIError {
	var previousRaw []byte
	if err := tx.QueryRowContext(ctx, `SELECT scene_json FROM canvas_scenes
		WHERE world_id=$1 AND canvas_id=$2 FOR SHARE`, worldID, canvasID).Scan(&previousRaw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return missing()
		}
		return unavailable()
	}
	previous := make(map[string]bool)
	for _, ref := range extractSceneReferences(previousRaw) {
		previous[ref.Kind+":"+ref.ID] = true
	}
	seen := make(map[string]bool, len(refs))
	for _, ref := range refs {
		key := ref.Kind + ":" + ref.ID
		if seen[key] || previous[key] {
			continue
		}
		seen[key] = true
		switch ref.Kind {
		case "card":
			var id string
			err := tx.QueryRowContext(ctx, `SELECT id FROM cards WHERE world_id=$1 AND id=$2 AND status='active' FOR SHARE`,
				worldID, ref.ID).Scan(&id)
			if errors.Is(err, sql.ErrNoRows) {
				return invalid("elements", "Choose active, readable Cards from this World.")
			}
			if err != nil || s.cards == nil {
				return unavailable()
			}
			_, serviceErr := s.cards.GetCard(ctx, actor, worldID, ref.ID)
			if serviceErr != nil {
				if serviceErr.Status >= 500 {
					return unavailable()
				}
				return invalid("elements", "Choose active, readable Cards from this World.")
			}
		case "media":
			var id string
			err := tx.QueryRowContext(ctx, `SELECT id FROM media_assets WHERE world_id=$1 AND id=$2 AND status='active' FOR SHARE`,
				worldID, ref.ID).Scan(&id)
			if errors.Is(err, sql.ErrNoRows) {
				return invalid("elements", "Choose active, readable media from this World.")
			}
			if err != nil || s.media == nil {
				return unavailable()
			}
			allowed, err := s.media.ResolveContentMedia(ctx, actor, worldID, ref.ID)
			if err != nil {
				return unavailable()
			}
			if !allowed {
				return invalid("elements", "Choose active, readable media from this World.")
			}
		}
	}
	return nil
}

func extractSceneReferences(raw []byte) []sceneReference {
	var scene Scene
	if json.Unmarshal(raw, &scene) != nil {
		return nil
	}
	result := make([]sceneReference, 0)
	for _, rawElement := range scene.Elements {
		var element map[string]json.RawMessage
		if json.Unmarshal(rawElement, &element) != nil {
			continue
		}
		var typ string
		if json.Unmarshal(element["type"], &typ) != nil {
			continue
		}
		kind, payloadName, idField := "", "", ""
		switch typ {
		case "card":
			kind, payloadName, idField = "card", "card", "cardId"
		case "image":
			kind, payloadName, idField = "media", "image", "mediaId"
		default:
			continue
		}
		var payload map[string]json.RawMessage
		if json.Unmarshal(element[payloadName], &payload) != nil {
			continue
		}
		var id string
		if json.Unmarshal(payload[idField], &id) == nil && validUUID(id) {
			result = append(result, sceneReference{Kind: kind, ID: normalizeID(id)})
		}
	}
	return result
}

func sameString(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
