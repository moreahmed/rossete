package worlds

import (
	"time"
)

// WorldStatus represents the lifecycle state of a World.
type WorldStatus string

const (
	StatusActive  WorldStatus = "active"
	StatusDeleted WorldStatus = "deleted"
)

// Theme is the typed, allow-listed World appearance configuration.
type Theme struct {
	ColorMode   string  `json:"colorMode,omitempty"`
	AccentColor *string `json:"accentColor,omitempty"`

	// colorModeSet tracks explicit presence when parsing a PATCH payload so an
	// empty string is rejected instead of treated as an omitted property.
	colorModeSet bool
}

// DefaultTheme is applied when a World is created without a theme.
func DefaultTheme() Theme {
	return Theme{ColorMode: "system"}
}

func cloneTheme(theme Theme) Theme {
	clone := theme
	if theme.AccentColor != nil {
		value := *theme.AccentColor
		clone.AccentColor = &value
	}
	return clone
}

func themesEqual(a, b Theme) bool {
	if a.ColorMode != b.ColorMode {
		return false
	}
	if a.AccentColor == nil || b.AccentColor == nil {
		return a.AccentColor == nil && b.AccentColor == nil
	}
	return *a.AccentColor == *b.AccentColor
}

// World is the canonical shared container for a creative universe.
type World struct {
	ID                   string      `json:"id"`
	OwnerAccountID       string      `json:"ownerAccountId"`
	Name                 string      `json:"name"`
	Description          *string     `json:"description"`
	Genre                *string     `json:"genre"`
	Theme                Theme       `json:"theme"`
	Preferences          Preferences `json:"-"`
	PreferencesUpdatedAt time.Time   `json:"-"`
	Status               WorldStatus `json:"status"`
	CreatedAt            time.Time   `json:"createdAt"`
	UpdatedAt            time.Time   `json:"updatedAt"`
	DeletedAt            *time.Time  `json:"deletedAt"`
	Version              int         `json:"version"`
}

// WorldCreationIdempotencyRetention is how long a create retry key replays.
const WorldCreationIdempotencyRetention = 24 * time.Hour

// IdempotencyRecord maps a World create retry key to a persisted World.
type IdempotencyRecord struct {
	ActorID   string
	Key       string
	WorldID   string
	CreatedAt time.Time
}

// WorldPage is the cursor-paginated World list response.
type WorldPage struct {
	Items      []World `json:"items"`
	NextCursor *string `json:"nextCursor"`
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

// CreateRequest is the payload for POST /api/v1/worlds.
type CreateRequest struct {
	Name        string
	Description *string
	Genre       *string
	Theme       *Theme
	ThemeSet    bool
}

// UpdateRequest is the merge-patch payload for PATCH /api/v1/worlds/{worldId}.
// Set flags distinguish an absent nullable field from an explicit null.
type UpdateRequest struct {
	Name           *string
	Description    *string
	DescriptionSet bool
	Genre          *string
	GenreSet       bool
	Theme          *Theme
	ThemeSet       bool
}

// ListRequest contains search and pagination for listing Worlds.
type ListRequest struct {
	Query   string
	Cursor  string
	Limit   int
	Deleted bool
}

// AuditEntry captures one World mutation for the audit trail.
type AuditEntry struct {
	ID            string
	ActorID       string
	WorldID       string
	Action        string
	ChangedFields []string
	CorrelationID string
	OccurredAt    time.Time
}

// Event is a World lifecycle domain event published after commit.
type Event struct {
	Type          string    `json:"type"`
	WorldID       string    `json:"worldId"`
	ActorID       string    `json:"actorId,omitempty"`
	Version       int       `json:"version"`
	ChangedFields []string  `json:"changedFields,omitempty"`
	CorrelationID string    `json:"correlationId,omitempty"`
	OccurredAt    time.Time `json:"occurredAt"`
}

const (
	EventWorldCreated            = "world.created"
	EventWorldUpdated            = "world.updated"
	EventWorldDeleted            = "world.deleted"
	EventWorldRestored           = "world.restored"
	EventWorldPreferencesUpdated = "world.preferences.updated"
	EventWorldPreferencesReset   = "world.preferences.reset"
)

func cloneWorld(world World) World {
	clone := world
	clone.Theme = cloneTheme(world.Theme)
	clone.Preferences = clonePreferences(world.Preferences)
	if world.Description != nil {
		value := *world.Description
		clone.Description = &value
	}
	if world.Genre != nil {
		value := *world.Genre
		clone.Genre = &value
	}
	if world.DeletedAt != nil {
		value := *world.DeletedAt
		clone.DeletedAt = &value
	}
	return clone
}

func cloneAudit(entry AuditEntry) AuditEntry {
	clone := entry
	clone.ChangedFields = append([]string(nil), entry.ChangedFields...)
	return clone
}
