package timelines

import (
	"encoding/json"
	"errors"
	"net/http"
	"rossete/internal/features/accounts"
	"rossete/internal/platform/httpx"
	"strings"
	"unicode/utf8"
)

type Handler struct {
	service *Service
	auth    accounts.Authenticator
}

func NewHandler(s *Service, a accounts.Authenticator) *Handler { return &Handler{s, a} }
func (h *Handler) Register(mux *http.ServeMux) {
	for _, pattern := range []string{
		"GET /api/v1/worlds/{worldId}/timelines", "POST /api/v1/worlds/{worldId}/timelines",
		"GET /api/v1/worlds/{worldId}/timelines/{timelineId}", "PATCH /api/v1/worlds/{worldId}/timelines/{timelineId}", "DELETE /api/v1/worlds/{worldId}/timelines/{timelineId}",
		"GET /api/v1/worlds/{worldId}/timelines/{timelineId}/entries", "POST /api/v1/worlds/{worldId}/timelines/{timelineId}/entries",
		"GET /api/v1/worlds/{worldId}/timelines/{timelineId}/entries/{entryId}", "PATCH /api/v1/worlds/{worldId}/timelines/{timelineId}/entries/{entryId}", "DELETE /api/v1/worlds/{worldId}/timelines/{timelineId}/entries/{entryId}",
		"PUT /api/v1/worlds/{worldId}/timelines/{timelineId}/eras",
		"GET /api/v1/worlds/{worldId}/calendar-presets", "POST /api/v1/worlds/{worldId}/calendar-presets", "PATCH /api/v1/worlds/{worldId}/calendar-presets/{presetId}", "DELETE /api/v1/worlds/{worldId}/calendar-presets/{presetId}"} {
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
	auth := strings.Fields(r.Header.Get("Authorization"))
	if len(auth) != 2 || !strings.EqualFold(auth[0], "Bearer") {
		writeError(w, problem(401, "unauthorized", "Authentication required."))
		return
	}
	a, err := h.auth.Authenticate(r.Context(), auth[1])
	if err != nil {
		if errors.Is(err, accounts.ErrUnauthenticated) {
			writeError(w, problem(401, "unauthorized", "Authentication required."))
		} else {
			writeError(w, unavailable())
		}
		return
	}
	world := strings.ToLower(r.PathValue("worldId"))
	timeline := strings.ToLower(r.PathValue("timelineId"))
	entry := strings.ToLower(r.PathValue("entryId"))
	preset := strings.ToLower(r.PathValue("presetId"))
	doc := strings.ToLower(r.URL.Query().Get("documentId"))
	resource := "timeline"
	if strings.Contains(r.Pattern, "/entries") {
		resource = "entry"
	}
	if strings.HasSuffix(r.Pattern, "/eras") {
		resource = "eras"
	}
	if strings.Contains(r.Pattern, "/calendar-presets") {
		resource = "preset"
	}
	var object map[string]json.RawMessage
	if r.Method == "POST" || r.Method == "PATCH" || r.Method == "PUT" {
		if err := httpx.DecodeJSONStrict(w, r, &object); err != nil || object == nil {
			var large *http.MaxBytesError
			if errors.As(err, &large) {
				writeError(w, problem(413, "payload_too_large", "The request exceeds the size limit."))
			} else {
				writeError(w, problem(400, "invalid_json", "Provide one valid JSON object."))
			}
			return
		}
		if e := validateInput(object, resource, r.Method); e != nil {
			writeError(w, e)
			return
		}
	}
	var out result
	var api *APIError
	if r.Method == "GET" {
		limit, e := parseLimit(r.URL.Query().Get("limit"))
		if e != nil {
			writeError(w, e)
			return
		}
		q := r.URL.Query()
		in := listOptions{limit, q.Get("cursor"), q.Get("q"), q.Get("kind"), q.Get("eraId"), q.Get("from"), q.Get("to")}
		if utf8.RuneCountInString(in.Query) > 200 {
			writeError(w, problem(400, "invalid_query", "Search must be at most 200 characters."))
			return
		}
		out.Status = 200
		switch {
		case resource == "preset":
			out.Value, api = h.service.listPresets(r.Context(), a, world)
		case timeline == "":
			out.Value, api = h.service.listTimelines(r.Context(), a, world, in)
		case resource == "entry" && entry == "":
			out.Value, api = h.service.listEntries(r.Context(), a, world, timeline, doc, in)
		default:
			out, api = h.service.get(r.Context(), a, world, timeline, entry, doc)
		}
	} else if resource == "preset" {
		out, api = h.service.preset(r.Context(), a, world, preset, r.Method, r.Header.Get("If-Match"), httpx.CorrelationID(r.Context()), object)
	} else {
		out, api = h.service.mutate(r.Context(), a, mutation{World: world, Timeline: timeline, Entry: entry, Document: doc, Match: r.Header.Get("If-Match"), Key: strings.ToLower(r.Header.Get("Idempotency-Key")), Correlation: httpx.CorrelationID(r.Context()), Method: r.Method, Resource: resource, Object: object})
	}
	if api != nil {
		writeError(w, api)
		return
	}
	if r.Method == "GET" && resource == "timeline" {
		canWrite := h.service.authorize(r.Context(), a, world, true) == nil
		if canWrite && doc != "" {
			canWrite = h.service.embedded(r.Context(), h.service.repo.db, a, world, timeline, doc, true) == nil
		}
		if canWrite {
			w.Header().Set("X-Rossete-Can-Write-Timelines", "true")
		} else {
			w.Header().Set("X-Rossete-Can-Write-Timelines", "false")
		}
	}
	if out.Version > 0 {
		w.Header().Set("ETag", etag(out.Version))
	}
	if out.Status == 204 {
		w.WriteHeader(204)
		return
	}
	httpx.WriteJSON(w, out.Status, out.Value)
}
