package relationtrees

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGraphRequestRequiresViewportButAcceptsNull(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{"omitted", `{"nodes":[],"edges":[],"annotations":[]}`, false},
		{"null", `{"nodes":[],"edges":[],"annotations":[],"viewport":null}`, true},
		{"object", `{"nodes":[],"edges":[],"annotations":[],"viewport":{"x":0,"y":0,"zoom":1}}`, true},
		{"response only field", `{"nodes":[],"edges":[],"annotations":[],"viewport":null,"variantId":"11111111-1111-4111-8111-111111111111"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPut, "/", strings.NewReader(tc.body))
			g, api := decodeGraphRequest(httptest.NewRecorder(), r)
			if tc.valid && api != nil {
				t.Fatalf("unexpected error: %+v", api)
			}
			if !tc.valid && (api == nil || api.Status != 400) {
				t.Fatalf("expected 400, got %+v", api)
			}
			if tc.name == "null" && g.Viewport != nil {
				t.Fatal("explicit null must be accepted")
			}
		})
	}
}
