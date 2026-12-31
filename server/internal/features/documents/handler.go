package documents

import (
	"encoding/json"
	"errors"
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
	return &Handler{service: service, auth: auth, logger: logger}
}

func (h *Handler) Register(mux *http.ServeMux) {
	const base = "/api/v1/worlds/{worldId}/documents"
	const item = base + "/{documentId}"
	mux.HandleFunc("GET "+base+"/tree", h.authenticated(h.tree))
	mux.HandleFunc("GET "+base, h.authenticated(h.list))
	mux.HandleFunc("POST "+base, h.authenticated(h.create))
	mux.HandleFunc("GET "+item, h.authenticated(h.get))
	mux.HandleFunc("PATCH "+item, h.authenticated(h.update))
	mux.HandleFunc("POST "+item+"/move", h.authenticated(h.move))
	mux.HandleFunc("DELETE "+item, h.authenticated(h.archive))
	mux.HandleFunc("POST "+item+"/restore", h.authenticated(h.restore))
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

func (h *Handler) tree(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	depth, err := queryInt(r, "maxDepth", MaxDepth)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	tree, caps, err := h.service.Tree(r.Context(), actor, r.PathValue("worldId"), depth)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	setWorldHeaders(w, caps)
	httpx.WriteJSON(w, http.StatusOK, tree)
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	query := r.URL.Query()
	limit, err := queryInt(r, "limit", DefaultLimit)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	filter := ListFilter{
		Query: query.Get("query"), Kind: query.Get("kind"), Cursor: query.Get("cursor"), Limit: limit,
	}
	if values, exists := query["includeArchived"]; exists {
		if len(values) != 1 || (values[0] != "true" && values[0] != "false") {
			h.writeError(w, r, badQuery("includeArchived", "Include archived must be true or false."))
			return
		}
		filter.IncludeArchived = values[0] == "true"
	}
	if values, exists := query["parentId"]; exists {
		if len(values) != 1 || values[0] == "" {
			h.writeError(w, r, badQuery("parentId", "Parent ID must be a valid UUID or null."))
			return
		}
		filter.FilterParent = true
		if values[0] != "null" {
			filter.ParentID = &values[0]
		}
	}
	page, caps, err := h.service.List(r.Context(), actor, r.PathValue("worldId"), filter)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	setWorldHeaders(w, caps)
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	result, err := h.service.Get(r.Context(), actor, r.PathValue("worldId"), r.PathValue("documentId"))
	h.writeNodeResult(w, r, http.StatusOK, result, err)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	fields, err := requestFields(w, r, false, "kind", "name", "parentId", "position")
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	var req CreateRequest
	if err := fields.decode("kind", &req.Kind, false); err != nil {
		h.writeError(w, r, err)
		return
	}
	if err := fields.decode("name", &req.Name, false); err != nil {
		h.writeError(w, r, err)
		return
	}
	if err := fields.decode("parentId", &req.ParentID, true); err != nil {
		h.writeError(w, r, err)
		return
	}
	if err := fields.decode("position", &req.Position, false); err != nil {
		h.writeError(w, r, err)
		return
	}
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) > 1 || (len(keys) == 1 && strings.TrimSpace(keys[0]) == "") {
		h.writeError(w, r, problem(http.StatusBadRequest, "invalid_idempotency_key", "Idempotency-Key must be a valid UUID."))
		return
	}
	result, err := h.service.Create(r.Context(), actor, r.PathValue("worldId"), r.Header.Get("Idempotency-Key"), req)
	h.writeNodeResult(w, r, http.StatusCreated, result, err)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	fields, err := requestFields(w, r, false, "name", "position")
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	var req UpdateRequest
	if err := fields.decode("name", &req.Name, false); err != nil {
		h.writeError(w, r, err)
		return
	}
	if err := fields.decode("position", &req.Position, false); err != nil {
		h.writeError(w, r, err)
		return
	}
	result, err := h.service.Update(r.Context(), actor, r.PathValue("worldId"), r.PathValue("documentId"), r.Header.Get("If-Match"), req)
	h.writeNodeResult(w, r, http.StatusOK, result, err)
}

func (h *Handler) move(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	fields, err := requestFields(w, r, false, "parentId", "position")
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	if _, exists := fields["parentId"]; !exists {
		h.writeError(w, r, invalid("parentId", "Choose a destination parent or explicitly move to the World root."))
		return
	}
	var req MoveRequest
	if err := fields.decode("parentId", &req.ParentID, true); err != nil {
		h.writeError(w, r, err)
		return
	}
	if err := fields.decode("position", &req.Position, false); err != nil {
		h.writeError(w, r, err)
		return
	}
	result, err := h.service.Move(r.Context(), actor, r.PathValue("worldId"), r.PathValue("documentId"), r.Header.Get("If-Match"), req)
	h.writeNodeResult(w, r, http.StatusOK, result, err)
}

func (h *Handler) archive(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	result, err := h.service.Archive(r.Context(), actor, r.PathValue("worldId"), r.PathValue("documentId"), r.Header.Get("If-Match"))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	setWorldHeaders(w, result.Capabilities)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) restore(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	fields, err := requestFields(w, r, true, "restoreAsRoot")
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	var asRoot bool
	if err := fields.decode("restoreAsRoot", &asRoot, false); err != nil {
		h.writeError(w, r, err)
		return
	}
	result, err := h.service.Restore(r.Context(), actor, r.PathValue("worldId"), r.PathValue("documentId"), r.Header.Get("If-Match"), asRoot)
	h.writeNodeResult(w, r, http.StatusOK, result, err)
}

type objectFields map[string]json.RawMessage

func requestFields(w http.ResponseWriter, r *http.Request, optional bool, allowed ...string) (objectFields, *ServiceError) {
	var fields objectFields
	var err error
	present := true
	if optional {
		present, err = httpx.DecodeOptionalJSON(w, r, &fields)
	} else {
		err = httpx.DecodeJSONStrict(w, r, &fields)
	}
	if err != nil || (present && fields == nil) {
		return nil, problem(http.StatusBadRequest, "invalid_request", "Request body must be a valid JSON object.")
	}
	keys := make(map[string]bool, len(allowed))
	for _, field := range allowed {
		keys[field] = true
	}
	for name := range fields {
		if !keys[name] {
			return nil, fieldError(http.StatusBadRequest, "invalid_request", name, "This field cannot be supplied.")
		}
	}
	return fields, nil
}

func (fields objectFields) decode(name string, dst any, nullable bool) *ServiceError {
	raw, ok := fields[name]
	if !ok {
		return nil
	}
	if (!nullable && string(raw) == "null") || json.Unmarshal(raw, dst) != nil {
		return invalid(name, "This field has an invalid value.")
	}
	return nil
}

func queryInt(r *http.Request, field string, fallback int) (int, *ServiceError) {
	values, exists := r.URL.Query()[field]
	if !exists {
		return fallback, nil
	}
	if len(values) == 1 {
		if value, err := strconv.Atoi(values[0]); err == nil {
			return value, nil
		}
	}
	return 0, badQuery(field, "This query parameter must be an integer.")
}

func setWorldHeaders(w http.ResponseWriter, caps Capabilities) {
	w.Header().Set("X-Rossete-Can-Create-Documents", strconv.FormatBool(caps.CanCreate))
	w.Header().Set("X-Rossete-Can-View-Archived-Documents", strconv.FormatBool(caps.CanViewArchived))
}

func (h *Handler) writeNodeResult(w http.ResponseWriter, r *http.Request, status int, result NodeResult, err *ServiceError) {
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	node, caps := result.Node, result.Capabilities
	setWorldHeaders(w, caps)
	w.Header().Set("X-Rossete-Can-Create-Document-Children", strconv.FormatBool(caps.CanCreateChild))
	w.Header().Set("X-Rossete-Can-Update-Document", strconv.FormatBool(caps.CanUpdate))
	w.Header().Set("X-Rossete-Can-Archive-Document", strconv.FormatBool(caps.CanArchive))
	w.Header().Set("X-Rossete-Can-Restore-Document", strconv.FormatBool(caps.CanRestore))
	w.Header().Set("ETag", versionTag(node.Version))
	if status == http.StatusCreated {
		w.Header().Set("Location", "/api/v1/worlds/"+node.WorldID+"/documents/"+node.ID)
	}
	httpx.WriteJSON(w, status, node)
}

func (h *Handler) writeError(w http.ResponseWriter, r *http.Request, err *ServiceError) {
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
		h.logger.Printf("document request failed method=%s path=%s request_id=%s error=%v",
			r.Method, r.URL.Path, httpx.CorrelationID(r.Context()), err.cause)
	}
	httpx.WriteJSON(w, err.Status, err)
}
