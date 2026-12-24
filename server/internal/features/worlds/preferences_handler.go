package worlds

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strconv"

	"rossete/internal/features/accounts"
	"rossete/internal/platform/httpx"
)

func (h *Handler) getPreferences(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	preferences, canUpdate, svcErr := h.service.GetPreferences(r.Context(), actor, r.PathValue("worldId"))
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	w.Header().Set("ETag", etag(preferences.Version))
	w.Header().Set("X-Rossete-Can-Update-Preferences", strconv.FormatBool(canUpdate))
	httpx.WriteJSON(w, http.StatusOK, preferences)
}

func (h *Handler) updatePreferences(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	req, svcErr := parseUpdatePreferences(w, r)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	preferences, svcErr := h.service.UpdatePreferences(
		r.Context(), actor, r.PathValue("worldId"), req, r.Header.Get("If-Match"),
	)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	w.Header().Set("ETag", etag(preferences.Version))
	w.Header().Set("X-Rossete-Can-Update-Preferences", "true")
	httpx.WriteJSON(w, http.StatusOK, preferences)
}

func (h *Handler) resetPreferences(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	preferences, svcErr := h.service.ResetPreferences(
		r.Context(), actor, r.PathValue("worldId"), r.Header.Get("If-Match"),
	)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	w.Header().Set("ETag", etag(preferences.Version))
	w.Header().Set("X-Rossete-Can-Update-Preferences", "true")
	httpx.WriteJSON(w, http.StatusOK, preferences)
}

func parseUpdatePreferences(w http.ResponseWriter, r *http.Request) (UpdatePreferencesRequest, *ServiceError) {
	body := http.MaxBytesReader(w, r.Body, httpx.MaxBodyBytes)
	raw, err := io.ReadAll(body)
	if err != nil {
		return UpdatePreferencesRequest{}, badRequest("invalid_request", "Request body must be a valid JSON object.")
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return UpdatePreferencesRequest{}, badRequest("invalid_request", "Request body must be a valid JSON object.")
	}
	var object map[string]json.RawMessage
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	if err := decoder.Decode(&object); err != nil || object == nil {
		return UpdatePreferencesRequest{}, badRequest("invalid_request", "Request body must be a valid JSON object.")
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return UpdatePreferencesRequest{}, badRequest("invalid_request", "Request body must be a valid JSON object.")
	}

	req := UpdatePreferencesRequest{}
	fieldErrors := make([]FieldError, 0)
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := object[key]
		switch key {
		case "ai":
			if ai, ok := parseAIUpdate(value, &fieldErrors); ok {
				req.AI = ai
			}
		case "appearance":
			if appearance, ok := parseAppearanceUpdate(value, &fieldErrors); ok {
				req.Appearance = appearance
			}
		default:
			fieldErrors = append(fieldErrors, FieldError{
				Field:   key,
				Message: "Unknown preference setting.",
			})
		}
	}
	if len(fieldErrors) > 0 {
		return UpdatePreferencesRequest{}, validationError(http.StatusUnprocessableEntity, fieldErrors)
	}
	return req, nil
}

func parseAIUpdate(raw json.RawMessage, fieldErrors *[]FieldError) (*AIUpdate, bool) {
	object, ok := decodePreferenceObject(raw, "ai", fieldErrors)
	if !ok {
		return nil, false
	}
	update := &AIUpdate{}
	keys := sortedRawKeys(object)
	for _, key := range keys {
		value := object[key]
		switch key {
		case "assistantEnabled":
			if parsed, ok := parsePreferenceBool(value, "ai.assistantEnabled", fieldErrors); ok {
				update.AssistantEnabled = &parsed
			}
		case "entityDetectionEnabled":
			if parsed, ok := parsePreferenceBool(value, "ai.entityDetectionEnabled", fieldErrors); ok {
				update.EntityDetectionEnabled = &parsed
			}
		case "autoLinkingEnabled":
			if parsed, ok := parsePreferenceBool(value, "ai.autoLinkingEnabled", fieldErrors); ok {
				update.AutoLinkingEnabled = &parsed
			}
		default:
			*fieldErrors = append(*fieldErrors, FieldError{
				Field:   "ai." + key,
				Message: "Unknown preference setting.",
			})
		}
	}
	return update, true
}

func parseAppearanceUpdate(raw json.RawMessage, fieldErrors *[]FieldError) (*AppearanceUpdate, bool) {
	object, ok := decodePreferenceObject(raw, "appearance", fieldErrors)
	if !ok {
		return nil, false
	}
	update := &AppearanceUpdate{}
	keys := sortedRawKeys(object)
	for _, key := range keys {
		value := object[key]
		switch key {
		case "colorMode":
			if isJSONNull(value) {
				*fieldErrors = append(*fieldErrors, FieldError{
					Field:   "appearance.colorMode",
					Message: "Color mode must be light, dark, or system.",
				})
				continue
			}
			var colorMode string
			if err := json.Unmarshal(value, &colorMode); err != nil || !isValidColorMode(colorMode) {
				*fieldErrors = append(*fieldErrors, FieldError{
					Field:   "appearance.colorMode",
					Message: "Color mode must be light, dark, or system.",
				})
				continue
			}
			update.ColorMode = &colorMode
		case "accentColor":
			update.AccentColorSet = true
			if isJSONNull(value) {
				update.AccentColor = nil
				continue
			}
			var accentColor string
			if err := json.Unmarshal(value, &accentColor); err != nil ||
				!accentColorPattern.MatchString(accentColor) {
				*fieldErrors = append(*fieldErrors, FieldError{
					Field:   "appearance.accentColor",
					Message: "Accent color must be a six-digit hex color such as #112233.",
				})
				continue
			}
			update.AccentColor = &accentColor
		default:
			*fieldErrors = append(*fieldErrors, FieldError{
				Field:   "appearance." + key,
				Message: "Unknown preference setting.",
			})
		}
	}
	return update, true
}

func decodePreferenceObject(raw json.RawMessage, field string, fieldErrors *[]FieldError) (map[string]json.RawMessage, bool) {
	if isJSONNull(raw) {
		*fieldErrors = append(*fieldErrors, FieldError{
			Field:   field,
			Message: "Preference section must be an object.",
		})
		return nil, false
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		*fieldErrors = append(*fieldErrors, FieldError{
			Field:   field,
			Message: "Preference section must be an object.",
		})
		return nil, false
	}
	return object, true
}

func parsePreferenceBool(raw json.RawMessage, field string, fieldErrors *[]FieldError) (bool, bool) {
	if isJSONNull(raw) {
		*fieldErrors = append(*fieldErrors, FieldError{
			Field:   field,
			Message: "Value must be a boolean.",
		})
		return false, false
	}
	var value bool
	if err := json.Unmarshal(raw, &value); err != nil {
		*fieldErrors = append(*fieldErrors, FieldError{
			Field:   field,
			Message: "Value must be a boolean.",
		})
		return false, false
	}
	return value, true
}

func sortedRawKeys(object map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
