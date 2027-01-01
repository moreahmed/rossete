package contentblocks

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"rossete/internal/features/accounts"
	"rossete/internal/platform/httpx"
)

// Handler exposes the ROS-010 content-block HTTP routes.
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

func (h *Handler) Register(mux *http.ServeMux) {
	const base = "/api/v1/worlds/{worldId}/documents/{documentId}/content-blocks"
	const item = base + "/{blockId}"
	mux.HandleFunc("GET "+base, h.authenticated(h.list))
	mux.HandleFunc("POST "+base, h.authenticated(h.create))
	mux.HandleFunc("GET "+item, h.authenticated(h.get))
	mux.HandleFunc("PATCH "+item, h.authenticated(h.update))
	mux.HandleFunc("DELETE "+item, h.authenticated(h.delete))
	mux.HandleFunc("POST "+item+"/move", h.authenticated(h.move))
	mux.HandleFunc("POST /api/v1/worlds/{worldId}/documents/{documentId}/card-mention-detections", h.authenticated(h.detectMentions))
	mux.HandleFunc("POST /api/v1/worlds/{worldId}/documents/{documentId}/entity-detections", h.authenticated(h.detectEntities))
}

type actorHandler func(http.ResponseWriter, *http.Request, accounts.Principal)

func (h *Handler) authenticated(next actorHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Fields(r.Header.Get("Authorization"))
		unauthenticated := problem(http.StatusUnauthorized, "unauthorized", "Authentication required or account is inactive.")
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			h.writeError(w, r, unauthenticated)
			return
		}
		actor, err := h.auth.Authenticate(r.Context(), parts[1])
		if errors.Is(err, accounts.ErrUnauthenticated) {
			h.writeError(w, r, unauthenticated)
			return
		}
		if err != nil {
			h.writeError(w, r, unavailable(err))
			return
		}
		if actor.AccountID == "" || actor.Status != accounts.StatusActive {
			h.writeError(w, r, unauthenticated)
			return
		}
		next(w, r, actor)
	}
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	collection, svcErr := h.service.List(r.Context(), actor, r.PathValue("worldId"), r.PathValue("documentId"))
	if svcErr != nil {
		h.writeError(w, r, svcErr)
		return
	}
	w.Header().Set("ETag", versionTag(collection.Version))
	httpx.WriteJSON(w, http.StatusOK, collection)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	fields, svcErr := readObject(w, r)
	if svcErr != nil {
		h.writeError(w, r, svcErr)
		return
	}
	if svcErr := rejectUnknown(fields, "type", "schemaVersion", "data", "position"); svcErr != nil {
		h.writeError(w, r, svcErr)
		return
	}
	req, svcErr := decodeCreate(fields)
	if svcErr != nil {
		h.writeError(w, r, svcErr)
		return
	}
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) > 1 {
		h.writeError(w, r, badRequest("invalid_idempotency_key", "Idempotency-Key must be a valid UUID."))
		return
	}
	idempotencyKey := ""
	if len(keys) == 1 {
		idempotencyKey = strings.TrimSpace(keys[0])
		if idempotencyKey == "" {
			h.writeError(w, r, badRequest("invalid_idempotency_key", "Idempotency-Key must be a valid UUID."))
			return
		}
	}
	if svcErr := rejectMultipleHeader(r, "If-Match"); svcErr != nil {
		h.writeError(w, r, svcErr)
		return
	}
	result, svcErr := h.service.Create(
		r.Context(), actor, r.PathValue("worldId"), r.PathValue("documentId"),
		r.Header.Get("If-Match"), idempotencyKey, req,
	)
	if svcErr != nil {
		h.writeError(w, r, svcErr)
		return
	}
	w.Header().Set("ETag", versionTag(result.Version))
	w.Header().Set("Location", "/api/v1/worlds/"+result.Block.WorldID+"/documents/"+result.Block.DocumentID+"/content-blocks/"+result.Block.ID)
	httpx.WriteJSON(w, http.StatusCreated, result.Block)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	result, svcErr := h.service.Get(
		r.Context(), actor, r.PathValue("worldId"), r.PathValue("documentId"), r.PathValue("blockId"),
	)
	if svcErr != nil {
		h.writeError(w, r, svcErr)
		return
	}
	w.Header().Set("ETag", versionTag(result.Version))
	httpx.WriteJSON(w, http.StatusOK, result.Block)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	fields, svcErr := readObject(w, r)
	if svcErr != nil {
		h.writeError(w, r, svcErr)
		return
	}
	if len(fields) == 0 {
		h.writeError(w, r, validationErrors(map[string][]string{
			"data": {"At least one mutable field must be provided."},
		}))
		return
	}
	if svcErr := rejectUnknown(fields, "data"); svcErr != nil {
		h.writeError(w, r, svcErr)
		return
	}
	raw, exists := fields["data"]
	if !exists || !isJSONObject(raw) {
		h.writeError(w, r, validationError("data", "Block data must be a JSON object."))
		return
	}
	if svcErr := rejectMultipleHeader(r, "If-Match"); svcErr != nil {
		h.writeError(w, r, svcErr)
		return
	}
	result, svcErr := h.service.Update(
		r.Context(), actor, r.PathValue("worldId"), r.PathValue("documentId"),
		r.PathValue("blockId"), r.Header.Get("If-Match"), UpdateRequest{Data: append(json.RawMessage(nil), raw...)},
	)
	if svcErr != nil {
		h.writeError(w, r, svcErr)
		return
	}
	w.Header().Set("ETag", versionTag(result.Version))
	httpx.WriteJSON(w, http.StatusOK, result.Block)
}

func (h *Handler) move(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	fields, svcErr := readObject(w, r)
	if svcErr != nil {
		h.writeError(w, r, svcErr)
		return
	}
	if svcErr := rejectUnknown(fields, "position"); svcErr != nil {
		h.writeError(w, r, svcErr)
		return
	}
	raw, exists := fields["position"]
	var position int
	if !exists || isJSONNull(raw) || json.Unmarshal(raw, &position) != nil {
		h.writeError(w, r, validationError("position", "Position must be a non-negative integer."))
		return
	}
	if svcErr := rejectMultipleHeader(r, "If-Match"); svcErr != nil {
		h.writeError(w, r, svcErr)
		return
	}
	collection, svcErr := h.service.Move(
		r.Context(), actor, r.PathValue("worldId"), r.PathValue("documentId"),
		r.PathValue("blockId"), r.Header.Get("If-Match"), MoveRequest{Position: position},
	)
	if svcErr != nil {
		h.writeError(w, r, svcErr)
		return
	}
	w.Header().Set("ETag", versionTag(collection.Version))
	httpx.WriteJSON(w, http.StatusOK, collection)
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	if svcErr := rejectMultipleHeader(r, "If-Match"); svcErr != nil {
		h.writeError(w, r, svcErr)
		return
	}
	version, svcErr := h.service.Delete(
		r.Context(), actor, r.PathValue("worldId"), r.PathValue("documentId"),
		r.PathValue("blockId"), r.Header.Get("If-Match"),
	)
	if svcErr != nil {
		h.writeError(w, r, svcErr)
		return
	}
	w.Header().Set("ETag", versionTag(version))
	w.WriteHeader(http.StatusNoContent)
}

func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func readObject(w http.ResponseWriter, r *http.Request) (map[string]json.RawMessage, *ServiceError) {
	var fields map[string]json.RawMessage
	if err := httpx.DecodeJSONStrict(w, r, &fields); err != nil || fields == nil {
		return nil, badRequest("invalid_request", "Request body must be a valid JSON object.")
	}
	return fields, nil
}

func rejectUnknown(fields map[string]json.RawMessage, allowed ...string) *ServiceError {
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, field := range allowed {
		allowedSet[field] = struct{}{}
	}
	for name := range fields {
		if _, ok := allowedSet[name]; !ok {
			return invalidField(http.StatusBadRequest, "invalid_request", name, "This field cannot be supplied.")
		}
	}
	return nil
}

func rejectMultipleHeader(r *http.Request, name string) *ServiceError {
	if len(r.Header.Values(name)) > 1 {
		if strings.EqualFold(name, "If-Match") {
			return badRequest("invalid_if_match", "If-Match must contain a single strong ETag.")
		}
		return badRequest("invalid_request", name+" must not be supplied more than once.")
	}
	return nil
}

func decodeCreate(fields map[string]json.RawMessage) (CreateRequest, *ServiceError) {
	var req CreateRequest
	errs := make(map[string][]string)
	rawType, hasType := fields["type"]
	if !hasType || isJSONNull(rawType) || json.Unmarshal(rawType, &req.Type) != nil {
		errs["type"] = []string{"Block type must be a string."}
	}
	rawVersion, hasVersion := fields["schemaVersion"]
	if !hasVersion || isJSONNull(rawVersion) || json.Unmarshal(rawVersion, &req.SchemaVersion) != nil {
		errs["schemaVersion"] = []string{"Schema version must be a positive integer."}
	}
	rawData, hasData := fields["data"]
	if !hasData || !isJSONObject(rawData) {
		errs["data"] = []string{"Block data must be a JSON object."}
	} else {
		req.Data = append(json.RawMessage(nil), rawData...)
	}
	if rawPosition, hasPosition := fields["position"]; hasPosition {
		var position int
		if isJSONNull(rawPosition) || json.Unmarshal(rawPosition, &position) != nil {
			errs["position"] = []string{"Position must be a non-negative integer."}
		} else {
			req.Position = &position
		}
	}
	if len(errs) > 0 {
		return CreateRequest{}, validationErrors(errs)
	}
	return req, nil
}

func (h *Handler) writeError(w http.ResponseWriter, r *http.Request, err *ServiceError) {
	if err == nil {
		return
	}
	if err.Status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	if err.RetryAfterSeconds != nil {
		w.Header().Set("Retry-After", strconv.Itoa(*err.RetryAfterSeconds))
	}
	if err.CurrentVersion != 0 {
		w.Header().Set("ETag", versionTag(err.CurrentVersion))
	}
	if err.Status >= 500 && h.logger != nil {
		h.logger.Printf("content-block request failed method=%s path=%s request_id=%s error=%v",
			r.Method, r.URL.Path, httpx.CorrelationID(r.Context()), err.cause)
	}
	httpx.WriteJSON(w, err.Status, err)
}
