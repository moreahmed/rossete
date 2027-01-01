package relationships

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"rossete/internal/features/accounts"
	"rossete/internal/platform/httpx"
	"strconv"
	"strings"
)

type Handler struct {
	service *Service
	auth    accounts.Authenticator
}

func NewHandler(service *Service, auth accounts.Authenticator) *Handler {
	return &Handler{service, auth}
}
func (h *Handler) Register(mux *http.ServeMux) {
	for _, pattern := range []string{"GET /api/v1/worlds/{worldId}/cards/{cardId}/relationships", "POST /api/v1/worlds/{worldId}/cards/{cardId}/relationships", "GET /api/v1/worlds/{worldId}/relationships/{relationshipId}", "PATCH /api/v1/worlds/{worldId}/relationships/{relationshipId}", "DELETE /api/v1/worlds/{worldId}/relationships/{relationshipId}"} {
		mux.HandleFunc(pattern, h.serve)
	}
}
func writeError(w http.ResponseWriter, e *APIError) {
	if e.Status == 401 {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	if e.Status == 503 {
		w.Header().Set("Retry-After", "5")
	}
	httpx.WriteJSON(w, e.Status, e)
}
func (h *Handler) serve(w http.ResponseWriter, r *http.Request) {
	header := strings.Fields(r.Header.Get("Authorization"))
	if len(header) != 2 || !strings.EqualFold(header[0], "Bearer") {
		writeError(w, problem(401, "unauthorized", "Authentication required."))
		return
	}
	a, err := h.auth.Authenticate(r.Context(), header[1])
	if err != nil {
		if errors.Is(err, accounts.ErrUnauthenticated) {
			writeError(w, problem(401, "unauthorized", "Authentication required."))
		} else {
			writeError(w, unavailable())
		}
		return
	}
	if a.AccountID == "" || (a.Status != "" && a.Status != accounts.StatusActive) {
		writeError(w, problem(401, "unauthorized", "An active account is required."))
		return
	}
	world := strings.ToLower(r.PathValue("worldId"))
	card := strings.ToLower(r.PathValue("cardId"))
	id := strings.ToLower(r.PathValue("relationshipId"))
	var result Relationship
	var api *APIError
	status := 200
	switch r.Method {
	case http.MethodGet:
		if card != "" {
			q := r.URL.Query()
			in := ListRequest{Cursor: q.Get("cursor"), Direction: q.Get("direction"), Type: q.Get("type")}
			if q.Has("limit") {
				n, e := strconv.Atoi(q.Get("limit"))
				if e != nil || n < 1 || n > 100 {
					writeError(w, problem(400, "invalid_limit", "Limit must be between 1 and 100."))
					return
				}
				in.Limit = n
			}
			page, e := h.service.List(r.Context(), a, world, card, in)
			if e != nil {
				writeError(w, e)
				return
			}
			httpx.WriteJSON(w, 200, page)
			return
		}
		result, api = h.service.Get(r.Context(), a, world, id)
	case http.MethodPost, http.MethodPatch:
		var object map[string]json.RawMessage
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024))
		if dec.Decode(&object) != nil || object == nil {
			writeError(w, problem(400, "invalid_json", "Expected a JSON object."))
			return
		}
		var trailing any
		if dec.Decode(&trailing) != io.EOF {
			writeError(w, problem(400, "invalid_json", "Expected one JSON object."))
			return
		}
		if r.Method == http.MethodPost {
			in := Input{Direction: "directed"}
			if api = applyPatch(&in, object); api == nil {
				if api = validate(&in, card); api == nil {
					result, api = h.service.Create(r.Context(), a, world, card, strings.ToLower(r.Header.Get("Idempotency-Key")), in)
				}
			}
			status = 201
		} else {
			result, api = h.service.Mutate(r.Context(), a, world, id, r.Header.Get("If-Match"), object, false)
		}
	case http.MethodDelete:
		result, api = h.service.Mutate(r.Context(), a, world, id, r.Header.Get("If-Match"), nil, true)
		status = 204
	}
	if api != nil {
		writeError(w, api)
		return
	}
	w.Header().Set("ETag", etag(result.Version))
	if status == 201 {
		w.Header().Set("Location", "/api/v1/worlds/"+world+"/relationships/"+result.ID)
	}
	if status == 204 {
		w.WriteHeader(status)
		return
	}
	httpx.WriteJSON(w, status, result)
}
