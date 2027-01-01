package worlds

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"

	"rossete/internal/features/accounts"
	"rossete/internal/platform/httpx"
)

type Handler struct {
	service *Service
	auth    accounts.Authenticator
	logger  *log.Logger
}

func NewHandler(service *Service, auth accounts.Authenticator, logger *log.Logger) *Handler {
	if logger == nil {
		logger = log.Default()
	}
	return &Handler{service: service, auth: auth, logger: logger}
}

// Register wires all World endpoints onto mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/worlds", h.withAuthenticated(h.list))
	mux.HandleFunc("POST /api/v1/worlds", h.withAuthenticated(h.create))
	mux.HandleFunc("GET /api/v1/worlds/deleted", h.withAuthenticated(h.listDeleted))
	mux.HandleFunc("GET /api/v1/worlds/{worldId}", h.withAuthenticated(h.get))
	mux.HandleFunc("PATCH /api/v1/worlds/{worldId}", h.withAuthenticated(h.update))
	mux.HandleFunc("DELETE /api/v1/worlds/{worldId}", h.withAuthenticated(h.delete))
	mux.HandleFunc("POST /api/v1/worlds/{worldId}/restore", h.withAuthenticated(h.restore))
	mux.HandleFunc("GET /api/v1/worlds/{worldId}/preferences", h.withAuthenticated(h.getPreferences))
	mux.HandleFunc("PATCH /api/v1/worlds/{worldId}/preferences", h.withAuthenticated(h.updatePreferences))
	mux.HandleFunc("DELETE /api/v1/worlds/{worldId}/preferences", h.withAuthenticated(h.resetPreferences))
}

type actorHandler func(w http.ResponseWriter, r *http.Request, actor accounts.Principal)

func (h *Handler) authenticateRequest(w http.ResponseWriter, r *http.Request) (accounts.Principal, bool) {
	token, ok := bearerToken(r)
	if !ok {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeServiceError(w, r, h.logger, unauthorized("Authentication required."))
		return accounts.Principal{}, false
	}
	actor, err := h.auth.Authenticate(r.Context(), token)
	if err != nil {
		if errors.Is(err, accounts.ErrUnauthenticated) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeServiceError(w, r, h.logger, unauthorized("Authentication required or account is inactive."))
			return accounts.Principal{}, false
		}
		writeServiceError(w, r, h.logger, unavailable("Authentication service is temporarily unavailable."))
		return accounts.Principal{}, false
	}
	if actor.AccountID == "" || (actor.Status != "" && actor.Status != accounts.StatusActive) {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeServiceError(w, r, h.logger, unauthorized("Authentication required or account is inactive."))
		return accounts.Principal{}, false
	}
	return actor, true
}

func (h *Handler) withAuthenticated(next actorHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.authenticateRequest(w, r)
		if !ok {
			return
		}
		next(w, r, actor)
	}
}

func bearerToken(r *http.Request) (string, bool) {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if header == "" {
		return "", false
	}
	parts := strings.SplitN(header, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", false
	}
	token := strings.TrimSpace(parts[1])
	if token == "" {
		return "", false
	}
	return token, true
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	req, ok := h.parseListRequest(w, r, false)
	if !ok {
		return
	}
	page, svcErr := h.service.List(r.Context(), actor, req)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *Handler) listDeleted(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	req, ok := h.parseListRequest(w, r, true)
	if !ok {
		return
	}
	page, svcErr := h.service.List(r.Context(), actor, req)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *Handler) parseListRequest(w http.ResponseWriter, r *http.Request, deleted bool) (ListRequest, bool) {
	values := r.URL.Query()
	req := ListRequest{
		Query:   values.Get("query"),
		Cursor:  values.Get("cursor"),
		Deleted: deleted,
	}
	if values.Has("limit") && values.Get("limit") != "" {
		limit, err := strconv.Atoi(values.Get("limit"))
		if err != nil || limit < 1 || limit > 100 {
			writeServiceError(w, r, h.logger, validationError(http.StatusBadRequest, []FieldError{{
				Field:   "limit",
				Message: "Limit must be an integer between 1 and 100.",
			}}))
			return ListRequest{}, false
		}
		req.Limit = limit
	}
	return req, true
}

type createBody struct {
	Name        json.RawMessage `json:"name"`
	Description json.RawMessage `json:"description"`
	Genre       json.RawMessage `json:"genre"`
	Theme       json.RawMessage `json:"theme"`
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	var body createBody
	if err := httpx.DecodeJSONStrict(w, r, &body); err != nil {
		writeServiceError(w, r, h.logger, badRequest("invalid_request", "Request body must be a valid JSON object with no unknown fields."))
		return
	}
	req := CreateRequest{}
	fieldErrors := make([]FieldError, 0)
	if rawPresent(body.Name) {
		if isJSONNull(body.Name) {
			fieldErrors = append(fieldErrors, FieldError{Field: "name", Message: "Name cannot be null."})
		} else if err := json.Unmarshal(body.Name, &req.Name); err != nil {
			fieldErrors = append(fieldErrors, FieldError{Field: "name", Message: "Name must be a string."})
		}
	}
	if rawPresent(body.Description) {
		if !isJSONNull(body.Description) {
			var value string
			if err := json.Unmarshal(body.Description, &value); err != nil {
				fieldErrors = append(fieldErrors, FieldError{Field: "description", Message: "Description must be a string or null."})
			} else {
				req.Description = &value
			}
		}
	}
	if rawPresent(body.Genre) {
		if !isJSONNull(body.Genre) {
			var value string
			if err := json.Unmarshal(body.Genre, &value); err != nil {
				fieldErrors = append(fieldErrors, FieldError{Field: "genre", Message: "Genre must be a string or null."})
			} else {
				req.Genre = &value
			}
		}
	}
	if rawPresent(body.Theme) {
		req.ThemeSet = true
		if isJSONNull(body.Theme) {
			fieldErrors = append(fieldErrors, FieldError{Field: "theme", Message: "Theme must be an object."})
		} else {
			theme, svcErr := parseTheme(body.Theme, &fieldErrors)
			if svcErr != nil {
				writeServiceError(w, r, h.logger, svcErr)
				return
			}
			req.Theme = theme
		}
	}
	if len(fieldErrors) > 0 {
		writeServiceError(w, r, h.logger, validationError(http.StatusUnprocessableEntity, fieldErrors))
		return
	}

	world, svcErr := h.service.Create(r.Context(), actor, req, r.Header.Get("Idempotency-Key"))
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	w.Header().Set("ETag", etag(world.Version))
	w.Header().Set("Location", "/api/v1/worlds/"+world.ID)
	httpx.WriteJSON(w, http.StatusCreated, world)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	world, svcErr := h.service.Get(r.Context(), actor, r.PathValue("worldId"))
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	w.Header().Set("ETag", etag(world.Version))
	httpx.WriteJSON(w, http.StatusOK, world)
}

type updateBody struct {
	Name        json.RawMessage `json:"name"`
	Description json.RawMessage `json:"description"`
	Genre       json.RawMessage `json:"genre"`
	Theme       json.RawMessage `json:"theme"`
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	var body updateBody
	if err := httpx.DecodeJSONStrict(w, r, &body); err != nil {
		writeServiceError(w, r, h.logger, badRequest("invalid_request", "Request body must be a valid JSON merge patch with no unknown fields."))
		return
	}
	req := UpdateRequest{}
	fieldErrors := make([]FieldError, 0)
	if rawPresent(body.Name) {
		if isJSONNull(body.Name) {
			fieldErrors = append(fieldErrors, FieldError{Field: "name", Message: "Name cannot be null."})
		} else {
			var value string
			if err := json.Unmarshal(body.Name, &value); err != nil {
				fieldErrors = append(fieldErrors, FieldError{Field: "name", Message: "Name must be a string."})
			} else {
				req.Name = &value
			}
		}
	}
	if rawPresent(body.Description) {
		req.DescriptionSet = true
		if !isJSONNull(body.Description) {
			var value string
			if err := json.Unmarshal(body.Description, &value); err != nil {
				fieldErrors = append(fieldErrors, FieldError{Field: "description", Message: "Description must be a string or null."})
			} else {
				req.Description = &value
			}
		}
	}
	if rawPresent(body.Genre) {
		req.GenreSet = true
		if !isJSONNull(body.Genre) {
			var value string
			if err := json.Unmarshal(body.Genre, &value); err != nil {
				fieldErrors = append(fieldErrors, FieldError{Field: "genre", Message: "Genre must be a string or null."})
			} else {
				req.Genre = &value
			}
		}
	}
	if rawPresent(body.Theme) {
		req.ThemeSet = true
		if isJSONNull(body.Theme) {
			fieldErrors = append(fieldErrors, FieldError{Field: "theme", Message: "Theme must be an object."})
		} else {
			theme, svcErr := parseTheme(body.Theme, &fieldErrors)
			if svcErr != nil {
				writeServiceError(w, r, h.logger, svcErr)
				return
			}
			req.Theme = theme
		}
	}
	if len(fieldErrors) > 0 {
		writeServiceError(w, r, h.logger, validationError(http.StatusUnprocessableEntity, fieldErrors))
		return
	}

	world, svcErr := h.service.Update(r.Context(), actor, r.PathValue("worldId"), req, r.Header.Get("If-Match"))
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	w.Header().Set("ETag", etag(world.Version))
	httpx.WriteJSON(w, http.StatusOK, world)
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	if svcErr := h.service.Delete(r.Context(), actor, r.PathValue("worldId"), r.Header.Get("If-Match")); svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) restore(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	world, svcErr := h.service.Restore(r.Context(), actor, r.PathValue("worldId"), r.Header.Get("If-Match"))
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	w.Header().Set("ETag", etag(world.Version))
	httpx.WriteJSON(w, http.StatusOK, world)
}

func parseTheme(raw json.RawMessage, fieldErrors *[]FieldError) (*Theme, *ServiceError) {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		*fieldErrors = append(*fieldErrors, FieldError{Field: "theme", Message: "Theme must be an object."})
		return nil, nil
	}
	theme := &Theme{}
	for key, value := range object {
		switch key {
		case "colorMode":
			if isJSONNull(value) {
				*fieldErrors = append(*fieldErrors, FieldError{Field: "theme.colorMode", Message: "Color mode cannot be null."})
				continue
			}
			var colorMode string
			if err := json.Unmarshal(value, &colorMode); err != nil {
				*fieldErrors = append(*fieldErrors, FieldError{Field: "theme.colorMode", Message: "Color mode must be a string."})
				continue
			}
			theme.ColorMode = colorMode
			theme.colorModeSet = true
		case "accentColor":
			if isJSONNull(value) {
				*fieldErrors = append(*fieldErrors, FieldError{Field: "theme.accentColor", Message: "Accent color cannot be null."})
				continue
			}
			var accentColor string
			if err := json.Unmarshal(value, &accentColor); err != nil {
				*fieldErrors = append(*fieldErrors, FieldError{Field: "theme.accentColor", Message: "Accent color must be a string."})
				continue
			}
			theme.AccentColor = &accentColor
		default:
			return nil, badRequest("invalid_request", "Theme contains an unsupported setting.")
		}
	}
	return theme, nil
}

func rawPresent(raw json.RawMessage) bool {
	return len(raw) > 0
}

func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func etag(version int) string {
	return fmt.Sprintf("\"%d\"", version)
}

func writeServiceError(w http.ResponseWriter, r *http.Request, logger *log.Logger, svcErr *ServiceError) {
	if svcErr == nil {
		return
	}
	if svcErr.Status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	if svcErr.CurrentVersion != nil {
		w.Header().Set("ETag", etag(*svcErr.CurrentVersion))
	}
	if svcErr.RetryAfterSeconds != nil {
		w.Header().Set("Retry-After", strconv.Itoa(*svcErr.RetryAfterSeconds))
	}
	if svcErr.Status >= 500 {
		if logger == nil {
			logger = log.Default()
		}
		logger.Printf("world request failed method=%s path=%s code=%s request_id=%s", r.Method, r.URL.Path, svcErr.Code, httpx.CorrelationID(r.Context()))
	}
	httpx.WriteJSON(w, svcErr.Status, ErrorResponse{
		Code:              svcErr.Code,
		Message:           svcErr.Message,
		FieldErrors:       svcErr.FieldErrors,
		RetryAfterSeconds: svcErr.RetryAfterSeconds,
	})
}
