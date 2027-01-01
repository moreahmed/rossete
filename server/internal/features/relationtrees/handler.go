package relationtrees

import (
	"bytes"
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
type graphRequest struct {
	Nodes       []Node          `json:"nodes"`
	Edges       []Edge          `json:"edges"`
	Annotations []Annotation    `json:"annotations"`
	Viewport    json.RawMessage `json:"viewport"`
}

func decodeGraphRequest(w http.ResponseWriter, r *http.Request) (Graph, *APIError) {
	var input graphRequest
	if api := body(w, r, &input, (5<<20)+1024); api != nil {
		return Graph{}, api
	}
	if input.Nodes == nil || input.Edges == nil || input.Annotations == nil || input.Viewport == nil {
		return Graph{}, problem(400, "invalid_json", "Nodes, edges, annotations, and viewport are required.")
	}
	var viewport *Viewport
	decoder := json.NewDecoder(bytes.NewReader(input.Viewport))
	decoder.DisallowUnknownFields()
	if e := decoder.Decode(&viewport); e != nil {
		return Graph{}, problem(400, "invalid_json", "Viewport must be an object or null.")
	}
	return Graph{Nodes: input.Nodes, Edges: input.Edges, Annotations: input.Annotations, Viewport: viewport}, nil
}

func NewHandler(s *Service, a accounts.Authenticator) *Handler { return &Handler{s, a} }
func (h *Handler) Register(m *http.ServeMux) {
	for _, pattern := range []string{
		"GET /api/v1/worlds/{worldId}/relation-trees", "POST /api/v1/worlds/{worldId}/relation-trees",
		"GET /api/v1/worlds/{worldId}/relation-trees/{treeId}", "PATCH /api/v1/worlds/{worldId}/relation-trees/{treeId}", "DELETE /api/v1/worlds/{worldId}/relation-trees/{treeId}",
		"GET /api/v1/worlds/{worldId}/relation-trees/{treeId}/variants", "POST /api/v1/worlds/{worldId}/relation-trees/{treeId}/variants",
		"GET /api/v1/worlds/{worldId}/relation-trees/{treeId}/variants/{variantId}", "PATCH /api/v1/worlds/{worldId}/relation-trees/{treeId}/variants/{variantId}", "DELETE /api/v1/worlds/{worldId}/relation-trees/{treeId}/variants/{variantId}",
		"GET /api/v1/worlds/{worldId}/relation-trees/{treeId}/variants/{variantId}/graph", "PUT /api/v1/worlds/{worldId}/relation-trees/{treeId}/variants/{variantId}/graph"} {
		m.HandleFunc(pattern, h.serve)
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
func body(w http.ResponseWriter, r *http.Request, dst any, max int64) *APIError {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, max))
	d.DisallowUnknownFields()
	if e := d.Decode(dst); e != nil {
		var limit *http.MaxBytesError
		if errors.As(e, &limit) {
			return problem(413, "payload_too_large", "Request exceeds the size limit.")
		}
		return problem(400, "invalid_json", "Provide one valid JSON object.")
	}
	var extra any
	if e := d.Decode(&extra); !errors.Is(e, io.EOF) {
		return problem(400, "invalid_json", "Only one JSON object is allowed.")
	}
	return nil
}
func stringField(m map[string]json.RawMessage, k string) (*string, *APIError) {
	b, ok := m[k]
	if !ok {
		return nil, nil
	}
	var s string
	if e := json.Unmarshal(b, &s); e != nil {
		return nil, problem(400, "invalid_json", k+" must be a string.")
	}
	return &s, nil
}
func nullableField(m map[string]json.RawMessage, k string) (**string, *APIError) {
	b, ok := m[k]
	if !ok {
		return nil, nil
	}
	var s *string
	if e := json.Unmarshal(b, &s); e != nil {
		return nil, problem(400, "invalid_json", k+" must be a string or null.")
	}
	return &s, nil
}
func intField(m map[string]json.RawMessage, k string) (*int, *APIError) {
	b, ok := m[k]
	if !ok {
		return nil, nil
	}
	var n int
	if e := json.Unmarshal(b, &n); e != nil {
		return nil, problem(400, "invalid_json", k+" must be an integer.")
	}
	return &n, nil
}
func fields(m map[string]json.RawMessage, allowed ...string) *APIError {
	if len(m) == 0 {
		return problem(400, "invalid_json", "Provide at least one field.")
	}
	for k := range m {
		ok := false
		for _, v := range allowed {
			if k == v {
				ok = true
				break
			}
		}
		if !ok {
			return problem(400, "invalid_json", "Unknown field: "+k)
		}
	}
	return nil
}
func (h *Handler) serve(w http.ResponseWriter, r *http.Request) {
	auth := strings.Fields(r.Header.Get("Authorization"))
	if len(auth) != 2 || !strings.EqualFold(auth[0], "Bearer") {
		writeError(w, problem(401, "unauthorized", "Authentication required."))
		return
	}
	a, e := h.auth.Authenticate(r.Context(), auth[1])
	if e != nil {
		if errors.Is(e, accounts.ErrUnauthenticated) {
			writeError(w, problem(401, "unauthorized", "Authentication required."))
		} else {
			writeError(w, unavailable())
		}
		return
	}
	world := strings.ToLower(r.PathValue("worldId"))
	tree := strings.ToLower(r.PathValue("treeId"))
	variant := strings.ToLower(r.PathValue("variantId"))
	if !validID(world) || (tree != "" && !validID(tree)) || (variant != "" && !validID(variant)) {
		writeError(w, problem(400, "invalid_id", "Resource ID must be a UUID."))
		return
	}
	isGraph := strings.HasSuffix(r.Pattern, "/graph")
	isVariants := strings.Contains(r.Pattern, "/variants")
	if r.Method == http.MethodGet {
		if isGraph {
			g, version, api := h.service.ReadGraph(r.Context(), a, world, tree, variant)
			if api != nil {
				writeError(w, api)
				return
			}
			w.Header().Set("ETag", etag(version))
			httpx.WriteJSON(w, 200, g)
			return
		}
		if variant != "" {
			v, api := h.service.ReadVariant(r.Context(), a, world, tree, variant)
			if api != nil {
				writeError(w, api)
				return
			}
			w.Header().Set("ETag", etag(v.MetadataVersion))
			httpx.WriteJSON(w, 200, v)
			return
		}
		if isVariants {
			detail, api := h.service.ReadTree(r.Context(), a, world, tree)
			if api != nil {
				writeError(w, api)
				return
			}
			httpx.WriteJSON(w, 200, struct {
				Items []Variant `json:"items"`
			}{detail.Variants})
			return
		}
		if tree != "" {
			t, api := h.service.ReadTree(r.Context(), a, world, tree)
			if api != nil {
				writeError(w, api)
				return
			}
			w.Header().Set("ETag", etag(t.Version))
			httpx.WriteJSON(w, 200, t)
			return
		}
		limit := 25
		if raw := r.URL.Query().Get("limit"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil {
				writeError(w, problem(400, "invalid_query", "Limit must be an integer."))
				return
			}
			limit = n
		}
		value, api := h.service.List(r.Context(), a, world, r.URL.Query().Get("cursor"), r.URL.Query().Get("q"), limit)
		if api != nil {
			writeError(w, api)
			return
		}
		httpx.WriteJSON(w, 200, value)
		return
	}
	match := r.Header.Get("If-Match")
	if r.Method == http.MethodPut {
		g, api := decodeGraphRequest(w, r)
		if api != nil {
			writeError(w, api)
			return
		}
		out, version, api := h.service.ReplaceGraph(r.Context(), a, world, tree, variant, match, g)
		if api != nil {
			writeError(w, api)
			return
		}
		w.Header().Set("ETag", etag(version))
		httpx.WriteJSON(w, 200, out)
		return
	}
	if r.Method == http.MethodDelete {
		if isVariants {
			_, api := h.service.UpdateVariant(r.Context(), a, world, tree, variant, match, nil, nil, nil, true)
			if api != nil {
				writeError(w, api)
				return
			}
		} else {
			_, api := h.service.UpdateTree(r.Context(), a, world, tree, match, nil, nil, true)
			if api != nil {
				writeError(w, api)
				return
			}
		}
		w.WriteHeader(204)
		return
	}
	var m map[string]json.RawMessage
	if api := body(w, r, &m, 1<<20); api != nil {
		writeError(w, api)
		return
	}
	if m == nil {
		writeError(w, problem(400, "invalid_json", "Provide one JSON object."))
		return
	}
	if r.Method == http.MethodPost && tree == "" {
		if api := fields(m, "name", "description", "initialVariantName"); api != nil {
			writeError(w, api)
			return
		}
		name, api := stringField(m, "name")
		if api != nil {
			writeError(w, api)
			return
		}
		initial, api := stringField(m, "initialVariantName")
		if api != nil {
			writeError(w, api)
			return
		}
		description, api := nullableField(m, "description")
		if api != nil {
			writeError(w, api)
			return
		}
		if name == nil || initial == nil {
			writeError(w, invalid("name", "Name and initialVariantName are required."))
			return
		}
		var d *string
		if description != nil {
			d = *description
		}
		out, api := h.service.CreateTree(r.Context(), a, world, *name, d, *initial, strings.ToLower(r.Header.Get("Idempotency-Key")))
		if api != nil {
			writeError(w, api)
			return
		}
		w.Header().Set("Location", "/api/v1/worlds/"+world+"/relation-trees/"+out.ID)
		w.Header().Set("ETag", etag(out.Version))
		httpx.WriteJSON(w, 201, out)
		return
	}
	if r.Method == http.MethodPost && isVariants {
		if api := fields(m, "name", "description", "position", "duplicateVariantId"); api != nil {
			writeError(w, api)
			return
		}
		name, api := stringField(m, "name")
		if api != nil {
			writeError(w, api)
			return
		}
		if name == nil {
			writeError(w, invalid("name", "Name is required."))
			return
		}
		description, api := nullableField(m, "description")
		if api != nil {
			writeError(w, api)
			return
		}
		position, api := intField(m, "position")
		if api != nil {
			writeError(w, api)
			return
		}
		duplicate, api := nullableField(m, "duplicateVariantId")
		if api != nil {
			writeError(w, api)
			return
		}
		var d, dup *string
		if description != nil {
			d = *description
		}
		if duplicate != nil {
			dup = *duplicate
		}
		out, api := h.service.CreateVariant(r.Context(), a, world, tree, *name, d, position, dup, strings.ToLower(r.Header.Get("Idempotency-Key")))
		if api != nil {
			writeError(w, api)
			return
		}
		w.Header().Set("Location", "/api/v1/worlds/"+world+"/relation-trees/"+tree+"/variants/"+out.ID)
		w.Header().Set("ETag", etag(out.MetadataVersion))
		httpx.WriteJSON(w, 201, out)
		return
	}
	if r.Method == http.MethodPatch {
		if isVariants {
			if api := fields(m, "name", "description", "position"); api != nil {
				writeError(w, api)
				return
			}
			name, api := stringField(m, "name")
			if api != nil {
				writeError(w, api)
				return
			}
			description, api := nullableField(m, "description")
			if api != nil {
				writeError(w, api)
				return
			}
			position, api := intField(m, "position")
			if api != nil {
				writeError(w, api)
				return
			}
			out, api := h.service.UpdateVariant(r.Context(), a, world, tree, variant, match, name, description, position, false)
			if api != nil {
				writeError(w, api)
				return
			}
			w.Header().Set("ETag", etag(out.MetadataVersion))
			httpx.WriteJSON(w, 200, out)
			return
		}
		if api := fields(m, "name", "description"); api != nil {
			writeError(w, api)
			return
		}
		name, api := stringField(m, "name")
		if api != nil {
			writeError(w, api)
			return
		}
		description, api := nullableField(m, "description")
		if api != nil {
			writeError(w, api)
			return
		}
		out, api := h.service.UpdateTree(r.Context(), a, world, tree, match, name, description, false)
		if api != nil {
			writeError(w, api)
			return
		}
		w.Header().Set("ETag", etag(out.Version))
		httpx.WriteJSON(w, 200, out)
		return
	}
	writeError(w, problem(405, "method_not_allowed", "Method is not supported."))
}
