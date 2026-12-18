package accounts

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"

	"rossete/internal/platform/httpx"
)

type Handler struct {
	service *Service
	auth    Authenticator
	flows   AuthFlow
	logger  *log.Logger
}

func NewHandler(service *Service, auth Authenticator, logger *log.Logger) *Handler {
	if logger == nil {
		logger = log.Default()
	}
	flows, _ := auth.(AuthFlow)
	return &Handler{service: service, auth: auth, flows: flows, logger: logger}
}

// Register wires all authentication and account administration endpoints onto mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/auth/login", h.login)
	mux.HandleFunc("POST /api/v1/auth/refresh", h.refresh)
	mux.HandleFunc("GET /api/v1/auth/me", h.withAuthenticated(h.me))
	mux.HandleFunc("POST /api/v1/auth/logout", h.withAuthenticated(h.logout))

	mux.HandleFunc("GET /api/v1/admin/accounts", h.withAdmin(h.list))
	mux.HandleFunc("POST /api/v1/admin/accounts", h.withAdmin(h.create))
	mux.HandleFunc("GET /api/v1/admin/accounts/{accountId}", h.withAdmin(h.get))
	mux.HandleFunc("PATCH /api/v1/admin/accounts/{accountId}", h.withAdmin(h.update))
	mux.HandleFunc("DELETE /api/v1/admin/accounts/{accountId}", h.withAdmin(h.deactivate))
	mux.HandleFunc("POST /api/v1/admin/accounts/{accountId}/activate", h.withAdmin(h.activate))
	mux.HandleFunc("POST /api/v1/admin/accounts/{accountId}/reactivate", h.withAdmin(h.reactivate))
}

type actorHandler func(w http.ResponseWriter, r *http.Request, actor Principal)

func (h *Handler) authenticateRequest(w http.ResponseWriter, r *http.Request) (Principal, bool) {
	token, ok := bearerToken(r)
	if !ok {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeServiceError(w, r, h.logger, unauthorized("Authentication required."))
		return Principal{}, false
	}
	actor, err := h.auth.Authenticate(r.Context(), token)
	if err != nil {
		if errors.Is(err, ErrUnauthenticated) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeServiceError(w, r, h.logger, unauthorized("Authentication required or account is inactive."))
			return Principal{}, false
		}
		writeServiceError(w, r, h.logger, unavailable("Authentication service is temporarily unavailable."))
		return Principal{}, false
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

func (h *Handler) withAdmin(next actorHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.authenticateRequest(w, r)
		if !ok {
			return
		}
		if actor.PlatformRole != RolePlatformAdmin && actor.PlatformRole != RoleSuperAdmin {
			writeServiceError(w, r, h.logger, forbidden("Platform administrator or super administrator access required."))
			return
		}
		next(w, r, actor)
	}
}

func (h *Handler) authAvailable(w http.ResponseWriter, r *http.Request) bool {
	if h.flows == nil {
		writeServiceError(w, r, h.logger, unavailable("Authentication service is temporarily unavailable."))
		return false
	}
	return true
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	if !h.authAvailable(w, r) {
		return
	}
	var req LoginRequest
	if err := httpx.DecodeJSONStrict(w, r, &req); err != nil {
		writeServiceError(w, r, h.logger, badRequest("invalid_request", "Request body must be a valid JSON object with no unknown fields."))
		return
	}
	resp, svcErr := h.flows.Login(r.Context(), req)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) refresh(w http.ResponseWriter, r *http.Request) {
	if !h.authAvailable(w, r) {
		return
	}
	var req RefreshRequest
	if err := httpx.DecodeJSONStrict(w, r, &req); err != nil {
		writeServiceError(w, r, h.logger, badRequest("invalid_request", "Request body must be a valid JSON object with no unknown fields."))
		return
	}
	resp, svcErr := h.flows.Refresh(r.Context(), req.RefreshToken)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request, actor Principal) {
	if !h.authAvailable(w, r) {
		return
	}
	account, svcErr := h.flows.CurrentAccount(r.Context(), actor)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, account)
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request, actor Principal) {
	if !h.authAvailable(w, r) {
		return
	}
	var req LogoutRequest
	if err := httpx.DecodeJSONStrict(w, r, &req); err != nil {
		writeServiceError(w, r, h.logger, badRequest("invalid_request", "Request body must be a valid JSON object with no unknown fields."))
		return
	}
	if svcErr := h.flows.Logout(r.Context(), actor, req.RefreshToken); svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	w.WriteHeader(http.StatusNoContent)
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

func (h *Handler) list(w http.ResponseWriter, r *http.Request, actor Principal) {
	values := r.URL.Query()
	req := ListRequest{
		Query:   values.Get("query"),
		Cursor:  values.Get("cursor"),
		WorldID: r.Header.Get("X-World-ID"),
	}
	if raw := values.Get("status"); raw != "" {
		status := AccountStatus(raw)
		req.Status = &status
	}
	if raw := values.Get("platformRole"); raw != "" {
		role := PlatformRole(raw)
		req.PlatformRole = &role
	}
	if values.Has("limit") && values.Get("limit") != "" {
		limit, err := strconv.Atoi(values.Get("limit"))
		if err != nil {
			writeServiceError(w, r, h.logger, validationError(http.StatusBadRequest, []FieldError{{
				Field:   "limit",
				Message: "Limit must be an integer between 1 and 100.",
			}}))
			return
		}
		req.Limit = limit
	}

	page, svcErr := h.service.List(r.Context(), actor, req)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request, actor Principal) {
	var req CreateRequest
	if err := httpx.DecodeJSONStrict(w, r, &req); err != nil {
		writeServiceError(w, r, h.logger, badRequest("invalid_request", "Request body must be a valid JSON object with no unknown fields."))
		return
	}
	req.WorldID = r.Header.Get("X-World-ID")

	account, svcErr := h.service.Create(r.Context(), actor, req)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	w.Header().Set("ETag", etag(account.Version))
	w.Header().Set("Location", "/api/v1/admin/accounts/"+account.ID)
	httpx.WriteJSON(w, http.StatusCreated, account)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request, actor Principal) {
	account, svcErr := h.service.Get(r.Context(), actor, r.PathValue("accountId"), r.Header.Get("X-World-ID"))
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	w.Header().Set("ETag", etag(account.Version))
	httpx.WriteJSON(w, http.StatusOK, account)
}

type patchBody struct {
	DisplayName  json.RawMessage `json:"displayName"`
	AvatarURL    json.RawMessage `json:"avatarUrl"`
	PlatformRole json.RawMessage `json:"platformRole"`
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request, actor Principal) {
	var body patchBody
	if err := httpx.DecodeJSONStrict(w, r, &body); err != nil {
		writeServiceError(w, r, h.logger, badRequest("invalid_request", "Request body must be a valid JSON merge patch with no unknown fields."))
		return
	}
	if len(body.DisplayName) == 0 && len(body.AvatarURL) == 0 && len(body.PlatformRole) == 0 {
		writeServiceError(w, r, h.logger, badRequest("validation_error", "At least one mutable field must be provided."))
		return
	}

	req := UpdateRequest{WorldID: r.Header.Get("X-World-ID")}
	fieldErrors := make([]FieldError, 0)
	if len(body.DisplayName) > 0 {
		if isJSONNull(body.DisplayName) {
			fieldErrors = append(fieldErrors, FieldError{Field: "displayName", Message: "Display name cannot be null."})
		} else {
			var value string
			if err := json.Unmarshal(body.DisplayName, &value); err != nil {
				fieldErrors = append(fieldErrors, FieldError{Field: "displayName", Message: "Display name must be a string."})
			} else {
				req.DisplayName = &value
			}
		}
	}
	if len(body.AvatarURL) > 0 {
		req.AvatarURLSet = true
		if !isJSONNull(body.AvatarURL) {
			var value string
			if err := json.Unmarshal(body.AvatarURL, &value); err != nil {
				fieldErrors = append(fieldErrors, FieldError{Field: "avatarUrl", Message: "Avatar URL must be a string or null."})
			} else {
				req.AvatarURL = &value
			}
		}
	}
	if len(body.PlatformRole) > 0 {
		if isJSONNull(body.PlatformRole) {
			fieldErrors = append(fieldErrors, FieldError{Field: "platformRole", Message: "Platform role cannot be null."})
		} else {
			var value PlatformRole
			if err := json.Unmarshal(body.PlatformRole, &value); err != nil {
				fieldErrors = append(fieldErrors, FieldError{Field: "platformRole", Message: "Platform role must be a string."})
			} else {
				req.PlatformRole = &value
			}
		}
	}
	if len(fieldErrors) > 0 {
		writeServiceError(w, r, h.logger, validationError(http.StatusUnprocessableEntity, fieldErrors))
		return
	}

	account, svcErr := h.service.Update(r.Context(), actor, r.PathValue("accountId"), req, r.Header.Get("If-Match"))
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	w.Header().Set("ETag", etag(account.Version))
	httpx.WriteJSON(w, http.StatusOK, account)
}

func (h *Handler) deactivate(w http.ResponseWriter, r *http.Request, actor Principal) {
	var req DeactivateRequest
	_, err := httpx.DecodeOptionalJSON(w, r, &req)
	if err != nil {
		writeServiceError(w, r, h.logger, badRequest("invalid_request", "Request body must be a valid JSON object with no unknown fields."))
		return
	}
	req.WorldID = r.Header.Get("X-World-ID")

	if svcErr := h.service.Deactivate(r.Context(), actor, r.PathValue("accountId"), req); svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) reactivate(w http.ResponseWriter, r *http.Request, actor Principal) {
	account, svcErr := h.service.Reactivate(r.Context(), actor, r.PathValue("accountId"), r.Header.Get("X-World-ID"))
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	w.Header().Set("ETag", etag(account.Version))
	httpx.WriteJSON(w, http.StatusOK, account)
}

func (h *Handler) activate(w http.ResponseWriter, r *http.Request, actor Principal) {
	account, svcErr := h.service.Activate(r.Context(), actor, r.PathValue("accountId"), r.Header.Get("X-World-ID"))
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	w.Header().Set("ETag", etag(account.Version))
	httpx.WriteJSON(w, http.StatusOK, account)
}

func etag(version int) string {
	return fmt.Sprintf("\"%d\"", version)
}

func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func writeServiceError(w http.ResponseWriter, r *http.Request, logger *log.Logger, svcErr *ServiceError) {
	if svcErr == nil {
		return
	}
	if svcErr.Status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	if svcErr.RetryAfterSeconds != nil {
		w.Header().Set("Retry-After", strconv.Itoa(*svcErr.RetryAfterSeconds))
	}
	if svcErr.Status >= 500 {
		if logger == nil {
			logger = log.Default()
		}
		logger.Printf("account request failed method=%s path=%s code=%s request_id=%s", r.Method, r.URL.Path, svcErr.Code, httpx.CorrelationID(r.Context()))
	}
	httpx.WriteJSON(w, svcErr.Status, ErrorResponse{
		Code:              svcErr.Code,
		Message:           svcErr.Message,
		FieldErrors:       svcErr.FieldErrors,
		RetryAfterSeconds: svcErr.RetryAfterSeconds,
	})
}
