package search

import (
	"errors"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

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
	mux.HandleFunc("GET /api/v1/worlds/{worldId}/search", h.search)
}
func (h *Handler) writeError(w http.ResponseWriter, r *http.Request, e *Error) {
	if e.Status >= 500 && h.logger != nil {
		h.logger.Printf("search request unavailable correlation_id=%s", httpx.CorrelationID(r.Context()))
	}
	httpx.WriteJSON(w, e.Status, e)
}
func (h *Handler) search(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	status, resultCount := 200, 0
	defer func() {
		if h.logger != nil {
			h.logger.Printf("search request status=%d duration_ms=%d result_count=%d zero_results=%t correlation_id=%s", status, time.Since(started).Milliseconds(), resultCount, status == 200 && resultCount == 0, httpx.CorrelationID(r.Context()))
		}
	}()
	// Record all error statuses without retaining the query or source content.
	w = &statusWriter{ResponseWriter: w, status: &status}
	w.Header().Set("Cache-Control", "private, no-store")
	parts := strings.Fields(r.Header.Get("Authorization"))
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		h.writeError(w, r, problem(401, "unauthorized", "Authentication required or account is inactive."))
		return
	}
	actor, err := h.auth.Authenticate(r.Context(), parts[1])
	if errors.Is(err, accounts.ErrUnauthenticated) {
		h.writeError(w, r, problem(401, "unauthorized", "Authentication required or account is inactive."))
		return
	}
	if err != nil {
		h.writeError(w, r, unavailable())
		return
	}
	if actor.AccountID == "" || actor.Status != accounts.StatusActive {
		h.writeError(w, r, problem(401, "unauthorized", "Authentication required or account is inactive."))
		return
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		h.writeError(w, r, problem(400, "invalid_query", "Query parameters are malformed."))
		return
	}
	f := Filter{Query: query.Get("q"), Kinds: query["kind"], CardTypeID: query.Get("cardTypeId"), Cursor: query.Get("cursor"), Limit: 20}
	for key, values := range query {
		if key != "kind" && (len(values) != 1 || (key != "q" && values[0] == "")) {
			h.writeError(w, r, problem(400, "invalid_query", "Query parameters are malformed."))
			return
		}
		if key != "q" && key != "kind" && key != "cardTypeId" && key != "cursor" && key != "limit" {
			h.writeError(w, r, problem(400, "invalid_query", "An unsupported query parameter was supplied."))
			return
		}
	}
	if query.Has("limit") {
		limit, e := strconv.Atoi(query.Get("limit"))
		if e != nil || limit < 1 || limit > 50 {
			h.writeError(w, r, problem(400, "invalid_query", "Page size must be an integer between 1 and 50."))
			return
		}
		f.Limit = limit
	}
	page, e := h.service.Search(r.Context(), actor, r.PathValue("worldId"), f)
	if e != nil {
		h.writeError(w, r, e)
		return
	}
	resultCount = len(page.Items)
	httpx.WriteJSON(w, 200, page)
}

type statusWriter struct {
	http.ResponseWriter
	status *int
}

func (w *statusWriter) WriteHeader(status int) {
	*w.status = status
	w.ResponseWriter.WriteHeader(status)
}
