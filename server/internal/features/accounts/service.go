package accounts

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"rossete/internal/platform/httpx"
)

// WorldAccessChecker verifies that a caller may use a World context.
// World membership and roles remain independent from the account aggregate.
type WorldAccessChecker interface {
	WorldExists(ctx context.Context, worldID string) (bool, error)
	CanAccessWorld(ctx context.Context, actorID, worldID string) (bool, error)
}

// Authenticator resolves a bearer token into an active principal.
type Authenticator interface {
	Authenticate(ctx context.Context, token string) (Principal, error)
}

// Service implements account lifecycle use cases and business invariants.
type Service struct {
	repo     Repository
	events   EventPublisher
	worlds   WorldAccessChecker
	hasher   PasswordHasher
	sessions SessionRevoker
	now      func() time.Time
	newID    func() string
}

// NewService builds the account application service.
func NewService(repo Repository, events EventPublisher, worlds WorldAccessChecker) *Service {
	if events == nil {
		events = &LogEventPublisher{}
	}
	return &Service{
		repo:   repo,
		events: events,
		worlds: worlds,
		hasher: PBKDF2Hasher{},
		now:    time.Now,
		newID:  newUUID,
	}
}

// SetSessionRevoker wires session revocation performed when an account is
// deactivated. It is optional because authenticators also reject inactive
// accounts on every request.
func (s *Service) SetSessionRevoker(revoker SessionRevoker) {
	s.sessions = revoker
}

func (s *Service) requireAdmin(actor Principal) *ServiceError {
	if actor.AccountID == "" {
		return unauthorized("Authentication required.")
	}
	if actor.Status != "" && actor.Status != StatusActive {
		return unauthorized("Account is inactive.")
	}
	if actor.PlatformRole != RolePlatformAdmin && actor.PlatformRole != RoleSuperAdmin {
		return forbidden("Platform administrator or super administrator access required.")
	}
	return nil
}

func (s *Service) checkWorldContext(ctx context.Context, actor Principal, worldID string) *ServiceError {
	if worldID == "" {
		return nil
	}
	if !validateUUID(worldID) {
		return validationError(http.StatusBadRequest, []FieldError{{
			Field:   "X-World-ID",
			Message: "X-World-ID must be a valid UUID.",
		}})
	}
	if s.worlds == nil {
		return notFound("world_not_found", "World context is not available.")
	}
	worldID = strings.ToLower(worldID)

	// Super-admins have explicit global World scope and do not need membership.
	if actor.PlatformRole == RoleSuperAdmin {
		exists, err := s.worlds.WorldExists(ctx, worldID)
		if err != nil {
			return unavailable("World context could not be verified. Try again shortly.")
		}
		if !exists {
			return notFound("world_not_found", "World context is not available.")
		}
		return nil
	}

	visible, err := s.worlds.CanAccessWorld(ctx, actor.AccountID, worldID)
	if err != nil {
		return unavailable("World context could not be verified. Try again shortly.")
	}
	if !visible {
		return notFound("world_not_found", "World context is not available.")
	}
	return nil
}

func normalizeWorldID(worldID string) string {
	if worldID == "" {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(worldID))
}

func mapRepoError(err error) *ServiceError {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return notFound("account_not_found", "Account was not found.")
	case errors.Is(err, ErrEmailExists):
		return &ServiceError{
			Status:  http.StatusConflict,
			Code:    "duplicate_email",
			Message: "An account with this email already exists.",
			FieldErrors: []FieldError{{
				Field:   "email",
				Message: "An account with this email already exists.",
			}},
		}
	case errors.Is(err, ErrVersionConflict):
		return conflict("stale_version", "The account was modified by another request. Reload and try again.")
	default:
		return unavailable("Account service is temporarily unavailable. Try again shortly.")
	}
}

func (s *Service) publish(ctx context.Context, eventType string, account Account, actorID string, changed []string, occurredAt time.Time) {
	s.events.Publish(ctx, Event{
		Type:          eventType,
		AccountID:     account.ID,
		ActorID:       actorID,
		Version:       account.Version,
		ChangedFields: append([]string(nil), changed...),
		CorrelationID: httpx.CorrelationID(ctx),
		OccurredAt:    occurredAt,
	})
}

// Create validates and creates an account, writes an audit entry in the same
// transaction, and publishes account.created after commit.
func (s *Service) Create(ctx context.Context, actor Principal, req CreateRequest) (Account, *ServiceError) {
	if err := s.requireAdmin(actor); err != nil {
		return Account{}, err
	}
	if err := s.checkWorldContext(ctx, actor, req.WorldID); err != nil {
		return Account{}, err
	}

	email := normalizeEmail(req.Email)
	displayName := strings.TrimSpace(req.DisplayName)
	role := req.PlatformRole
	if role == "" {
		role = RoleUser
	}
	status := req.Status
	if status == "" {
		status = StatusPending
	}

	fields := make([]FieldError, 0)
	if msg := validateEmail(email); msg != "" {
		fields = append(fields, FieldError{Field: "email", Message: msg})
	}
	if msg := validateDisplayName(displayName); msg != "" {
		fields = append(fields, FieldError{Field: "displayName", Message: msg})
	}
	if msg := validatePassword(req.InitialPassword); msg != "" {
		fields = append(fields, FieldError{Field: "initialPassword", Message: msg})
	}
	var avatarURL *string
	if req.AvatarURL != nil {
		trimmed := strings.TrimSpace(*req.AvatarURL)
		if msg := validateAvatarURL(trimmed); msg != "" {
			fields = append(fields, FieldError{Field: "avatarUrl", Message: msg})
		} else {
			avatarURL = &trimmed
		}
	}
	if !validRole(role) {
		fields = append(fields, FieldError{Field: "platformRole", Message: "Platform role must be super_admin, platform_admin, or user."})
	}
	if !validStatus(status) {
		fields = append(fields, FieldError{Field: "status", Message: "Status must be pending, active, or deactivated."})
	} else if status == StatusDeactivated {
		fields = append(fields, FieldError{Field: "status", Message: "New accounts cannot be created as deactivated."})
	}
	if len(fields) > 0 {
		// The create operation documents 400 for invalid input.
		return Account{}, validationError(http.StatusBadRequest, fields)
	}

	passwordHash, err := s.hasher.Hash(req.InitialPassword)
	if err != nil {
		return Account{}, unavailable("Account service is temporarily unavailable. Try again shortly.")
	}

	now := s.now().UTC()
	nowCopy := now
	account := Account{
		ID:           s.newID(),
		Email:        email,
		DisplayName:  displayName,
		AvatarURL:    avatarURL,
		Status:       status,
		PlatformRole: role,
		CreatedAt:    now,
		UpdatedAt:    now,
		Version:      1,
	}
	credential := Credential{
		AccountID:         account.ID,
		PasswordHash:      passwordHash,
		PasswordChangedAt: &nowCopy,
		FailedLoginCount:  0,
	}

	changed := []string{"email", "displayName", "platformRole", "status"}
	if avatarURL != nil {
		changed = append(changed, "avatarUrl")
	}
	audit := AuditEntry{
		ID:            s.newID(),
		ActorID:       actor.AccountID,
		AccountID:     account.ID,
		Action:        EventAccountCreated,
		ChangedFields: changed,
		WorldID:       normalizeWorldID(req.WorldID),
		CorrelationID: httpx.CorrelationID(ctx),
		OccurredAt:    now,
	}
	if err := s.repo.CreateWithCredential(ctx, account, credential, audit); err != nil {
		return Account{}, mapRepoError(err)
	}
	s.publish(ctx, EventAccountCreated, account, actor.AccountID, changed, now)
	return cloneAccount(account), nil
}

// List returns a deterministic cursor-paginated account page.
func (s *Service) List(ctx context.Context, actor Principal, req ListRequest) (AccountPage, *ServiceError) {
	if err := s.requireAdmin(actor); err != nil {
		return AccountPage{}, err
	}
	if err := s.checkWorldContext(ctx, actor, req.WorldID); err != nil {
		return AccountPage{}, err
	}

	fieldErrors := make([]FieldError, 0)
	if len(req.Query) > maxQueryLength {
		fieldErrors = append(fieldErrors, FieldError{Field: "query", Message: fmt.Sprintf("Query must be at most %d characters.", maxQueryLength)})
	}
	if req.Status != nil && !validStatus(*req.Status) {
		fieldErrors = append(fieldErrors, FieldError{Field: "status", Message: "Status must be pending, active, or deactivated."})
	}
	if req.PlatformRole != nil && !validRole(*req.PlatformRole) {
		fieldErrors = append(fieldErrors, FieldError{Field: "platformRole", Message: "Platform role must be super_admin, platform_admin, or user."})
	}
	limit := req.Limit
	if limit == 0 {
		limit = 25
	}
	if limit < 1 || limit > 100 {
		fieldErrors = append(fieldErrors, FieldError{Field: "limit", Message: "Limit must be between 1 and 100."})
	}
	if len(fieldErrors) > 0 {
		return AccountPage{}, validationError(http.StatusBadRequest, fieldErrors)
	}

	var cursorTime int64
	var cursorID string
	hasCursor := false
	if req.Cursor != "" {
		t, id, err := decodeCursor(req.Cursor)
		if err != nil {
			return AccountPage{}, badRequest("invalid_cursor", "Cursor is invalid or expired.")
		}
		cursorTime, cursorID, hasCursor = t, id, true
	}

	accounts, err := s.repo.List(ctx, ListFilter{
		Query:        req.Query,
		Status:       req.Status,
		PlatformRole: req.PlatformRole,
	})
	if err != nil {
		return AccountPage{}, mapRepoError(err)
	}

	filtered := make([]Account, 0, len(accounts))
	for _, account := range accounts {
		if hasCursor && !isAfterCursor(account, cursorTime, cursorID) {
			continue
		}
		filtered = append(filtered, account)
	}

	page := AccountPage{Items: make([]Account, 0, min(limit, len(filtered)))}
	if len(filtered) > limit {
		page.Items = append(page.Items, filtered[:limit]...)
		next := encodeCursor(filtered[limit-1])
		page.NextCursor = &next
	} else {
		page.Items = append(page.Items, filtered...)
	}
	return page, nil
}

// Get retrieves one account visible to a platform administrator.
func (s *Service) Get(ctx context.Context, actor Principal, id, worldID string) (Account, *ServiceError) {
	if err := s.requireAdmin(actor); err != nil {
		return Account{}, err
	}
	if err := s.checkWorldContext(ctx, actor, worldID); err != nil {
		return Account{}, err
	}
	if !validateUUID(id) {
		return Account{}, notFound("account_not_found", "Account was not found.")
	}
	account, err := s.repo.Get(ctx, strings.ToLower(id))
	if err != nil {
		return Account{}, mapRepoError(err)
	}
	return account, nil
}

func versionFromIfMatch(raw string) (int, bool, error) {
	value := strings.TrimSpace(raw)
	if value == "" || value == "*" {
		return 0, false, nil
	}
	value = strings.TrimPrefix(value, "W/")
	value = strings.Trim(value, "\"")
	if value == "*" {
		return 0, false, nil
	}
	version, err := strconv.Atoi(value)
	if err != nil || version < 1 {
		return 0, false, errors.New("invalid version")
	}
	return version, true, nil
}

// Update applies a merge patch to mutable profile/role fields with optimistic
// concurrency. Audit and update are committed atomically.
func (s *Service) Update(ctx context.Context, actor Principal, id string, req UpdateRequest, ifMatch string) (Account, *ServiceError) {
	if err := s.requireAdmin(actor); err != nil {
		return Account{}, err
	}
	if err := s.checkWorldContext(ctx, actor, req.WorldID); err != nil {
		return Account{}, err
	}
	if !validateUUID(id) {
		return Account{}, notFound("account_not_found", "Account was not found.")
	}
	expected, hasExpected, err := versionFromIfMatch(ifMatch)
	if err != nil {
		return Account{}, badRequest("invalid_if_match", "If-Match header must contain a valid account version ETag.")
	}
	if req.DisplayName == nil && !req.AvatarURLSet && req.PlatformRole == nil {
		return Account{}, badRequest("validation_error", "At least one mutable field must be provided.")
	}

	current, err := s.repo.Get(ctx, strings.ToLower(id))
	if err != nil {
		return Account{}, mapRepoError(err)
	}
	if hasExpected && expected != current.Version {
		return Account{}, conflict("stale_version", "The account was modified by another request. Reload and try again.")
	}

	updated := cloneAccount(current)
	changed := make([]string, 0, 3)
	fieldErrors := make([]FieldError, 0)

	if req.DisplayName != nil {
		name := strings.TrimSpace(*req.DisplayName)
		if msg := validateDisplayName(name); msg != "" {
			fieldErrors = append(fieldErrors, FieldError{Field: "displayName", Message: msg})
		} else if name != updated.DisplayName {
			updated.DisplayName = name
			changed = append(changed, "displayName")
		}
	}
	if req.AvatarURLSet {
		if req.AvatarURL == nil {
			if updated.AvatarURL != nil {
				updated.AvatarURL = nil
				changed = append(changed, "avatarUrl")
			}
		} else {
			trimmed := strings.TrimSpace(*req.AvatarURL)
			if msg := validateAvatarURL(trimmed); msg != "" {
				fieldErrors = append(fieldErrors, FieldError{Field: "avatarUrl", Message: msg})
			} else if updated.AvatarURL == nil || *updated.AvatarURL != trimmed {
				updated.AvatarURL = &trimmed
				changed = append(changed, "avatarUrl")
			}
		}
	}
	if req.PlatformRole != nil {
		role := *req.PlatformRole
		if !validRole(role) {
			fieldErrors = append(fieldErrors, FieldError{Field: "platformRole", Message: "Platform role must be super_admin, platform_admin, or user."})
		} else if role != updated.PlatformRole {
			updated.PlatformRole = role
			changed = append(changed, "platformRole")
		}
	}
	if len(fieldErrors) > 0 {
		return Account{}, validationError(http.StatusUnprocessableEntity, fieldErrors)
	}

	// The final active super administrator cannot be demoted.
	if current.PlatformRole == RoleSuperAdmin && updated.PlatformRole != RoleSuperAdmin &&
		current.Status == StatusActive {
		others, countErr := s.repo.CountActiveSuperAdminsExcluding(ctx, current.ID)
		if countErr != nil {
			return Account{}, mapRepoError(countErr)
		}
		if others == 0 {
			return Account{}, conflict("last_admin", "The final active super administrator cannot be demoted.")
		}
	}

	// The final active platform administrator cannot be demoted.
	if current.PlatformRole == RolePlatformAdmin && updated.PlatformRole != RolePlatformAdmin &&
		current.Status == StatusActive {
		others, countErr := s.repo.CountActiveAdminsExcluding(ctx, current.ID)
		if countErr != nil {
			return Account{}, mapRepoError(countErr)
		}
		if others == 0 {
			return Account{}, conflict("last_admin", "The final active platform administrator cannot be demoted.")
		}
	}

	if len(changed) == 0 {
		return updated, nil
	}

	now := s.now().UTC()
	updated.UpdatedAt = now
	updated.Version = current.Version + 1

	audit := AuditEntry{
		ID:            s.newID(),
		ActorID:       actor.AccountID,
		AccountID:     updated.ID,
		Action:        EventAccountUpdated,
		ChangedFields: changed,
		WorldID:       normalizeWorldID(req.WorldID),
		CorrelationID: httpx.CorrelationID(ctx),
		OccurredAt:    now,
	}
	if err := s.repo.Update(ctx, updated, current.Version, audit); err != nil {
		return Account{}, mapRepoError(err)
	}
	s.publish(ctx, EventAccountUpdated, updated, actor.AccountID, changed, now)
	return cloneAccount(updated), nil
}

// Deactivate soft-removes an account. Repeated deactivation is idempotent.
func (s *Service) Deactivate(ctx context.Context, actor Principal, id string, req DeactivateRequest) *ServiceError {
	if err := s.requireAdmin(actor); err != nil {
		return err
	}
	if err := s.checkWorldContext(ctx, actor, req.WorldID); err != nil {
		return err
	}
	if !validateUUID(id) {
		return notFound("account_not_found", "Account was not found.")
	}
	reason := strings.TrimSpace(req.Reason)
	if len(reason) > maxReasonLength {
		return validationError(http.StatusBadRequest, []FieldError{{
			Field:   "reason",
			Message: fmt.Sprintf("Reason must be at most %d characters.", maxReasonLength),
		}})
	}

	current, err := s.repo.Get(ctx, strings.ToLower(id))
	if err != nil {
		return mapRepoError(err)
	}
	if current.Status == StatusDeactivated {
		return nil
	}

	if current.Status == StatusActive && current.PlatformRole == RoleSuperAdmin {
		others, countErr := s.repo.CountActiveSuperAdminsExcluding(ctx, current.ID)
		if countErr != nil {
			return mapRepoError(countErr)
		}
		if others == 0 {
			return conflict("last_admin", "The final active super administrator cannot be deactivated.")
		}
	}

	if current.Status == StatusActive && current.PlatformRole == RolePlatformAdmin {
		others, countErr := s.repo.CountActiveAdminsExcluding(ctx, current.ID)
		if countErr != nil {
			return mapRepoError(countErr)
		}
		if others == 0 {
			return conflict("last_admin", "The final active platform administrator cannot be deactivated.")
		}
	}

	now := s.now().UTC()
	updated := cloneAccount(current)
	updated.Status = StatusDeactivated
	updated.DeactivatedAt = &now
	updated.UpdatedAt = now
	updated.Version = current.Version + 1

	changed := []string{"status", "deactivatedAt"}
	audit := AuditEntry{
		ID:            s.newID(),
		ActorID:       actor.AccountID,
		AccountID:     updated.ID,
		Action:        EventAccountDeactivated,
		ChangedFields: changed,
		WorldID:       normalizeWorldID(req.WorldID),
		CorrelationID: httpx.CorrelationID(ctx),
		Reason:        reason,
		OccurredAt:    now,
	}
	if err := s.repo.Update(ctx, updated, current.Version, audit); err != nil {
		return mapRepoError(err)
	}
	if s.sessions != nil {
		_ = s.sessions.RevokeAccountSessions(ctx, updated.ID, now)
	}
	s.publish(ctx, EventAccountDeactivated, updated, actor.AccountID, changed, now)
	return nil
}

// Activate moves a pending account to active without changing its role.
func (s *Service) Activate(ctx context.Context, actor Principal, id, worldID string) (Account, *ServiceError) {
	if err := s.requireAdmin(actor); err != nil {
		return Account{}, err
	}
	if err := s.checkWorldContext(ctx, actor, worldID); err != nil {
		return Account{}, err
	}
	if !validateUUID(id) {
		return Account{}, notFound("account_not_found", "Account was not found.")
	}

	current, err := s.repo.Get(ctx, strings.ToLower(id))
	if err != nil {
		return Account{}, mapRepoError(err)
	}
	if current.Status != StatusPending {
		return Account{}, conflict("invalid_state", "Only pending accounts can be activated.")
	}

	now := s.now().UTC()
	updated := cloneAccount(current)
	updated.Status = StatusActive
	updated.UpdatedAt = now
	updated.Version = current.Version + 1

	changed := []string{"status"}
	audit := AuditEntry{
		ID:            s.newID(),
		ActorID:       actor.AccountID,
		AccountID:     updated.ID,
		Action:        EventAccountActivated,
		ChangedFields: changed,
		WorldID:       normalizeWorldID(worldID),
		CorrelationID: httpx.CorrelationID(ctx),
		OccurredAt:    now,
	}
	if err := s.repo.Update(ctx, updated, current.Version, audit); err != nil {
		return Account{}, mapRepoError(err)
	}
	s.publish(ctx, EventAccountActivated, updated, actor.AccountID, changed, now)
	return cloneAccount(updated), nil
}

// Reactivate restores a deactivated account without restoring memberships or
// changing its platform role.
func (s *Service) Reactivate(ctx context.Context, actor Principal, id, worldID string) (Account, *ServiceError) {
	if err := s.requireAdmin(actor); err != nil {
		return Account{}, err
	}
	if err := s.checkWorldContext(ctx, actor, worldID); err != nil {
		return Account{}, err
	}
	if !validateUUID(id) {
		return Account{}, notFound("account_not_found", "Account was not found.")
	}

	current, err := s.repo.Get(ctx, strings.ToLower(id))
	if err != nil {
		return Account{}, mapRepoError(err)
	}
	if current.Status != StatusDeactivated {
		return Account{}, conflict("invalid_state", "Only deactivated accounts can be reactivated.")
	}

	now := s.now().UTC()
	updated := cloneAccount(current)
	updated.Status = StatusActive
	updated.DeactivatedAt = nil
	updated.UpdatedAt = now
	updated.Version = current.Version + 1

	changed := []string{"status", "deactivatedAt"}
	audit := AuditEntry{
		ID:            s.newID(),
		ActorID:       actor.AccountID,
		AccountID:     updated.ID,
		Action:        EventAccountReactivated,
		ChangedFields: changed,
		WorldID:       normalizeWorldID(worldID),
		CorrelationID: httpx.CorrelationID(ctx),
		OccurredAt:    now,
	}
	if err := s.repo.Update(ctx, updated, current.Version, audit); err != nil {
		return Account{}, mapRepoError(err)
	}
	s.publish(ctx, EventAccountReactivated, updated, actor.AccountID, changed, now)
	return cloneAccount(updated), nil
}

func encodeCursor(account Account) string {
	raw := strconv.FormatInt(account.CreatedAt.UTC().UnixNano(), 10) + "|" + account.ID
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
	return nanos, strings.ToLower(parts[1]), nil
}

func isAfterCursor(account Account, cursorNanos int64, cursorID string) bool {
	nanos := account.CreatedAt.UTC().UnixNano()
	if nanos != cursorNanos {
		return nanos < cursorNanos
	}
	return strings.ToLower(account.ID) > cursorID
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
