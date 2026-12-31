package search

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"

	"rossete/internal/features/accounts"
)

type authStub struct{}

func (authStub) Authenticate(_ context.Context, token string) (accounts.Principal, error) {
	switch token {
	case "bad":
		return accounts.Principal{}, accounts.ErrUnauthenticated
	case "outage":
		return accounts.Principal{}, errors.New("authentication unavailable")
	case "inactive":
		return accounts.Principal{AccountID: testID, Status: accounts.StatusDeactivated}, nil
	default:
		return accounts.Principal{AccountID: testID, Status: accounts.StatusActive}, nil
	}
}

func TestSearchHTTPBoundary(t *testing.T) {
	repo := &repoStub{items: []Result{}}
	service := NewService(repo, scopeStub{}, testSecret)
	mux := http.NewServeMux()
	NewHandler(service, authStub{}, log.New(io.Discard, "", 0)).Register(mux)
	base := "/api/v1/worlds/" + testWorld + "/search"
	for _, tc := range []struct {
		name, path, token string
		status            int
	}{{"missing authentication", base + "?q=river", "", 401}, {"bad authentication", base + "?q=river", "bad", 401}, {"inactive", base + "?q=river", "inactive", 401}, {"auth unavailable", base + "?q=river", "outage", 503}, {"blank query", base + "?q=%20", "ok", 422}, {"missing query", base, "ok", 422}, {"duplicate query", base + "?q=river&q=sea", "ok", 400}, {"unknown parameter", base + "?q=river&actorId=1", "ok", 400}, {"malformed encoding", base + "?q=%ZZ", "ok", 400}, {"malformed limit", base + "?q=river&limit=abc", "ok", 400}, {"invalid kind", base + "?q=river&kind=media", "ok", 422}, {"invalid world", "/api/v1/worlds/invalid/search?q=river", "ok", 400}, {"success", base + "?q=river", "ok", 200}, {"wiki disabled", "/api/v1/wikis/" + testWorld + "/search?q=river", "ok", 404}} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
			}
			if tc.status != 404 && rec.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatal("search response not private/no-store")
			}
			if tc.name == "blank query" {
				var e Error
				if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || len(e.FieldErrors["q"]) == 0 {
					t.Fatal("missing object field errors", rec.Body.String())
				}
			}
			if tc.status == 200 {
				var body map[string]any
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if _, ok := body["items"].([]any); !ok {
					t.Fatal("items is not array", body)
				}
			}
		})
	}
	repo.err = errors.New("index unavailable")
	req := httptest.NewRequest(http.MethodGet, base+"?q=river", nil)
	req.Header.Set("Authorization", "Bearer ok")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 503 {
		t.Fatal("search dependency outage", rec.Code)
	}
}
