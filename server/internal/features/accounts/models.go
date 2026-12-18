package accounts

import (
	"crypto/rand"
	"fmt"
	"time"
)

// AccountStatus represents the lifecycle state of a user account.
type AccountStatus string

const (
	StatusPending     AccountStatus = "pending"
	StatusActive      AccountStatus = "active"
	StatusDeactivated AccountStatus = "deactivated"
)

// PlatformRole represents platform-wide capabilities granted to an account.
type PlatformRole string

const (
	RoleSuperAdmin    PlatformRole = "super_admin"
	RolePlatformAdmin PlatformRole = "platform_admin"
	RoleUser          PlatformRole = "user"
)

// Account is the aggregate root for user identity and account lifecycle.
// World memberships deliberately live outside this aggregate.
type Account struct {
	ID            string        `json:"id"`
	Email         string        `json:"email"`
	DisplayName   string        `json:"displayName"`
	AvatarURL     *string       `json:"avatarUrl"`
	Status        AccountStatus `json:"status"`
	PlatformRole  PlatformRole  `json:"platformRole"`
	CreatedAt     time.Time     `json:"createdAt"`
	UpdatedAt     time.Time     `json:"updatedAt"`
	DeactivatedAt *time.Time    `json:"deactivatedAt"`
	Version       int           `json:"version"`
}

// AccountPage is the cursor-paginated account list response.
type AccountPage struct {
	Items      []Account `json:"items"`
	NextCursor *string   `json:"nextCursor"`
}

// FieldError describes a single validation failure for an API field.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ErrorResponse is the canonical API error envelope.
type ErrorResponse struct {
	Code              string       `json:"code"`
	Message           string       `json:"message"`
	FieldErrors       []FieldError `json:"fieldErrors,omitempty"`
	RetryAfterSeconds *int         `json:"retryAfterSeconds,omitempty"`
}

// CreateRequest is the payload for POST /api/v1/admin/accounts.
type CreateRequest struct {
	Email           string        `json:"email"`
	DisplayName     string        `json:"displayName"`
	AvatarURL       *string       `json:"avatarUrl"`
	InitialPassword string        `json:"initialPassword"`
	PlatformRole    PlatformRole  `json:"platformRole"`
	Status          AccountStatus `json:"status"`
	WorldID         string        `json:"-"`
}

// UpdateRequest is the merge-patch payload for PATCH /api/v1/admin/accounts/{id}.
// Nil pointers mean the field was absent. AvatarURLSet distinguishes absent from null.
type UpdateRequest struct {
	DisplayName  *string
	AvatarURL    *string
	AvatarURLSet bool
	PlatformRole *PlatformRole
	WorldID      string
}

// DeactivateRequest is the optional payload for DELETE /api/v1/admin/accounts/{id}.
type DeactivateRequest struct {
	Reason  string `json:"reason"`
	WorldID string `json:"-"`
}

// ListRequest contains filters and pagination for listing accounts.
type ListRequest struct {
	Query        string
	Status       *AccountStatus
	PlatformRole *PlatformRole
	Cursor       string
	Limit        int
	WorldID      string
}

// Principal is the authenticated caller resolved from a bearer token.
type Principal struct {
	AccountID    string
	PlatformRole PlatformRole
	Status       AccountStatus
}

// LoginRequest is the payload for POST /api/v1/auth/login.
type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// RefreshRequest is the payload for POST /api/v1/auth/refresh.
type RefreshRequest struct {
	RefreshToken string `json:"refreshToken"`
}

// LogoutRequest is the payload for POST /api/v1/auth/logout.
type LogoutRequest struct {
	RefreshToken string `json:"refreshToken"`
}

// AuthenticatedAccount is the account identity returned by authentication
// endpoints. It intentionally excludes credentials and lifecycle timestamps.
type AuthenticatedAccount struct {
	ID           string        `json:"id"`
	Email        string        `json:"email"`
	DisplayName  string        `json:"displayName"`
	Status       AccountStatus `json:"status"`
	PlatformRole PlatformRole  `json:"platformRole"`
}

// LoginResponse is returned by login and refresh.
type LoginResponse struct {
	AccessToken  string               `json:"accessToken"`
	RefreshToken string               `json:"refreshToken"`
	ExpiresAt    time.Time            `json:"expiresAt"`
	Account      AuthenticatedAccount `json:"account"`
}

func authenticatedAccount(account Account) AuthenticatedAccount {
	return AuthenticatedAccount{
		ID:           account.ID,
		Email:        account.Email,
		DisplayName:  account.DisplayName,
		Status:       account.Status,
		PlatformRole: account.PlatformRole,
	}
}

// Credential is the authentication record associated one-to-one with an
// account. Password hashes are never serialized into API responses, audits, or
// domain events.
type Credential struct {
	AccountID         string
	PasswordHash      string
	PasswordChangedAt *time.Time
	FailedLoginCount  int
	LockedUntil       *time.Time
}

func cloneCredential(credential Credential) Credential {
	clone := credential
	clone.PasswordChangedAt = cloneTimePtr(credential.PasswordChangedAt)
	clone.LockedUntil = cloneTimePtr(credential.LockedUntil)
	return clone
}

// AuditEntry captures one account mutation for the audit trail.
type AuditEntry struct {
	ID            string    `json:"id"`
	ActorID       string    `json:"actorId"`
	AccountID     string    `json:"accountId"`
	Action        string    `json:"action"`
	ChangedFields []string  `json:"changedFields"`
	WorldID       string    `json:"worldId,omitempty"`
	CorrelationID string    `json:"correlationId,omitempty"`
	Reason        string    `json:"reason,omitempty"`
	OccurredAt    time.Time `json:"occurredAt"`
}

// Event is a domain event published after the account transaction commits.
type Event struct {
	Type          string    `json:"type"`
	AccountID     string    `json:"accountId"`
	ActorID       string    `json:"actorId,omitempty"`
	Version       int       `json:"version"`
	ChangedFields []string  `json:"changedFields,omitempty"`
	CorrelationID string    `json:"correlationId,omitempty"`
	OccurredAt    time.Time `json:"occurredAt"`
}

// Event type constants.
const (
	EventAccountCreated     = "account.created"
	EventAccountUpdated     = "account.updated"
	EventAccountActivated   = "account.activated"
	EventAccountDeactivated = "account.deactivated"
	EventAccountReactivated = "account.reactivated"
)

func validStatus(status AccountStatus) bool {
	switch status {
	case StatusPending, StatusActive, StatusDeactivated:
		return true
	default:
		return false
	}
}

func validRole(role PlatformRole) bool {
	return role == RoleSuperAdmin || role == RolePlatformAdmin || role == RoleUser
}

// newUUID generates a random RFC 4122 version 4 UUID.
func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand failing is unrecoverable for identity generation.
		panic(fmt.Sprintf("generate uuid: %v", err))
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func cloneTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := *t
	return &v
}

func cloneStringPtr(s *string) *string {
	if s == nil {
		return nil
	}
	v := *s
	return &v
}
