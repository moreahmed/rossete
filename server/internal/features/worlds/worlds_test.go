package worlds

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"rossete/internal/features/accounts"
	"rossete/internal/platform/httpapi"
)

const (
	ownerID         = "11111111-1111-4111-8111-111111111111"
	adminID         = "22222222-2222-4222-8222-222222222222"
	editorID        = "33333333-3333-4333-8333-333333333333"
	viewerID        = "44444444-4444-4444-8444-444444444444"
	outsiderID      = "55555555-5555-4555-8555-555555555555"
	superAdminID    = "66666666-6666-4666-8666-666666666666"
	platformAdminID = "77777777-7777-4777-8777-777777777777"
	missingWorldID  = "88888888-8888-4888-8888-888888888888"
)

type fakeAuthenticator struct {
	principals map[string]accounts.Principal
	err        error
}

func (f *fakeAuthenticator) Authenticate(_ context.Context, token string) (accounts.Principal, error) {
	if f.err != nil {
		return accounts.Principal{}, f.err
	}
	principal, ok := f.principals[token]
	if !ok {
		return accounts.Principal{}, accounts.ErrUnauthenticated
	}
	return principal, nil
}

type worldFixture struct {
	t       *testing.T
	repo    *MemoryRepository
	service *Service
	root    http.Handler
	events  *RecordingPublisher
	auth    *fakeAuthenticator
	clock   time.Time
	seq     int
	tokens  map[string]string
}

func newWorldFixture(t *testing.T) *worldFixture {
	t.Helper()
	repo := NewMemoryRepository()
	events := &RecordingPublisher{}
	service := NewService(repo, events)
	clock := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	service.now = func() time.Time {
		clock = clock.Add(time.Second)
		return clock
	}
	f := &worldFixture{
		t:       t,
		repo:    repo,
		service: service,
		events:  events,
		clock:   clock,
	}
	f.service.newID = func() string {
		f.seq++
		return "20000000-0000-4000-8000-" + leftPad12(f.seq)
	}
	tokens := map[string]string{
		"owner":    "token-owner",
		"admin":    "token-admin",
		"editor":   "token-editor",
		"viewer":   "token-viewer",
		"outsider": "token-outsider",
		"super":    "token-super",
		"platform": "token-platform",
	}
	f.tokens = tokens
	f.auth = &fakeAuthenticator{principals: map[string]accounts.Principal{
		tokens["owner"]: {
			AccountID: ownerID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive,
		},
		tokens["admin"]: {
			AccountID: adminID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive,
		},
		tokens["editor"]: {
			AccountID: editorID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive,
		},
		tokens["viewer"]: {
			AccountID: viewerID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive,
		},
		tokens["outsider"]: {
			AccountID: outsiderID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive,
		},
		tokens["super"]: {
			AccountID: superAdminID, PlatformRole: accounts.RoleSuperAdmin, Status: accounts.StatusActive,
		},
		tokens["platform"]: {
			AccountID: platformAdminID, PlatformRole: accounts.RolePlatformAdmin, Status: accounts.StatusActive,
		},
	}}
	handler := NewHandler(service, f.auth, log.New(io.Discard, "", 0))
	mux := http.NewServeMux()
	handler.Register(mux)
	f.root = httpapi.Correlation(mux)
	return f
}

func leftPad12(n int) string {
	s := "000000000000"
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return s[:len(s)-len(digits)] + digits
}

func (f *worldFixture) request(method, path, roleOrToken, body string, headers map[string]string) *httptest.ResponseRecorder {
	f.t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if roleOrToken != "" {
		token := roleOrToken
		if mapped, ok := f.tokens[roleOrToken]; ok {
			token = mapped
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	f.root.ServeHTTP(rec, req)
	return rec
}

func decodeWorldError(t *testing.T, rec *httptest.ResponseRecorder) ErrorResponse {
	t.Helper()
	var payload ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode error response: %v body=%s", err, rec.Body.String())
	}
	return payload
}

func decodeWorld(t *testing.T, rec *httptest.ResponseRecorder) World {
	t.Helper()
	var world World
	if err := json.Unmarshal(rec.Body.Bytes(), &world); err != nil {
		t.Fatalf("decode world: %v body=%s", err, rec.Body.String())
	}
	return world
}

func decodeWorldPage(t *testing.T, rec *httptest.ResponseRecorder) WorldPage {
	t.Helper()
	var page WorldPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode world page: %v body=%s", err, rec.Body.String())
	}
	return page
}

func (f *worldFixture) createWorld(token, body string) World {
	f.t.Helper()
	rec := f.request(http.MethodPost, "/api/v1/worlds", token, body, nil)
	if rec.Code != http.StatusCreated {
		f.t.Fatalf("create world status = %d body=%s", rec.Code, rec.Body.String())
	}
	return decodeWorld(f.t, rec)
}

func (f *worldFixture) addMembers(worldID string) {
	f.t.Helper()
	f.repo.SeedMembership(Membership{WorldID: worldID, AccountID: adminID, RoleID: RoleAdmin, Status: MembershipActive})
	f.repo.SeedMembership(Membership{WorldID: worldID, AccountID: editorID, RoleID: RoleEditor, Status: MembershipActive})
	f.repo.SeedMembership(Membership{WorldID: worldID, AccountID: viewerID, RoleID: RoleViewer, Status: MembershipActive})
}

func TestHTTPWorldCreateAndAuthentication(t *testing.T) {
	f := newWorldFixture(t)

	rec := f.request(http.MethodGet, "/api/v1/worlds", "", "", nil)
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
		t.Fatalf("unauthenticated list status = %d headers=%v", rec.Code, rec.Header())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds", "bad-token", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid token status = %d", rec.Code)
	}

	rec = f.request(http.MethodPost, "/api/v1/worlds", "owner",
		`{"name":"  Aether  ","description":" A shared world ","genre":" Fantasy ","theme":{"colorMode":"dark","accentColor":"#112233"}}`,
		map[string]string{"X-Request-ID": "req-world-create"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("create ETag = %q", rec.Header().Get("ETag"))
	}
	world := decodeWorld(t, rec)
	if world.ID == "" || world.OwnerAccountID != ownerID || world.Name != "Aether" ||
		world.Description == nil || *world.Description != "A shared world" ||
		world.Genre == nil || *world.Genre != "Fantasy" ||
		world.Status != StatusActive || world.Version != 1 || world.DeletedAt != nil ||
		world.Theme.ColorMode != "dark" || world.Theme.AccentColor == nil || *world.Theme.AccentColor != "#112233" {
		t.Fatalf("unexpected created world: %+v", world)
	}
	if world.CreatedAt.IsZero() || world.UpdatedAt.IsZero() {
		t.Fatalf("missing timestamps: %+v", world)
	}

	membership, err := f.repo.GetMembership(context.Background(), world.ID, ownerID)
	if err != nil {
		t.Fatalf("owner membership missing: %v", err)
	}
	if membership.RoleID != RoleOwner || membership.Status != MembershipActive {
		t.Fatalf("unexpected owner membership: %+v", membership)
	}

	audits := f.repo.AuditEntries()
	if len(audits) != 1 {
		t.Fatalf("audit count = %d", len(audits))
	}
	audit := audits[0]
	if audit.ActorID != ownerID || audit.WorldID != world.ID || audit.Action != EventWorldCreated ||
		audit.CorrelationID != "req-world-create" || audit.OccurredAt.IsZero() {
		t.Fatalf("unexpected audit entry: %+v", audit)
	}
	if len(f.events.Events) != 1 || f.events.Events[0].Type != EventWorldCreated || f.events.Events[0].WorldID != world.ID {
		t.Fatalf("unexpected events: %+v", f.events.Events)
	}

	// Default theme when omitted.
	rec = f.request(http.MethodPost, "/api/v1/worlds", "owner", `{"name":"Default Theme"}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create default theme status = %d body=%s", rec.Code, rec.Body.String())
	}
	defaulted := decodeWorld(t, rec)
	if defaulted.Theme.ColorMode != "system" || defaulted.Theme.AccentColor != nil {
		t.Fatalf("unexpected default theme: %+v", defaulted.Theme)
	}
}

func TestHTTPWorldValidation(t *testing.T) {
	f := newWorldFixture(t)

	cases := []struct {
		name   string
		body   string
		status int
		field  string
	}{
		{"missing name", `{}`, http.StatusUnprocessableEntity, "name"},
		{"blank name", `{"name":"   "}`, http.StatusUnprocessableEntity, "name"},
		{"name too long", `{"name":"` + strings.Repeat("a", 121) + `"}`, http.StatusUnprocessableEntity, "name"},
		{"description too long", `{"name":"W","description":"` + strings.Repeat("a", 2001) + `"}`, http.StatusUnprocessableEntity, "description"},
		{"genre too long", `{"name":"W","genre":"` + strings.Repeat("a", 101) + `"}`, http.StatusUnprocessableEntity, "genre"},
		{"invalid color mode", `{"name":"W","theme":{"colorMode":"neon"}}`, http.StatusUnprocessableEntity, "theme.colorMode"},
		{"empty color mode", `{"name":"W","theme":{"colorMode":""}}`, http.StatusUnprocessableEntity, "theme.colorMode"},
		{"invalid accent", `{"name":"W","theme":{"accentColor":"red"}}`, http.StatusUnprocessableEntity, "theme.accentColor"},
		{"null theme", `{"name":"W","theme":null}`, http.StatusUnprocessableEntity, "theme"},
		{"null name", `{"name":null}`, http.StatusUnprocessableEntity, "name"},
		{"unknown setting", `{"name":"W","theme":{"unknown":"x"}}`, http.StatusBadRequest, ""},
		{"immutable field", `{"name":"W","status":"deleted"}`, http.StatusBadRequest, ""},
		{"malformed", `{"name":`, http.StatusBadRequest, ""},
		{"wrong type", `{"name":42}`, http.StatusUnprocessableEntity, "name"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := f.request(http.MethodPost, "/api/v1/worlds", "owner", tc.body, nil)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d body=%s", rec.Code, tc.status, rec.Body.String())
			}
			if tc.field != "" {
				payload := decodeWorldError(t, rec)
				found := false
				for _, fieldErr := range payload.FieldErrors {
					if fieldErr.Field == tc.field {
						found = true
					}
				}
				if !found {
					t.Fatalf("missing field error for %q: %+v", tc.field, payload.FieldErrors)
				}
			}
		})
	}

	// Invalid UUID on read/update/delete.
	for _, method := range []string{http.MethodGet, http.MethodPatch, http.MethodDelete} {
		rec := f.request(method, "/api/v1/worlds/not-a-uuid", "owner", "", map[string]string{"If-Match": `"1"`})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s invalid uuid status = %d body=%s", method, rec.Code, rec.Body.String())
		}
	}
}

func TestHTTPWorldUpdateAndConcurrency(t *testing.T) {
	f := newWorldFixture(t)
	world := f.createWorld("owner", `{"name":"Original","description":"desc","genre":"genre","theme":{"colorMode":"light","accentColor":"#aabbcc"}}`)

	rec := f.request(http.MethodPatch, "/api/v1/worlds/"+world.ID, "owner", `{"name":"Updated"}`, nil)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("missing If-Match status = %d body=%s", rec.Code, rec.Body.String())
	}

	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+world.ID, "owner", `{"name":"Updated"}`, map[string]string{"If-Match": `"9"`})
	if rec.Code != http.StatusPreconditionFailed {
		t.Fatalf("stale If-Match status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("stale response ETag = %q, want current version", rec.Header().Get("ETag"))
	}
	if payload := decodeWorldError(t, rec); payload.Code != "precondition_failed" {
		t.Fatalf("stale code = %q", payload.Code)
	}

	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+world.ID, "owner", `{}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty patch status = %d body=%s", rec.Code, rec.Body.String())
	}

	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+world.ID, "owner",
		`{"name":"  Renamed  ","description":null,"genre":"Sci-Fi","theme":{"colorMode":"dark"}}`,
		map[string]string{"If-Match": `"1"`, "X-Request-ID": "req-world-update"})
	if rec.Code != http.StatusOK {
		t.Fatalf("update status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("update ETag = %q", rec.Header().Get("ETag"))
	}
	updated := decodeWorld(t, rec)
	if updated.Name != "Renamed" || updated.Description != nil || updated.Genre == nil || *updated.Genre != "Sci-Fi" ||
		updated.Theme.ColorMode != "dark" || updated.Theme.AccentColor == nil || *updated.Theme.AccentColor != "#aabbcc" ||
		updated.Version != 2 || !updated.UpdatedAt.After(world.UpdatedAt) {
		t.Fatalf("unexpected updated world: %+v", updated)
	}

	rec = f.request(http.MethodGet, "/api/v1/worlds/"+world.ID, "owner", "", nil)
	got := decodeWorld(t, rec)
	if got.Name != "Renamed" || got.Version != 2 || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("persisted world mismatch: %+v", got)
	}

	// The update audit records changed fields and correlation id.
	audits := f.repo.AuditEntries()
	last := audits[len(audits)-1]
	if last.Action != EventWorldUpdated || last.WorldID != world.ID || last.CorrelationID != "req-world-update" {
		t.Fatalf("unexpected update audit: %+v", last)
	}
	wantFields := map[string]bool{"name": true, "description": true, "genre": true, "theme": true}
	for _, field := range last.ChangedFields {
		delete(wantFields, field)
	}
	if len(wantFields) != 0 {
		t.Fatalf("missing changed fields %v in %+v", wantFields, last.ChangedFields)
	}

	// Unknown/immutable fields are rejected.
	for _, body := range []string{`{"id":"x"}`, `{"ownerAccountId":"` + ownerID + `"}`, `{"version":99}`, `{"status":"deleted"}`, `{"createdAt":"2026-01-01T00:00:00Z"}`} {
		rec = f.request(http.MethodPatch, "/api/v1/worlds/"+world.ID, "owner", body, map[string]string{"If-Match": `"2"`})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("patch %s status = %d body=%s", body, rec.Code, rec.Body.String())
		}
	}

	// Validation applies to patch fields as well.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+world.ID, "owner", `{"name":"  ","theme":{"colorMode":"invalid"}}`, map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid patch status = %d body=%s", rec.Code, rec.Body.String())
	}
	errors := decodeWorldError(t, rec).FieldErrors
	if len(errors) != 2 {
		t.Fatalf("invalid patch field errors = %+v", errors)
	}
}

func TestHTTPWorldRoleAuthorization(t *testing.T) {
	f := newWorldFixture(t)
	world := f.createWorld("owner", `{"name":"Shared"}`)
	f.addMembers(world.ID)

	// Visible to all active members, but not outsiders.
	for _, role := range []string{"owner", "admin", "editor", "viewer"} {
		rec := f.request(http.MethodGet, "/api/v1/worlds/"+world.ID, role, "", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s get status = %d body=%s", role, rec.Code, rec.Body.String())
		}
		rec = f.request(http.MethodGet, "/api/v1/worlds", role, "", nil)
		if page := decodeWorldPage(t, rec); rec.Code != http.StatusOK || len(page.Items) != 1 {
			t.Fatalf("%s list status = %d page=%+v", role, rec.Code, page)
		}
	}
	rec := f.request(http.MethodGet, "/api/v1/worlds/"+world.ID, "outsider", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("outsider get status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+missingWorldID, "outsider", "", nil)
	if rec.Code != http.StatusNotFound || rec.Body.String() != f.request(http.MethodGet, "/api/v1/worlds/"+world.ID, "outsider", "", nil).Body.String() {
		t.Fatalf("inaccessible and missing worlds should share a response: %s", rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds", "outsider", "", nil)
	if page := decodeWorldPage(t, rec); len(page.Items) != 0 {
		t.Fatalf("outsider list should be empty: %+v", page)
	}

	// Platform admin is not a World bypass.
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+world.ID, "platform", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("platform admin without membership get status = %d", rec.Code)
	}
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+world.ID, "platform", `{"name":"Nope"}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("platform admin without membership patch status = %d", rec.Code)
	}

	// Editors and viewers can view but not update or delete.
	for _, role := range []string{"editor", "viewer"} {
		rec = f.request(http.MethodPatch, "/api/v1/worlds/"+world.ID, role, `{"name":"Nope"}`, map[string]string{"If-Match": `"1"`})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s patch status = %d body=%s", role, rec.Code, rec.Body.String())
		}
		rec = f.request(http.MethodDelete, "/api/v1/worlds/"+world.ID, role, "", map[string]string{"If-Match": `"1"`})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s delete status = %d body=%s", role, rec.Code, rec.Body.String())
		}
		rec = f.request(http.MethodPost, "/api/v1/worlds/"+world.ID+"/restore", role, "", map[string]string{"If-Match": `"1"`})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s restore status = %d body=%s", role, rec.Code, rec.Body.String())
		}
	}

	// Admin can update but cannot delete.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+world.ID, "admin", `{"description":"Admin edit"}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK {
		t.Fatalf("admin patch status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+world.ID, "admin", "", map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("admin delete status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Every member can create their own World and becomes its owner.
	own := f.createWorld("editor", `{"name":"Editor World"}`)
	if own.OwnerAccountID != editorID {
		t.Fatalf("editor-owned world owner = %q", own.OwnerAccountID)
	}

	// Super-admin has global administrative access and is audited.
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+world.ID, "super", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("super-admin get status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+world.ID, "super", `{"genre":"Admin"}`, map[string]string{
		"If-Match": `"2"`, "X-Request-ID": "req-super-world",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("super-admin patch status = %d body=%s", rec.Code, rec.Body.String())
	}
	audits := f.repo.AuditEntries()
	last := audits[len(audits)-1]
	if last.ActorID != superAdminID || last.CorrelationID != "req-super-world" {
		t.Fatalf("super-admin audit mismatch: %+v", last)
	}
}

func TestHTTPWorldSoftDeleteAndRestore(t *testing.T) {
	f := newWorldFixture(t)
	world := f.createWorld("owner", `{"name":"Recoverable"}`)
	f.addMembers(world.ID)

	// Delete requires a precondition and owner role.
	rec := f.request(http.MethodDelete, "/api/v1/worlds/"+world.ID, "owner", "", nil)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("delete missing If-Match status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+world.ID, "owner", "", map[string]string{"If-Match": `"5"`})
	if rec.Code != http.StatusPreconditionFailed || rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("delete stale If-Match status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+world.ID, "owner", "", map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d body=%s", rec.Code, rec.Body.String())
	}

	deleted, err := f.repo.Get(context.Background(), world.ID)
	if err != nil {
		t.Fatalf("get deleted world: %v", err)
	}
	if deleted.Status != StatusDeleted || deleted.DeletedAt == nil || deleted.Version != 2 || deleted.ID != world.ID {
		t.Fatalf("unexpected deleted world: %+v", deleted)
	}

	// Idempotent repeated delete, even with the old If-Match, must not bump version.
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+world.ID, "owner", "", map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("repeat delete status = %d body=%s", rec.Code, rec.Body.String())
	}
	afterRepeat, _ := f.repo.Get(context.Background(), world.ID)
	if afterRepeat.Version != 2 || !afterRepeat.UpdatedAt.Equal(deleted.UpdatedAt) {
		t.Fatalf("repeat delete mutated world: %+v", afterRepeat)
	}
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+world.ID, "editor", "", map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("member repeat delete status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Hidden from active lists and ordinary members; visible to owner in deleted area.
	rec = f.request(http.MethodGet, "/api/v1/worlds", "owner", "", nil)
	if page := decodeWorldPage(t, rec); len(page.Items) != 0 {
		t.Fatalf("deleted world leaked into active list: %+v", page)
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+world.ID, "editor", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("editor deleted get status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+world.ID, "owner", "", nil)
	if rec.Code != http.StatusOK || decodeWorld(t, rec).Status != StatusDeleted {
		t.Fatalf("owner deleted get status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/deleted", "owner", "", nil)
	if page := decodeWorldPage(t, rec); rec.Code != http.StatusOK || len(page.Items) != 1 || page.Items[0].ID != world.ID {
		t.Fatalf("owner deleted list status = %d page=%+v", rec.Code, page)
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/deleted", "editor", "", nil)
	if page := decodeWorldPage(t, rec); len(page.Items) != 0 {
		t.Fatalf("editor deleted list should be empty: %+v", page)
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/deleted", "super", "", nil)
	if page := decodeWorldPage(t, rec); len(page.Items) != 1 {
		t.Fatalf("super-admin deleted list should contain world: %+v", page)
	}

	// Deleted worlds cannot be patched.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+world.ID, "owner", `{"name":"Changed"}`, map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusConflict {
		t.Fatalf("patch deleted status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Restore validation and lifecycle.
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+world.ID+"/restore", "owner", "", nil)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("restore missing If-Match status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+world.ID+"/restore", "owner", "", map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusPreconditionFailed || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("restore stale status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+world.ID+"/restore", "owner", "", map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusOK {
		t.Fatalf("restore status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("ETag") != `"3"` {
		t.Fatalf("restore ETag = %q", rec.Header().Get("ETag"))
	}
	restored := decodeWorld(t, rec)
	if restored.ID != world.ID || restored.Status != StatusActive || restored.DeletedAt != nil || restored.Version != 3 {
		t.Fatalf("unexpected restored world: %+v", restored)
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+world.ID, "editor", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("editor get restored world status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+world.ID+"/restore", "owner", "", map[string]string{"If-Match": `"3"`})
	if rec.Code != http.StatusConflict {
		t.Fatalf("restore active world status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Super-admin can delete and restore any World.
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+world.ID, "super", "", map[string]string{"If-Match": `"3"`})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("super-admin delete status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+world.ID+"/restore", "super", "", map[string]string{"If-Match": `"4"`})
	if rec.Code != http.StatusOK {
		t.Fatalf("super-admin restore status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Audit trail covers deletion and restoration without account targets.
	actions := map[string]int{}
	for _, entry := range f.repo.AuditEntries() {
		actions[entry.Action]++
		if entry.WorldID != world.ID {
			t.Fatalf("unexpected audit world: %+v", entry)
		}
	}
	if actions[EventWorldDeleted] != 2 || actions[EventWorldRestored] != 2 {
		t.Fatalf("unexpected lifecycle audit actions: %+v", actions)
	}
}

func TestHTTPWorldListPaginationAndSearch(t *testing.T) {
	f := newWorldFixture(t)
	first := f.createWorld("owner", `{"name":"Alpha World"}`)
	second := f.createWorld("owner", `{"name":"Beta World"}`)
	third := f.createWorld("owner", `{"name":"Alpha Again"}`)

	rec := f.request(http.MethodGet, "/api/v1/worlds?limit=2", "owner", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d body=%s", rec.Code, rec.Body.String())
	}
	page := decodeWorldPage(t, rec)
	if len(page.Items) != 2 || page.NextCursor == nil {
		t.Fatalf("unexpected first page: %+v", page)
	}
	if page.Items[0].ID != third.ID || page.Items[1].ID != second.ID {
		t.Fatalf("unexpected order (updatedAt desc): %+v", page.Items)
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds?limit=2&cursor="+*page.NextCursor, "owner", "", nil)
	page2 := decodeWorldPage(t, rec)
	if rec.Code != http.StatusOK || len(page2.Items) != 1 || page2.Items[0].ID != first.ID || page2.NextCursor != nil {
		t.Fatalf("unexpected second page: %+v", page2)
	}

	rec = f.request(http.MethodGet, "/api/v1/worlds?query=alpha", "owner", "", nil)
	page = decodeWorldPage(t, rec)
	if len(page.Items) != 2 {
		t.Fatalf("search results = %+v", page.Items)
	}
	for _, item := range page.Items {
		if !strings.Contains(strings.ToLower(item.Name), "alpha") {
			t.Fatalf("search returned non-matching world: %+v", item)
		}
	}

	for _, query := range []string{"limit=0", "limit=101", "limit=x", "cursor=not-base64", "query=" + strings.Repeat("a", 201)} {
		rec = f.request(http.MethodGet, "/api/v1/worlds?"+query, "owner", "", nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("list ?%s status = %d body=%s", query, rec.Code, rec.Body.String())
		}
	}
}

func TestPersistentAccessStoreAndChecker(t *testing.T) {
	repo := NewMemoryRepository()
	world := World{
		ID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", OwnerAccountID: ownerID, Name: "Stored",
		Theme: DefaultTheme(), Status: StatusActive, Version: 1,
	}
	repo.Seed(world)

	checker := NewChecker()
	checker.AddWorld("33333333-3333-4333-8333-333333333333")
	checker.SetStore(repo)

	ctx := context.Background()
	exists, err := checker.WorldExists(ctx, world.ID)
	if err != nil || !exists {
		t.Fatalf("stored world exists = %v err=%v", exists, err)
	}
	exists, err = checker.WorldExists(ctx, "33333333-3333-4333-8333-333333333333")
	if err != nil || !exists {
		t.Fatalf("seed world exists = %v err=%v", exists, err)
	}
	visible, err := checker.CanAccessWorld(ctx, ownerID, world.ID)
	if err != nil || !visible {
		t.Fatalf("owner access = %v err=%v", visible, err)
	}
	visible, err = checker.CanAccessWorld(ctx, outsiderID, world.ID)
	if err != nil || visible {
		t.Fatalf("outsider access = %v err=%v", visible, err)
	}

	// An active member can access; invited and removed memberships cannot.
	repo.SeedMembership(Membership{WorldID: world.ID, AccountID: editorID, RoleID: RoleEditor, Status: MembershipInvited})
	visible, _ = checker.CanAccessWorld(ctx, editorID, world.ID)
	if visible {
		t.Fatal("invited membership should not grant access")
	}
	repo.SeedMembership(Membership{WorldID: world.ID, AccountID: editorID, RoleID: RoleEditor, Status: MembershipActive})
	visible, _ = checker.CanAccessWorld(ctx, editorID, world.ID)
	if !visible {
		t.Fatal("active membership should grant access")
	}

	// Deleted worlds remain known but are not accessible to ordinary accounts.
	deleted := world
	deleted.Status = StatusDeleted
	repo.Seed(deleted)
	exists, _ = checker.WorldExists(ctx, world.ID)
	if !exists {
		t.Fatal("deleted world should still exist for administrative checks")
	}
	visible, _ = checker.CanAccessWorld(ctx, ownerID, world.ID)
	if visible {
		t.Fatal("deleted world should not be accessible for ordinary context")
	}
}
