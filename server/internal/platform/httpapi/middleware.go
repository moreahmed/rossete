package httpapi

import (
	"log"
	"net/http"
	"runtime/debug"
	"strings"

	"rossete/internal/platform/httpx"
)

// Correlation assigns or propagates X-Request-ID for every request.
func Correlation(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.Header.Get("X-Request-ID"))
		if id == "" || len(id) > 128 {
			id = httpx.NewCorrelationID()
		}
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r.WithContext(httpx.WithCorrelationID(r.Context(), id)))
	})
}

// CORS allows configured browser origins to call the API directly.
func CORS(allowedOrigins []string) func(http.Handler) http.Handler {
	allowAll := false
	allowed := make(map[string]struct{}, len(allowedOrigins))
	for _, origin := range allowedOrigins {
		origin = strings.TrimSpace(origin)
		if origin == "*" {
			allowAll = true
		} else if origin != "" {
			allowed[origin] = struct{}{}
		}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if origin != "" {
				_, exact := allowed[origin]
				if allowAll || exact {
					if allowAll {
						w.Header().Set("Access-Control-Allow-Origin", "*")
					} else {
						w.Header().Set("Access-Control-Allow-Origin", origin)
						w.Header().Set("Vary", "Origin")
					}
					w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
					w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key, If-Match, X-World-ID, X-Request-ID")
					w.Header().Set("Access-Control-Expose-Headers", "ETag, Location, Retry-After, X-Request-ID, X-Rossete-Can-Write-Timelines, "+
						"X-Rossete-Can-Create-Cards, X-Rossete-Can-Update-Cards, X-Rossete-Can-Delete-Cards, X-Rossete-Can-Manage-Card-Types, "+
						"X-Rossete-Can-Update-Preferences, X-Rossete-Can-Create-Documents, X-Rossete-Can-View-Archived-Documents, "+
						"X-Rossete-Can-Create-Document-Children, X-Rossete-Can-Update-Document, X-Rossete-Can-Archive-Document, X-Rossete-Can-Restore-Document, "+
						"X-Rossete-Can-Manage-Media")
					w.Header().Set("Access-Control-Max-Age", "600")
				}
			}
			if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Recover turns panics into a JSON error response instead of dropping the connection.
func Recover(logger *log.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if recovered := recover(); recovered != nil {
					if logger != nil {
						logger.Printf("panic serving %s %s: %v\n%s", r.Method, r.URL.Path, recovered, debug.Stack())
					}
					httpx.WriteSimpleError(w, http.StatusInternalServerError, "internal_error", "An unexpected error occurred.")
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}
