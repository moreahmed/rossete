package worlds

import "time"

// AIPreferences controls World-level AI assistance and recognition gates.
type AIPreferences struct {
	AssistantEnabled       bool `json:"assistantEnabled"`
	EntityDetectionEnabled bool `json:"entityDetectionEnabled"`
	AutoLinkingEnabled     bool `json:"autoLinkingEnabled"`
}

// AppearancePreferences controls the workspace appearance for a World.
type AppearancePreferences struct {
	ColorMode   string  `json:"colorMode"`
	AccentColor *string `json:"accentColor"`
}

// Preferences is the typed, allow-listed set of World preference values.
type Preferences struct {
	AI         AIPreferences         `json:"ai"`
	Appearance AppearancePreferences `json:"appearance"`
}

// WorldPreferences is the canonical API representation of effective World
// preference values and the shared World resource version.
type WorldPreferences struct {
	WorldID    string                `json:"worldId"`
	AI         AIPreferences         `json:"ai"`
	Appearance AppearancePreferences `json:"appearance"`
	UpdatedAt  time.Time             `json:"updatedAt"`
	Version    int                   `json:"version"`
}

// AIUpdate is the merge-patch payload for AI preferences. Nil pointers mean
// the setting was omitted from the request.
type AIUpdate struct {
	AssistantEnabled       *bool
	EntityDetectionEnabled *bool
	AutoLinkingEnabled     *bool
}

// AppearanceUpdate is the merge-patch payload for appearance preferences.
type AppearanceUpdate struct {
	ColorMode      *string
	AccentColor    *string
	AccentColorSet bool
}

// UpdatePreferencesRequest is the strict merge-patch payload for
// PATCH /api/v1/worlds/{worldId}/preferences.
type UpdatePreferencesRequest struct {
	AI         *AIUpdate
	Appearance *AppearanceUpdate
}

func (r UpdatePreferencesRequest) empty() bool {
	if r.AI != nil && (r.AI.AssistantEnabled != nil || r.AI.EntityDetectionEnabled != nil || r.AI.AutoLinkingEnabled != nil) {
		return false
	}
	if r.Appearance != nil && (r.Appearance.ColorMode != nil || r.Appearance.AccentColorSet) {
		return false
	}
	return true
}

// DefaultPreferences returns the documented server-owned defaults.
func DefaultPreferences() Preferences {
	return Preferences{
		AI: AIPreferences{
			AssistantEnabled:       true,
			EntityDetectionEnabled: true,
			AutoLinkingEnabled:     true,
		},
		Appearance: AppearancePreferences{
			ColorMode:   "system",
			AccentColor: nil,
		},
	}
}

func clonePreferences(preferences Preferences) Preferences {
	clone := preferences
	if preferences.Appearance.AccentColor != nil {
		value := *preferences.Appearance.AccentColor
		clone.Appearance.AccentColor = &value
	}
	return clone
}

func preferencesInitialized(preferences Preferences) bool {
	return preferences.Appearance.ColorMode != ""
}

func effectivePreferences(preferences Preferences) Preferences {
	if !preferencesInitialized(preferences) {
		return DefaultPreferences()
	}
	return clonePreferences(preferences)
}

func preferencesEqual(a, b Preferences) bool {
	if a.AI != b.AI || a.Appearance.ColorMode != b.Appearance.ColorMode {
		return false
	}
	if a.Appearance.AccentColor == nil || b.Appearance.AccentColor == nil {
		return a.Appearance.AccentColor == nil && b.Appearance.AccentColor == nil
	}
	return *a.Appearance.AccentColor == *b.Appearance.AccentColor
}

func preferencesResource(world World) WorldPreferences {
	preferences := effectivePreferences(world.Preferences)
	updatedAt := world.PreferencesUpdatedAt
	if updatedAt.IsZero() {
		updatedAt = world.UpdatedAt
	}
	return WorldPreferences{
		WorldID:    world.ID,
		AI:         preferences.AI,
		Appearance: preferences.Appearance,
		UpdatedAt:  updatedAt.UTC(),
		Version:    world.Version,
	}
}

func isValidColorMode(colorMode string) bool {
	switch colorMode {
	case "light", "dark", "system":
		return true
	default:
		return false
	}
}

func validatePreferences(preferences Preferences) []FieldError {
	fields := make([]FieldError, 0)
	if !isValidColorMode(preferences.Appearance.ColorMode) {
		fields = append(fields, FieldError{
			Field:   "appearance.colorMode",
			Message: "Color mode must be light, dark, or system.",
		})
	}
	if preferences.Appearance.AccentColor != nil &&
		!accentColorPattern.MatchString(*preferences.Appearance.AccentColor) {
		fields = append(fields, FieldError{
			Field:   "appearance.accentColor",
			Message: "Accent color must be a six-digit hex color such as #112233.",
		})
	}
	return fields
}

func unchangedPreferenceFieldErrors(req UpdatePreferencesRequest, current Preferences) []FieldError {
	fields := make([]FieldError, 0, 5)
	appendIfEqual := func(field string, provided bool, unchanged bool) {
		if provided && unchanged {
			fields = append(fields, FieldError{
				Field:   field,
				Message: "Value must differ from the current setting.",
			})
		}
	}
	if req.AI != nil {
		appendIfEqual("ai.assistantEnabled", req.AI.AssistantEnabled != nil,
			req.AI.AssistantEnabled != nil && *req.AI.AssistantEnabled == current.AI.AssistantEnabled)
		appendIfEqual("ai.entityDetectionEnabled", req.AI.EntityDetectionEnabled != nil,
			req.AI.EntityDetectionEnabled != nil && *req.AI.EntityDetectionEnabled == current.AI.EntityDetectionEnabled)
		appendIfEqual("ai.autoLinkingEnabled", req.AI.AutoLinkingEnabled != nil,
			req.AI.AutoLinkingEnabled != nil && *req.AI.AutoLinkingEnabled == current.AI.AutoLinkingEnabled)
	}
	if req.Appearance != nil {
		appendIfEqual("appearance.colorMode", req.Appearance.ColorMode != nil,
			req.Appearance.ColorMode != nil && *req.Appearance.ColorMode == current.Appearance.ColorMode)
		if req.Appearance.AccentColorSet {
			unchanged := optionalTextEqual(req.Appearance.AccentColor, current.Appearance.AccentColor)
			appendIfEqual("appearance.accentColor", true, unchanged)
		}
	}
	return fields
}

func changedPreferencePaths(current, next Preferences) []string {
	changed := make([]string, 0, 5)
	if current.AI.AssistantEnabled != next.AI.AssistantEnabled {
		changed = append(changed, "ai.assistantEnabled")
	}
	if current.AI.EntityDetectionEnabled != next.AI.EntityDetectionEnabled {
		changed = append(changed, "ai.entityDetectionEnabled")
	}
	if current.AI.AutoLinkingEnabled != next.AI.AutoLinkingEnabled {
		changed = append(changed, "ai.autoLinkingEnabled")
	}
	if current.Appearance.ColorMode != next.Appearance.ColorMode {
		changed = append(changed, "appearance.colorMode")
	}
	if !optionalTextEqual(current.Appearance.AccentColor, next.Appearance.AccentColor) {
		changed = append(changed, "appearance.accentColor")
	}
	return changed
}
