package relationships

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"rossete/internal/features/accounts"
	"strings"
	"testing"
)

type authenticator struct{}

func (authenticator) Authenticate(_ context.Context, token string) (accounts.Principal, error) {
	if token != "valid" {
		return accounts.Principal{}, accounts.ErrUnauthenticated
	}
	return actor, nil
}
func TestRelationshipHTTPContract(t *testing.T) {
	s, _, _ := setup()
	mux := http.NewServeMux()
	NewHandler(s, authenticator{}).Register(mux)
	request := func(method, path, body, match, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if match != "" {
			req.Header.Set("If-Match", match)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	list := "/api/v1/worlds/" + world + "/cards/" + source + "/relationships"
	for _, tc := range []struct {
		body   string
		status int
	}{{`{"targetCardId":"` + target + `","type":"knows","direction":""}`, 422}, {`{"targetCardId":null,"type":"knows"}`, 422}, {`{"targetCardId":"` + target + `","type":"knows","unknown":true}`, 422}, {`null`, 400}, {`{} {}`, 400}} {
		rec := request("POST", list, tc.body, "", "valid")
		if rec.Code != tc.status {
			t.Fatal(rec.Code, rec.Body.String())
		}
	}
	rec := request("POST", list, `{"targetCardId":"`+target+`","type":"knows"}`, "", "valid")
	if rec.Code != 201 || rec.Header().Get("ETag") != `"1"` || rec.Header().Get("Location") == "" {
		t.Fatal(rec.Code, rec.Header(), rec.Body.String())
	}
	var created Relationship
	if e := json.Unmarshal(rec.Body.Bytes(), &created); e != nil {
		t.Fatal(e)
	}
	path := "/api/v1/worlds/" + world + "/relationships/" + created.ID
	for _, tc := range []struct {
		method, path, body, match, token string
		status                           int
	}{{"GET", list, "", "", "", 401}, {"GET", list + "?limit=0", "", "", "valid", 400}, {"GET", list + "?direction=invalid", "", "", "valid", 400}, {"GET", path, "", "", "valid", 200}, {"PATCH", path, `{"description":"note"}`, "", "valid", 428}, {"PATCH", path, `{"description":"note"}`, `"99"`, "valid", 412}, {"PATCH", path, `{"description":"note"}`, `"1"`, "valid", 200}, {"DELETE", path, "", `"2"`, "valid", 204}, {"DELETE", path, "", `"2"`, "valid", 204}, {"GET", path, "", "", "valid", 404}} {
		rec := request(tc.method, tc.path, tc.body, tc.match, tc.token)
		if rec.Code != tc.status {
			t.Fatalf("%s expected %d got %d %s", tc.method, tc.status, rec.Code, rec.Body.String())
		}
	}
}
