package worlds

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"rossete/internal/features/accounts"
	"rossete/internal/platform/httpx"
)

// Service implements World lifecycle use cases and authorization rules.
type Service struct {
	repo   Repository
	events EventPublisher
	now    func() time.Time
	newID  func() string
}

// NewService builds the World application service. An EventPublisher may be
// supplied to receive lifecycle events after successful commits.
func NewService(repo Repository, events ...EventPublisher) *Service {
	var publisher EventPublisher
	if len(events) > 0 {
		publisher = events[0]
	}
	return &Service{
		repo:   repo,
		events: publisher,
		now:    time.Now,
		newID:  newUUID,
	}
}

func (s *Service) requireActor(actor accounts.Principal) *ServiceError {
	if actor.AccountID == "" {
		return unauthorized("Authentication required.")
	}
	if actor.Status != "" && actor.Status != accounts.StatusActive {
		return unauthorized("Authentication required or account is inactive.")
	}
	return nil
}

func isOwner(world World, actorID string, membership Membership, hasMembership bool) bool {
	if normalizeID(world.OwnerAccountID) == normalizeID(actorID) {
		return true
	}
	return hasMembership && isActiveMembership(membership) && isOwnerRole(membership.RoleID)
}

func (s *Service) lookupMembership(ctx context.Context, worldID, actorID string) (Membership, bool, *ServiceError) {
	membership, err := s.repo.GetMembership(ctx, worldID, actorID)
	if err != nil {
		if errors.Is(err, ErrMembershipNotFound) {
			return Membership{}, false, nil
		}
		return Membership{}, false, unavailable("World service is temporarily unavailable. Try again shortly.")
	}
	return membership, true, nil
}

func (s *Service) publish(ctx context.Context, eventType string, world World, actorID string, changed []string, occurredAt time.Time) {
	if s.events == nil {
		return
	}
	s.events.Publish(ctx, Event{
		Type:          eventType,
		WorldID:       world.ID,
		ActorID:       actorID,
		Version:       world.Version,
		ChangedFields: append([]string(nil), changed...),
		CorrelationID: httpx.CorrelationID(ctx),
		OccurredAt:    occurredAt,
	})
}

func mapRepoError(err error) *ServiceError {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrWorldNotFound):
		return notFound("world_not_found", "World was not found.")
	case errors.Is(err, ErrVersionConflict):
		return &ServiceError{
			Status:  http.StatusPreconditionFailed,
			Code:    "precondition_failed",
			Message: "The World was modified by another request. Reload and try again.",
		}
	case errors.Is(err, ErrWorldExists):
		return conflict("world_exists", "A World with this identifier already exists.")
	default:
		return unavailable("World service is temporarily unavailable. Try again shortly.")
	}
}

func normalizeOptionalText(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	return &trimmed
}

func optionalTextEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// Create validates and creates a World owned by the authenticated account.
// Creation, initial ownership, and the audit record commit atomically.
func (s *Service) Create(ctx context.Context, actor accounts.Principal, req CreateRequest, idempotencyKeys ...string) (World, *ServiceError) {
	if err := s.requireActor(actor); err != nil {
		return World{}, err
	}
	idempotencyKey := ""
	if len(idempotencyKeys) > 0 {
		idempotencyKey = strings.TrimSpace(idempotencyKeys[0])
	}
	if idempotencyKey != "" && !validateUUID(idempotencyKey) {
		return World{}, badRequest("invalid_idempotency_key", "Idempotency-Key must be a valid UUID.")
	}

	name := strings.TrimSpace(req.Name)
	description := normalizeOptionalText(req.Description)
	genre := normalizeOptionalText(req.Genre)
	theme := DefaultTheme()
	fields := make([]FieldError, 0)
	if req.ThemeSet {
		if req.Theme == nil {
			fields = append(fields, FieldError{Field: "theme", Message: "Theme must be an object."})
		} else {
			theme = cloneTheme(*req.Theme)
			fields = append(fields, validateTheme(theme)...)
			theme.colorModeSet = false
		}
	}
	if msg := validateName(name); msg != "" {
		fields = append(fields, FieldError{Field: "name", Message: msg})
	}
	if msg := validateDescription(description); msg != "" {
		fields = append(fields, FieldError{Field: "description", Message: msg})
	}
	if msg := validateGenre(genre); msg != "" {
		fields = append(fields, FieldError{Field: "genre", Message: msg})
	}
	if len(fields) > 0 {
		return World{}, validationError(http.StatusUnprocessableEntity, fields)
	}

	now := s.now().UTC()
	world := World{
		ID:                   s.newID(),
		OwnerAccountID:       normalizeID(actor.AccountID),
		Name:                 name,
		Description:          description,
		Genre:                genre,
		Theme:                theme,
		Status:               StatusActive,
		CreatedAt:            now,
		UpdatedAt:            now,
		Version:              1,
		Preferences:          DefaultPreferences(),
		PreferencesUpdatedAt: now,
	}
	ownership := Membership{
		WorldID:   world.ID,
		AccountID: world.OwnerAccountID,
		RoleID:    RoleOwner,
		Status:    MembershipActive,
	}
	changed := []string{"name", "theme", "ownerAccountId", "preferences"}
	if description != nil {
		changed = append(changed, "description")
	}
	if genre != nil {
		changed = append(changed, "genre")
	}
	audit := AuditEntry{
		ID:            s.newID(),
		ActorID:       normalizeID(actor.AccountID),
		WorldID:       world.ID,
		Action:        EventWorldCreated,
		ChangedFields: changed,
		CorrelationID: httpx.CorrelationID(ctx),
		OccurredAt:    now,
	}
	var idempotency *IdempotencyRecord
	if idempotencyKey != "" {
		idempotency = &IdempotencyRecord{
			ActorID:   normalizeID(actor.AccountID),
			Key:       normalizeID(idempotencyKey),
			WorldID:   world.ID,
			CreatedAt: now,
		}
	}
	stored, created, err := s.repo.CreateWorld(ctx, world, ownership, audit, idempotency)
	if err != nil {
		return World{}, mapRepoError(err)
	}
	if created {
		s.publish(ctx, EventWorldCreated, stored, actor.AccountID, changed, now)
	}
	return cloneWorld(stored), nil
}

// List returns a deterministic cursor-paginated page of visible Worlds.
func (s *Service) List(ctx context.Context, actor accounts.Principal, req ListRequest) (WorldPage, *ServiceError) {
	if err := s.requireActor(actor); err != nil {
		return WorldPage{}, err
	}

	fieldErrors := make([]FieldError, 0)
	if !req.Deleted && utf8.RuneCountInString(req.Query) > maxQueryLength {
		fieldErrors = append(fieldErrors, FieldError{
			Field:   "query",
			Message: "Query must be at most 200 characters.",
		})
	}
	limit := req.Limit
	if limit == 0 {
		limit = 25
	}
	if limit < 1 || limit > 100 {
		fieldErrors = append(fieldErrors, FieldError{Field: "limit", Message: "Limit must be between 1 and 100."})
	}
	if len(fieldErrors) > 0 {
		return WorldPage{}, validationError(http.StatusBadRequest, fieldErrors)
	}

	var cursorNanos int64
	var cursorID string
	hasCursor := false
	if req.Cursor != "" {
		nanos, id, err := decodeCursor(req.Cursor)
		if err != nil {
			return WorldPage{}, badRequest("invalid_cursor", "Cursor is invalid or expired.")
		}
		cursorNanos, cursorID, hasCursor = nanos, id, true
	}

	worlds, err := s.repo.List(ctx, ListFilter{
		Query:      req.Query,
		ActorID:    actor.AccountID,
		SuperAdmin: actor.PlatformRole == accounts.RoleSuperAdmin,
		Deleted:    req.Deleted,
	})
	if err != nil {
		return WorldPage{}, mapRepoError(err)
	}

	filtered := make([]World, 0, len(worlds))
	for _, world := range worlds {
		if hasCursor && !isAfterCursor(world, cursorNanos, cursorID) {
			continue
		}
		filtered = append(filtered, world)
	}

	page := WorldPage{Items: make([]World, 0, min(limit, len(filtered)))}
	if len(filtered) > limit {
		page.Items = append(page.Items, filtered[:limit]...)
		next := encodeCursor(filtered[limit-1])
		page.NextCursor = &next
	} else {
		page.Items = append(page.Items, filtered...)
	}
	return page, nil
}

// Get retrieves one World visible to the caller.
func (s *Service) Get(ctx context.Context, actor accounts.Principal, id string) (World, *ServiceError) {
	if err := s.requireActor(actor); err != nil {
		return World{}, err
	}
	if !validateUUID(id) {
		return World{}, badRequest("invalid_world_id", "World ID must be a valid UUID.")
	}
	world, err := s.repo.Get(ctx, normalizeID(id))
	if err != nil {
		return World{}, mapRepoError(err)
	}
	membership, hasMembership, svcErr := s.lookupMembership(ctx, world.ID, actor.AccountID)
	if svcErr != nil {
		return World{}, svcErr
	}
	if actor.PlatformRole == accounts.RoleSuperAdmin {
		return cloneWorld(world), nil
	}
	if world.Status == StatusDeleted {
		if !isOwner(world, actor.AccountID, membership, hasMembership) {
			return World{}, notFound("world_not_found", "World was not found.")
		}
		return cloneWorld(world), nil
	}
	if !isOwner(world, actor.AccountID, membership, hasMembership) &&
		!(hasMembership && isActiveMembership(membership)) {
		return World{}, notFound("world_not_found", "World was not found.")
	}
	return cloneWorld(world), nil
}

type precondition struct {
	wildcard bool
	versions []int
}

func (p precondition) matches(version int) bool {
	if p.wildcard {
		return true
	}
	for _, candidate := range p.versions {
		if candidate == version {
			return true
		}
	}
	return false
}

func parseRequiredIfMatch(raw string) (precondition, *ServiceError) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return precondition{}, preconditionRequired()
	}
	result := precondition{versions: make([]int, 0, 1)}
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		part = strings.TrimPrefix(part, "W/")
		part = strings.TrimSpace(part)
		part = strings.Trim(part, "\"")
		if part == "*" {
			result.wildcard = true
			continue
		}
		version, err := strconv.Atoi(part)
		if err != nil || version < 1 {
			return precondition{}, badRequest("invalid_if_match", "If-Match header must contain a valid World version ETag.")
		}
		result.versions = append(result.versions, version)
	}
	if !result.wildcard && len(result.versions) == 0 {
		return precondition{}, badRequest("invalid_if_match", "If-Match header must contain a valid World version ETag.")
	}
	return result, nil
}

// Update applies a merge patch to mutable World metadata with optimistic
// concurrency. Update and audit commit atomically.
func (s *Service) Update(ctx context.Context, actor accounts.Principal, id string, req UpdateRequest, ifMatch string) (World, *ServiceError) {
	if err := s.requireActor(actor); err != nil {
		return World{}, err
	}
	if !validateUUID(id) {
		return World{}, badRequest("invalid_world_id", "World ID must be a valid UUID.")
	}
	expected, svcErr := parseRequiredIfMatch(ifMatch)
	if svcErr != nil {
		return World{}, svcErr
	}
	if req.Name == nil && !req.DescriptionSet && !req.GenreSet && !req.ThemeSet {
		return World{}, validationError(http.StatusUnprocessableEntity, nil)
	}

	current, err := s.repo.Get(ctx, normalizeID(id))
	if err != nil {
		return World{}, mapRepoError(err)
	}
	membership, hasMembership, svcErr := s.lookupMembership(ctx, current.ID, actor.AccountID)
	if svcErr != nil {
		return World{}, svcErr
	}
	isSuper := actor.PlatformRole == accounts.RoleSuperAdmin
	owner := isOwner(current, actor.AccountID, membership, hasMembership)
	if current.Status == StatusDeleted {
		if isSuper || owner || (hasMembership && isActiveMembership(membership)) {
			if isSuper || owner {
				return World{}, conflict("invalid_state", "Deleted Worlds cannot be updated. Restore the World first.")
			}
			return World{}, notFound("world_not_found", "World was not found.")
		}
		return World{}, notFound("world_not_found", "World was not found.")
	}
	if !isSuper && !owner && !(hasMembership && isActiveMembership(membership) && canUpdateRole(membership.RoleID)) {
		if hasMembership && isActiveMembership(membership) {
			return World{}, forbidden("You do not have permission to update this World.")
		}
		return World{}, notFound("world_not_found", "World was not found.")
	}
	if !expected.matches(current.Version) {
		return World{}, preconditionFailed(current.Version)
	}

	updated := cloneWorld(current)
	changed := make([]string, 0, 4)
	fieldErrors := make([]FieldError, 0)

	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if msg := validateName(name); msg != "" {
			fieldErrors = append(fieldErrors, FieldError{Field: "name", Message: msg})
		} else if name != updated.Name {
			updated.Name = name
			changed = append(changed, "name")
		}
	}
	if req.DescriptionSet {
		description := normalizeOptionalText(req.Description)
		if msg := validateDescription(description); msg != "" {
			fieldErrors = append(fieldErrors, FieldError{Field: "description", Message: msg})
		} else if !optionalTextEqual(description, updated.Description) {
			updated.Description = description
			changed = append(changed, "description")
		}
	}
	if req.GenreSet {
		genre := normalizeOptionalText(req.Genre)
		if msg := validateGenre(genre); msg != "" {
			fieldErrors = append(fieldErrors, FieldError{Field: "genre", Message: msg})
		} else if !optionalTextEqual(genre, updated.Genre) {
			updated.Genre = genre
			changed = append(changed, "genre")
		}
	}
	if req.ThemeSet {
		if req.Theme == nil {
			fieldErrors = append(fieldErrors, FieldError{Field: "theme", Message: "Theme must be an object."})
		} else {
			candidate := cloneTheme(*req.Theme)
			if themeErrors := validateTheme(candidate); len(themeErrors) > 0 {
				fieldErrors = append(fieldErrors, themeErrors...)
			} else {
				// JSON merge patch semantics: provided theme settings override
				// the current values while omitted settings are preserved.
				theme := cloneTheme(updated.Theme)
				if candidate.colorModeSet || candidate.ColorMode != "" {
					theme.ColorMode = candidate.ColorMode
				}
				if candidate.AccentColor != nil {
					accent := *candidate.AccentColor
					theme.AccentColor = &accent
				}
				theme.colorModeSet = false
				if !themesEqual(theme, updated.Theme) {
					updated.Theme = theme
					changed = append(changed, "theme")
				}
			}
		}
	}
	if len(fieldErrors) > 0 {
		return World{}, validationError(http.StatusUnprocessableEntity, fieldErrors)
	}
	if len(changed) == 0 {
		return cloneWorld(current), nil
	}

	now := s.now().UTC()
	updated.UpdatedAt = now
	updated.Version = current.Version + 1
	audit := AuditEntry{
		ID:            s.newID(),
		ActorID:       normalizeID(actor.AccountID),
		WorldID:       updated.ID,
		Action:        EventWorldUpdated,
		ChangedFields: changed,
		CorrelationID: httpx.CorrelationID(ctx),
		OccurredAt:    now,
	}
	if err := s.repo.Update(ctx, updated, current.Version, audit); err != nil {
		if errors.Is(err, ErrVersionConflict) {
			if latest, getErr := s.repo.Get(ctx, updated.ID); getErr == nil {
				return World{}, preconditionFailed(latest.Version)
			}
		}
		return World{}, mapRepoError(err)
	}
	s.publish(ctx, EventWorldUpdated, updated, actor.AccountID, changed, now)
	return cloneWorld(updated), nil
}

// Delete soft-deletes a World. Repeated deletion by an authorized owner is
// idempotent and does not change the version again.
func (s *Service) Delete(ctx context.Context, actor accounts.Principal, id, ifMatch string) *ServiceError {
	if err := s.requireActor(actor); err != nil {
		return err
	}
	if !validateUUID(id) {
		return badRequest("invalid_world_id", "World ID must be a valid UUID.")
	}
	expected, svcErr := parseRequiredIfMatch(ifMatch)
	if svcErr != nil {
		return svcErr
	}
	current, err := s.repo.Get(ctx, normalizeID(id))
	if err != nil {
		return mapRepoError(err)
	}
	membership, hasMembership, svcErr := s.lookupMembership(ctx, current.ID, actor.AccountID)
	if svcErr != nil {
		return svcErr
	}
	owner := isOwner(current, actor.AccountID, membership, hasMembership)
	if actor.PlatformRole != accounts.RoleSuperAdmin && !owner {
		if hasMembership && isActiveMembership(membership) {
			return forbidden("Only the World owner can delete this World.")
		}
		return notFound("world_not_found", "World was not found.")
	}
	if current.Status == StatusDeleted {
		return nil
	}
	if !expected.matches(current.Version) {
		return preconditionFailed(current.Version)
	}

	now := s.now().UTC()
	updated := cloneWorld(current)
	updated.Status = StatusDeleted
	updated.DeletedAt = &now
	updated.UpdatedAt = now
	updated.Version = current.Version + 1
	changed := []string{"status", "deletedAt"}
	audit := AuditEntry{
		ID:            s.newID(),
		ActorID:       normalizeID(actor.AccountID),
		WorldID:       updated.ID,
		Action:        EventWorldDeleted,
		ChangedFields: changed,
		CorrelationID: httpx.CorrelationID(ctx),
		OccurredAt:    now,
	}
	if err := s.repo.Update(ctx, updated, current.Version, audit); err != nil {
		return mapRepoError(err)
	}
	s.publish(ctx, EventWorldDeleted, updated, actor.AccountID, changed, now)
	return nil
}

// Restore returns a soft-deleted World to active status.
func (s *Service) Restore(ctx context.Context, actor accounts.Principal, id, ifMatch string) (World, *ServiceError) {
	if err := s.requireActor(actor); err != nil {
		return World{}, err
	}
	if !validateUUID(id) {
		return World{}, badRequest("invalid_world_id", "World ID must be a valid UUID.")
	}
	expected, svcErr := parseRequiredIfMatch(ifMatch)
	if svcErr != nil {
		return World{}, svcErr
	}
	current, err := s.repo.Get(ctx, normalizeID(id))
	if err != nil {
		return World{}, mapRepoError(err)
	}
	membership, hasMembership, svcErr := s.lookupMembership(ctx, current.ID, actor.AccountID)
	if svcErr != nil {
		return World{}, svcErr
	}
	owner := isOwner(current, actor.AccountID, membership, hasMembership)
	if actor.PlatformRole != accounts.RoleSuperAdmin && !owner {
		if hasMembership && isActiveMembership(membership) {
			return World{}, forbidden("Only the World owner can restore this World.")
		}
		return World{}, notFound("world_not_found", "World was not found.")
	}
	if current.Status != StatusDeleted {
		return World{}, conflict("invalid_state", "Only deleted Worlds can be restored.")
	}
	if !expected.matches(current.Version) {
		return World{}, preconditionFailed(current.Version)
	}

	now := s.now().UTC()
	updated := cloneWorld(current)
	updated.Status = StatusActive
	updated.DeletedAt = nil
	updated.UpdatedAt = now
	updated.Version = current.Version + 1
	changed := []string{"status", "deletedAt"}
	audit := AuditEntry{
		ID:            s.newID(),
		ActorID:       normalizeID(actor.AccountID),
		WorldID:       updated.ID,
		Action:        EventWorldRestored,
		ChangedFields: changed,
		CorrelationID: httpx.CorrelationID(ctx),
		OccurredAt:    now,
	}
	if err := s.repo.Update(ctx, updated, current.Version, audit); err != nil {
		if errors.Is(err, ErrVersionConflict) {
			if latest, getErr := s.repo.Get(ctx, updated.ID); getErr == nil {
				return World{}, preconditionFailed(latest.Version)
			}
		}
		return World{}, mapRepoError(err)
	}
	s.publish(ctx, EventWorldRestored, updated, actor.AccountID, changed, now)
	return cloneWorld(updated), nil
}

func encodeCursor(world World) string {
	raw := strconv.FormatInt(world.UpdatedAt.UTC().UnixNano(), 10) + "|" + world.ID
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeCursor(cursor string) (int64, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, "", err
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 2 {
		return 0, "", errors.New("invalid cursor")
	}
	nanos, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || !validateUUID(parts[1]) {
		return 0, "", errors.New("invalid cursor")
	}
	return nanos, normalizeID(parts[1]), nil
}

func isAfterCursor(world World, cursorNanos int64, cursorID string) bool {
	nanos := world.UpdatedAt.UTC().UnixNano()
	if nanos != cursorNanos {
		return nanos < cursorNanos
	}
	return normalizeID(world.ID) > cursorID
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
