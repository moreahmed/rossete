package accounts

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

	"rossete/internal/platform/httpapi"
)

const (
	testAdminID       = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	testUserID        = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	testWorldID       = "44444444-4444-4444-8444-444444444444"
	testAdminPassword = "admin-password-123"
	testUserPassword  = "user-password-1234"
)

type apiFixture struct {
	repo       Repository
	auditRepo  *MemoryRepository
	env        *testEnv
	root       http.Handler
	events     *RecordingPublisher
	worlds     *fakeWorlds
	auth       *AuthManager
	sessions   *MemorySessionStore
	adminToken string
	userToken  string
	seedTime   time.Time
}

func newAPIFixture(t *testing.T) *apiFixture {
	return newAPIFixtureWithRepo(t, NewMemoryRepository())
}

func newAPIFixtureWithRepo(t *testing.T, repo Repository) *apiFixture {
	t.Helper()
	env := newTestEnv()
	now := env.clock
	seed := func(memory *MemoryRepository) {
		seedAccount := func(account Account, password string) {
			memory.Seed(account)
			hash, err := fastTestHasher.Hash(password)
			if err != nil {
				t.Fatalf("hash seed password: %v", err)
			}
			changedAt := account.CreatedAt
			memory.SeedCredential(Credential{
				AccountID:         account.ID,
				PasswordHash:      hash,
				PasswordChangedAt: &changedAt,
			})
		}
		seedAccount(Account{
			ID:           testAdminID,
			Email:        "admin@example.com",
			DisplayName:  "Platform Admin",
			Status:       StatusActive,
			PlatformRole: RolePlatformAdmin,
			CreatedAt:    now,
			UpdatedAt:    now,
			Version:      1,
		}, testAdminPassword)
		seedAccount(Account{
			ID:           testUserID,
			Email:        "user@example.com",
			DisplayName:  "Regular User",
			Status:       StatusActive,
			PlatformRole: RoleUser,
			CreatedAt:    now.Add(-time.Minute),
			UpdatedAt:    now.Add(-time.Minute),
			Version:      1,
		}, testUserPassword)
	}
	switch typed := repo.(type) {
	case *MemoryRepository:
		seed(typed)
	case *failingRepository:
		if memory, ok := typed.Repository.(*MemoryRepository); ok {
			seed(memory)
		}
	}
	auditRepo := memoryRepository(repo)
	worlds := &fakeWorlds{allowed: map[string]string{testWorldID: testAdminID}}
	events := &RecordingPublisher{}
	svc := NewService(repo, events, worlds)
	svc.hasher = fastTestHasher
	svc.now = func() time.Time { return env.clock }
	svc.newID = func() string {
		env.seq++
		return "10000000-0000-4000-8000-" + leftPad12(env.seq)
	}
	sessions := NewMemorySessionStore()
	auth := NewAuthManager(repo, sessions, "test-secret")
	auth.hasher = fastTestHasher
	auth.now = func() time.Time { return env.clock }
	adminLogin, svcErr := auth.Login(context.Background(), LoginRequest{Email: "admin@example.com", Password: testAdminPassword})
	if svcErr != nil {
		t.Fatalf("login seeded admin: %v", svcErr)
	}
	userLogin, svcErr := auth.Login(context.Background(), LoginRequest{Email: "user@example.com", Password: testUserPassword})
	if svcErr != nil {
		t.Fatalf("login seeded user: %v", svcErr)
	}
	svc.SetSessionRevoker(auth)
	handler := NewHandler(svc, auth, log.New(io.Discard, "", 0))
	mux := http.NewServeMux()
	handler.Register(mux)
	return &apiFixture{
		repo:       repo,
		auditRepo:  auditRepo,
		env:        env,
		root:       httpapi.Correlation(mux),
		events:     events,
		worlds:     worlds,
		auth:       auth,
		sessions:   sessions,
		adminToken: adminLogin.AccessToken,
		userToken:  userLogin.AccessToken,
		seedTime:   now,
	}
}

func memoryRepository(repo Repository) *MemoryRepository {
	switch typed := repo.(type) {
	case *MemoryRepository:
		return typed
	case *failingRepository:
		return memoryRepository(typed.Repository)
	default:
		return nil
	}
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

func (f *apiFixture) request(t *testing.T, method, path, token, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	f.root.ServeHTTP(rec, req)
	return rec
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) ErrorResponse {
	t.Helper()
	var payload ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode error response: %v body=%s", err, rec.Body.String())
	}
	return payload
}

func decodeAccount(t *testing.T, rec *httptest.ResponseRecorder) Account {
	t.Helper()
	var account Account
	if err := json.Unmarshal(rec.Body.Bytes(), &account); err != nil {
		t.Fatalf("decode account: %v body=%s", err, rec.Body.String())
	}
	return account
}

func TestHTTPAuthorizationStatuses(t *testing.T) {
	f := newAPIFixture(t)

	rec := f.request(t, http.MethodGet, "/api/v1/admin/accounts", "", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing token status = %d, want 401", rec.Code)
	}
	if rec.Header().Get("WWW-Authenticate") == "" {
		t.Fatalf("expected WWW-Authenticate header")
	}
	if body := decodeError(t, rec); body.Code != "unauthorized" {
		t.Fatalf("error code = %q", body.Code)
	}

	rec = f.request(t, http.MethodGet, "/api/v1/admin/accounts", "wrong-token", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid token status = %d, want 401", rec.Code)
	}

	rec = f.request(t, http.MethodGet, "/api/v1/admin/accounts", f.userToken, "", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin status = %d, want 403", rec.Code)
	}
	if body := decodeError(t, rec); body.Code != "forbidden" {
		t.Fatalf("error code = %q", body.Code)
	}

	rec = f.request(t, http.MethodGet, "/api/v1/admin/accounts", f.adminToken, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin status = %d, want 200 body=%s", rec.Code, rec.Body.String())
	}
	var page AccountPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode page: %v", err)
	}
	if len(page.Items) != 2 || page.NextCursor != nil {
		t.Fatalf("unexpected page: %+v", page)
	}
}

func TestHTTPAccountLifecycle(t *testing.T) {
	f := newAPIFixture(t)

	// Create.
	rec := f.request(t, http.MethodPost, "/api/v1/admin/accounts", f.adminToken,
		`{"email":"  New.User@Example.com ","displayName":"New User","avatarUrl":"https://cdn.example.com/a.png","initialPassword":"initial-password-123","platformRole":"user","status":"pending"}`,
		map[string]string{"X-Request-ID": "req-create"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("create ETag = %q", rec.Header().Get("ETag"))
	}
	if rec.Header().Get("X-Request-ID") != "req-create" {
		t.Fatalf("correlation id not echoed: %q", rec.Header().Get("X-Request-ID"))
	}
	created := decodeAccount(t, rec)
	if created.Email != "new.user@example.com" || created.Version != 1 || created.Status != StatusPending {
		t.Fatalf("unexpected created account: %+v", created)
	}
	audits := f.auditRepo.AuditEntries()
	if len(audits) == 0 || audits[len(audits)-1].CorrelationID != "req-create" {
		t.Fatalf("audit missing correlation id: %+v", audits)
	}

	// Duplicate email.
	rec = f.request(t, http.MethodPost, "/api/v1/admin/accounts", f.adminToken,
		`{"email":"NEW.USER@example.com","displayName":"Other","initialPassword":"initial-password-123"}`, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate status = %d body=%s", rec.Code, rec.Body.String())
	}
	dupErr := decodeError(t, rec)
	if dupErr.Code != "duplicate_email" || len(dupErr.FieldErrors) != 1 || dupErr.FieldErrors[0].Field != "email" {
		t.Fatalf("unexpected duplicate error: %+v", dupErr)
	}

	// Invalid create input and unknown field.
	rec = f.request(t, http.MethodPost, "/api/v1/admin/accounts", f.adminToken,
		`{"email":"bad","displayName":""}`, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid create status = %d body=%s", rec.Code, rec.Body.String())
	}
	if body := decodeError(t, rec); len(body.FieldErrors) != 3 {
		t.Fatalf("expected 3 field errors, got %+v", body.FieldErrors)
	}
	rec = f.request(t, http.MethodPost, "/api/v1/admin/accounts", f.adminToken,
		`{"email":"ok@example.com","displayName":"Ok","unexpected":true}`, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d, want 400", rec.Code)
	}
	rec = f.request(t, http.MethodPost, "/api/v1/admin/accounts", f.adminToken, `{`, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed JSON status = %d, want 400", rec.Code)
	}

	// Get.
	rec = f.request(t, http.MethodGet, "/api/v1/admin/accounts/"+created.ID, f.adminToken, "", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("get status=%d etag=%q body=%s", rec.Code, rec.Header().Get("ETag"), rec.Body.String())
	}

	// Patch with If-Match.
	rec = f.request(t, http.MethodPatch, "/api/v1/admin/accounts/"+created.ID, f.adminToken,
		`{"displayName":"Renamed User","avatarUrl":null}`,
		map[string]string{"If-Match": `"1"`, "Content-Type": "application/merge-patch+json", "X-Request-ID": "req-update"})
	if rec.Code != http.StatusOK {
		t.Fatalf("patch status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("patch ETag = %q", rec.Header().Get("ETag"))
	}
	updated := decodeAccount(t, rec)
	if updated.DisplayName != "Renamed User" || updated.AvatarURL != nil || updated.Version != 2 {
		t.Fatalf("unexpected updated account: %+v", updated)
	}
	audits = f.auditRepo.AuditEntries()
	lastAudit := audits[len(audits)-1]
	if lastAudit.Action != EventAccountUpdated || lastAudit.CorrelationID != "req-update" {
		t.Fatalf("unexpected update audit: %+v", lastAudit)
	}

	// Stale If-Match.
	rec = f.request(t, http.MethodPatch, "/api/v1/admin/accounts/"+created.ID, f.adminToken,
		`{"displayName":"Stale"}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusConflict || decodeError(t, rec).Code != "stale_version" {
		t.Fatalf("stale patch status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Unknown patch field and empty patch.
	rec = f.request(t, http.MethodPatch, "/api/v1/admin/accounts/"+created.ID, f.adminToken, `{"email":"x@example.com"}`, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown patch field status = %d", rec.Code)
	}
	rec = f.request(t, http.MethodPatch, "/api/v1/admin/accounts/"+created.ID, f.adminToken, `{}`, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty patch status = %d", rec.Code)
	}
	// Semantic validation -> 422 with field errors.
	rec = f.request(t, http.MethodPatch, "/api/v1/admin/accounts/"+created.ID, f.adminToken,
		`{"displayName":"  "}`, map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty displayName status = %d body=%s", rec.Code, rec.Body.String())
	}
	if body := decodeError(t, rec); len(body.FieldErrors) != 1 || body.FieldErrors[0].Field != "displayName" {
		t.Fatalf("unexpected field errors: %+v", body.FieldErrors)
	}

	// Deactivate (soft removal), idempotent repeat.
	rec = f.request(t, http.MethodDelete, "/api/v1/admin/accounts/"+created.ID, f.adminToken, `{"reason":"Offboarded"}`, nil)
	if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Fatalf("delete status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(t, http.MethodDelete, "/api/v1/admin/accounts/"+created.ID, f.adminToken, "", nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("repeated delete status = %d", rec.Code)
	}
	rec = f.request(t, http.MethodGet, "/api/v1/admin/accounts/"+created.ID, f.adminToken, "", nil)
	deactivated := decodeAccount(t, rec)
	if deactivated.Status != StatusDeactivated || deactivated.DeactivatedAt == nil || deactivated.Version != 3 {
		t.Fatalf("unexpected deactivated account: %+v", deactivated)
	}

	// Reactivate.
	rec = f.request(t, http.MethodPost, "/api/v1/admin/accounts/"+created.ID+"/reactivate", f.adminToken, "", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"4"` {
		t.Fatalf("reactivate status=%d etag=%q body=%s", rec.Code, rec.Header().Get("ETag"), rec.Body.String())
	}
	reactivated := decodeAccount(t, rec)
	if reactivated.Status != StatusActive || reactivated.DeactivatedAt != nil {
		t.Fatalf("unexpected reactivated account: %+v", reactivated)
	}
	rec = f.request(t, http.MethodPost, "/api/v1/admin/accounts/"+created.ID+"/reactivate", f.adminToken, "", nil)
	if rec.Code != http.StatusConflict || decodeError(t, rec).Code != "invalid_state" {
		t.Fatalf("repeat reactivate status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Missing account.
	rec = f.request(t, http.MethodGet, "/api/v1/admin/accounts/99999999-9999-4999-8999-999999999999", f.adminToken, "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing account status = %d", rec.Code)
	}
}

func TestHTTPDeactivationBlocksAuthentication(t *testing.T) {
	f := newAPIFixture(t)
	rec := f.request(t, http.MethodDelete, "/api/v1/admin/accounts/"+testUserID, f.adminToken, "", nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("deactivate user status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(t, http.MethodGet, "/api/v1/admin/accounts", f.userToken, "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("deactivated account auth status = %d, want 401", rec.Code)
	}
	rec = f.request(t, http.MethodPost, "/api/v1/admin/accounts/"+testUserID+"/reactivate", f.adminToken, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("reactivate user status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(t, http.MethodGet, "/api/v1/admin/accounts", f.userToken, "", nil)
	// Revoked access tokens stay invalid after reactivation.
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("reactivated account reused revoked token status = %d, want 401", rec.Code)
	}
	fresh := f.login(t, "user@example.com", testUserPassword)
	if fresh.code != http.StatusOK {
		t.Fatalf("fresh login after reactivation status = %d body=%s", fresh.code, fresh.body)
	}
	freshLogin := decodeLogin(t, fresh.body)
	rec = f.request(t, http.MethodGet, "/api/v1/admin/accounts", freshLogin.AccessToken, "", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("reactivated non-admin auth status = %d, want 403", rec.Code)
	}
}

func TestHTTPActivatePendingAccount(t *testing.T) {
	f := newAPIFixture(t)
	rec := f.request(t, http.MethodPost, "/api/v1/admin/accounts", f.adminToken,
		`{"email":"pending-user@example.com","displayName":"Pending User","initialPassword":"initial-password-123","status":"pending"}`,
		nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create pending account status=%d body=%s", rec.Code, rec.Body.String())
	}
	pending := decodeAccount(t, rec)

	rec = f.request(t, http.MethodPost, "/api/v1/admin/accounts/"+pending.ID+"/activate", f.adminToken, "", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("activate status=%d etag=%q body=%s", rec.Code, rec.Header().Get("ETag"), rec.Body.String())
	}
	activated := decodeAccount(t, rec)
	if activated.Status != StatusActive || activated.Version != 2 {
		t.Fatalf("unexpected activated account: %+v", activated)
	}
	if login := f.login(t, "pending-user@example.com", "initial-password-123"); login.code != http.StatusOK {
		t.Fatalf("activated account could not log in: status=%d body=%s", login.code, login.body)
	}

	rec = f.request(t, http.MethodPost, "/api/v1/admin/accounts/"+pending.ID+"/activate", f.adminToken, "", nil)
	if rec.Code != http.StatusConflict || decodeError(t, rec).Code != "invalid_state" {
		t.Fatalf("repeat activate status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPLastAdminProtection(t *testing.T) {
	f := newAPIFixture(t)
	rec := f.request(t, http.MethodDelete, "/api/v1/admin/accounts/"+testAdminID, f.adminToken, "", nil)
	if rec.Code != http.StatusConflict || decodeError(t, rec).Code != "last_admin" {
		t.Fatalf("deactivate last admin status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(t, http.MethodPatch, "/api/v1/admin/accounts/"+testAdminID, f.adminToken,
		`{"platformRole":"user"}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusConflict || decodeError(t, rec).Code != "last_admin" {
		t.Fatalf("demote last admin status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPWorldContext(t *testing.T) {
	f := newAPIFixture(t)
	rec := f.request(t, http.MethodGet, "/api/v1/admin/accounts", f.adminToken, "", map[string]string{"X-World-ID": "not-a-uuid"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed world status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(t, http.MethodGet, "/api/v1/admin/accounts", f.adminToken, "", map[string]string{"X-World-ID": "55555555-5555-4555-8555-555555555555"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown world status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(t, http.MethodGet, "/api/v1/admin/accounts", f.adminToken, "", map[string]string{"X-World-ID": testWorldID})
	if rec.Code != http.StatusOK {
		t.Fatalf("visible world status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPListPaginationAndValidation(t *testing.T) {
	f := newAPIFixture(t)
	rec := f.request(t, http.MethodGet, "/api/v1/admin/accounts?limit=1", f.adminToken, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list limit=1 status = %d body=%s", rec.Code, rec.Body.String())
	}
	var page AccountPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.NextCursor == nil {
		t.Fatalf("unexpected page: %+v", page)
	}
	rec = f.request(t, http.MethodGet, "/api/v1/admin/accounts?limit=1&cursor="+*page.NextCursor, f.adminToken, "", nil)
	var second AccountPage
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &second) != nil {
		t.Fatalf("second page failed: %d %s", rec.Code, rec.Body.String())
	}
	if len(second.Items) != 1 || second.Items[0].ID == page.Items[0].ID || second.NextCursor != nil {
		t.Fatalf("unexpected second page: %+v", second)
	}

	rec = f.request(t, http.MethodGet, "/api/v1/admin/accounts?limit=notanint", f.adminToken, "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad limit status = %d", rec.Code)
	}
	rec = f.request(t, http.MethodGet, "/api/v1/admin/accounts?status=unknown", f.adminToken, "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad status filter status = %d", rec.Code)
	}
	rec = f.request(t, http.MethodGet, "/api/v1/admin/accounts?query=admin&platformRole=platform_admin&status=active", f.adminToken, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("filtered list status = %d body=%s", rec.Code, rec.Body.String())
	}
	var filtered AccountPage
	if err := json.Unmarshal(rec.Body.Bytes(), &filtered); err != nil {
		t.Fatal(err)
	}
	if len(filtered.Items) != 1 || filtered.Items[0].ID != testAdminID {
		t.Fatalf("unexpected filtered page: %+v", filtered)
	}
}

func TestHTTPServiceUnavailable(t *testing.T) {
	base := NewMemoryRepository()
	failing := &failingRepository{Repository: base, listErr: ErrUnavailable}
	f := newAPIFixtureWithRepo(t, failing)
	rec := f.request(t, http.MethodGet, "/api/v1/admin/accounts", f.adminToken, "", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Retry-After") != "5" {
		t.Fatalf("Retry-After = %q", rec.Header().Get("Retry-After"))
	}
	body := decodeError(t, rec)
	if body.Code != "service_unavailable" || body.RetryAfterSeconds == nil || *body.RetryAfterSeconds != 5 {
		t.Fatalf("unexpected 503 body: %+v", body)
	}
}

func TestHTTPEventsPublishedAfterCommit(t *testing.T) {
	f := newAPIFixture(t)
	eventsBefore := len(f.events.Events)
	rec := f.request(t, http.MethodPost, "/api/v1/admin/accounts", f.adminToken,
		`{"email":"event@example.com","displayName":"Event User","initialPassword":"initial-password-123"}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", rec.Code, rec.Body.String())
	}
	if len(f.events.Events) != eventsBefore+1 || f.events.Events[len(f.events.Events)-1].Type != EventAccountCreated {
		t.Fatalf("unexpected events: %+v", f.events.Events)
	}
}
