package canvases

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"rossete/internal/features/accounts"
	"rossete/internal/platform/httpx"
)

type Authenticator interface {
	Authenticate(ctx context.Context, token string) (accounts.Principal, error)
}

type Handler struct {
	service *Service
	auth    Authenticator
}

func NewHandler(service *Service, auth Authenticator) *Handler {
	return &Handler{service: service, auth: auth}
}

func (h *Handler) Register(mux *http.ServeMux) {
	for _, pattern := range []string{
		"GET /api/v1/worlds/{worldId}/canvases",
		"POST /api/v1/worlds/{worldId}/canvases",
		"GET /api/v1/worlds/{worldId}/canvases/{canvasId}",
		"PATCH /api/v1/worlds/{worldId}/canvases/{canvasId}",
		"DELETE /api/v1/worlds/{worldId}/canvases/{canvasId}",
		"POST /api/v1/worlds/{worldId}/canvases/{canvasId}/restore",
		"GET /api/v1/worlds/{worldId}/canvases/{canvasId}/scene",
		"PUT /api/v1/worlds/{worldId}/canvases/{canvasId}/scene",
	} {
		mux.HandleFunc(pattern, h.serve)
	}
}

func (h *Handler) serve(w http.ResponseWriter, r *http.Request) {
	actor, api := h.authenticate(r)
	if api != nil {
		writeError(w, api)
		return
	}
	worldID := strings.ToLower(r.PathValue("worldId"))
	canvasID := strings.ToLower(r.PathValue("canvasId"))
	correlation := httpx.CorrelationID(r.Context())

	if canvasID == "" && r.Method == http.MethodGet {
		for key := range r.URL.Query() {
			if key != "cursor" && key != "limit" && key != "q" && key != "status" {
				writeError(w, problem(400, "invalid_query", "Only cursor, limit, q, and status query parameters are supported."))
				return
			}
		}
		status := "active"
		if values, exists := r.URL.Query()["status"]; exists {
			if len(values) != 1 {
				writeError(w, problem(400, "invalid_status", "Status must be active or archived."))
				return
			}
			status = values[0]
		}
		limit := 50
		if raw := r.URL.Query().Get("limit"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 1 || parsed > 100 {
				writeError(w, problem(400, "invalid_limit", "Limit must be between 1 and 100."))
				return
			}
			limit = parsed
		}
		page, api := h.service.List(r.Context(), actor, worldID, status, r.URL.Query().Get("cursor"), r.URL.Query().Get("q"), limit)
		if api != nil {
			writeError(w, api)
			return
		}
		httpx.WriteJSON(w, 200, page)
		return
	}

	if strings.HasSuffix(r.URL.Path, "/scene") {
		if r.Method == http.MethodGet {
			scene, api := h.service.GetScene(r.Context(), actor, worldID, canvasID)
			if api != nil {
				writeError(w, api)
				return
			}
			w.Header().Set("ETag", sceneETag(scene.SceneVersion))
			httpx.WriteJSON(w, 200, scene)
			return
		}
		if r.Method == http.MethodPut {
			var scene Scene
			if api := decodeBody(w, r, maxSceneBytes, &scene); api != nil {
				writeError(w, api)
				return
			}
			updated, api := h.service.ReplaceScene(r.Context(), actor, worldID, canvasID, r.Header.Get("If-Match"), scene, correlation)
			if api != nil {
				writeError(w, api)
				return
			}
			w.Header().Set("ETag", sceneETag(updated.SceneVersion))
			httpx.WriteJSON(w, 200, updated)
			return
		}
	}

	if strings.HasSuffix(r.URL.Path, "/restore") && r.Method == http.MethodPost {
		updated, api := h.service.Restore(r.Context(), actor, worldID, canvasID, r.Header.Get("If-Match"), correlation)
		if api != nil {
			writeError(w, api)
			return
		}
		w.Header().Set("ETag", metadataETag(updated.MetadataVersion))
		httpx.WriteJSON(w, 200, updated)
		return
	}

	if canvasID == "" && r.Method == http.MethodPost {
		var object map[string]json.RawMessage
		if api := decodeBody(w, r, 1<<20, &object); api != nil {
			writeError(w, api)
			return
		}
		if object == nil {
			writeError(w, problem(400, "invalid_json", "Provide one JSON object."))
			return
		}
		for key := range object {
			if key != "name" && key != "description" {
				writeError(w, problem(400, "unknown_field", "Unknown field: "+key))
				return
			}
		}
		nameRaw, hasName := object["name"]
		var request CreateRequest
		rawObject, _ := json.Marshal(object)
		if !hasName || isNull(nameRaw) || json.Unmarshal(rawObject, &request) != nil {
			writeError(w, problem(400, "invalid_json", "Provide a Canvas name."))
			return
		}
		if raw, exists := object["description"]; exists && !isNull(raw) {
			var description string
			if json.Unmarshal(raw, &description) != nil {
				writeError(w, problem(400, "invalid_json", "Description must be a string or null."))
				return
			}
		}
		canvas, api := h.service.Create(r.Context(), actor, worldID, request, r.Header.Get("Idempotency-Key"), correlation)
		if api != nil {
			writeError(w, api)
			return
		}
		w.Header().Set("Location", "/api/v1/worlds/"+worldID+"/canvases/"+canvas.ID)
		w.Header().Set("ETag", metadataETag(canvas.MetadataVersion))
		httpx.WriteJSON(w, http.StatusCreated, canvas)
		return
	}

	switch r.Method {
	case http.MethodGet:
		canvas, api := h.service.Get(r.Context(), actor, worldID, canvasID)
		if api != nil {
			writeError(w, api)
			return
		}
		w.Header().Set("ETag", metadataETag(canvas.MetadataVersion))
		httpx.WriteJSON(w, 200, canvas)
	case http.MethodPatch:
		var object map[string]json.RawMessage
		if api := decodeBody(w, r, 1<<20, &object); api != nil {
			writeError(w, api)
			return
		}
		request, api := validatePatch(object)
		if api != nil {
			writeError(w, api)
			return
		}
		canvas, api := h.service.Update(r.Context(), actor, worldID, canvasID, r.Header.Get("If-Match"), request, correlation)
		if api != nil {
			writeError(w, api)
			return
		}
		w.Header().Set("ETag", metadataETag(canvas.MetadataVersion))
		httpx.WriteJSON(w, 200, canvas)
	case http.MethodDelete:
		if api := h.service.Archive(r.Context(), actor, worldID, canvasID, r.Header.Get("If-Match"), correlation); api != nil {
			writeError(w, api)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		writeError(w, problem(404, "not_found", "The requested resource is unavailable."))
	}
}

func (h *Handler) authenticate(r *http.Request) (accounts.Principal, *APIError) {
	fields := strings.Fields(r.Header.Get("Authorization"))
	if len(fields) != 2 || !strings.EqualFold(fields[0], "Bearer") {
		return accounts.Principal{}, problem(401, "unauthorized", "Authentication required.")
	}
	actor, err := h.auth.Authenticate(r.Context(), fields[1])
	if err != nil {
		if errors.Is(err, accounts.ErrUnauthenticated) {
			return accounts.Principal{}, problem(401, "unauthorized", "Authentication required.")
		}
		return accounts.Principal{}, unavailable()
	}
	return actor, nil
}

func decodeBody(w http.ResponseWriter, r *http.Request, limit int64, dst any) *APIError {
	reader := http.MaxBytesReader(w, r.Body, limit)
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) && limit == maxSceneBytes {
			return invalid("scene", "The serialized scene must not exceed 10 MiB.")
		}
		return problem(400, "invalid_json", "Provide one valid JSON object.")
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return problem(400, "invalid_json", "Provide exactly one valid JSON value.")
	}
	return nil
}

func writeError(w http.ResponseWriter, api *APIError) {
	if api.Status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	if api.Status == http.StatusServiceUnavailable {
		w.Header().Set("Retry-After", "5")
	}
	httpx.WriteJSON(w, api.Status, api)
}
