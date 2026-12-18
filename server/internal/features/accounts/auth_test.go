package accounts

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

func jsonBody(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	return string(data)
}

func decodeLogin(t *testing.T, body []byte) LoginResponse {
	t.Helper()
	var resp LoginResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("decode login response: %v body=%s", err, body)
	}
	return resp
}

func (f *apiFixture) login(t *testing.T, email, password string) *httpResult {
	t.Helper()
	rec := f.request(t, http.MethodPost, "/api/v1/auth/login", "", jsonBody(t, map[string]string{
		"email":    email,
		"password": password,
	}), nil)
	return &httpResult{code: rec.Code, body: rec.Body.Bytes(), header: rec.Header()}
}

type httpResult struct {
	code   int
	body   []byte
	header http.Header
}

func TestHTTPAuthLoginRefreshLogoutLifecycle(t *testing.T) {
	f := newAPIFixture(t)

	// Unknown email, wrong password, and pending accounts all get the same 401.
	unknown := f.login(t, "nobody@example.com", "wrong-password-123")
	if unknown.code != http.StatusUnauthorized {
		t.Fatalf("unknown email status = %d body=%s", unknown.code, unknown.body)
	}
	unknownErr := decodeErrorBytes(t, unknown.body)
	if unknownErr.Code != "invalid_credentials" {
		t.Fatalf("unknown email code = %q", unknownErr.Code)
	}

	wrong := f.login(t, "user@example.com", "wrong-password-123")
	if wrong.code != http.StatusUnauthorized || !orBytesEqual(wrong, unknown) {
		t.Fatalf("wrong password response = %d %s, want %d %s", wrong.code, wrong.body, unknown.code, unknown.body)
	}

	rec := f.request(t, http.MethodPost, "/api/v1/admin/accounts", f.adminToken,
		`{"email":"pending@example.com","displayName":"Pending User","initialPassword":"pending-password-123"}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create pending status = %d body=%s", rec.Code, rec.Body.String())
	}
	pending := f.login(t, "pending@example.com", "pending-password-123")
	if pending.code != http.StatusUnauthorized || !orBytesEqual(pending, unknown) {
		t.Fatalf("pending login = %d %s, want same 401 as unknown", pending.code, pending.body)
	}

	// Successful normal-user login.
	ok := f.login(t, "  USER@example.com ", testUserPassword)
	if ok.code != http.StatusOK {
		t.Fatalf("login status = %d body=%s", ok.code, ok.body)
	}
	if strings.Contains(strings.ToLower(string(ok.body)), "password") || strings.Contains(string(ok.body), testUserPassword) {
		t.Fatalf("login response leaked password material: %s", ok.body)
	}
	var respMap map[string]json.RawMessage
	if err := json.Unmarshal(ok.body, &respMap); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"accessToken", "refreshToken", "expiresAt", "account"} {
		if _, exists := respMap[key]; !exists {
			t.Fatalf("login response missing %q: %s", key, ok.body)
		}
	}
	if len(respMap) != 4 {
		t.Fatalf("login response has unexpected fields: %s", ok.body)
	}
	var accountMap map[string]json.RawMessage
	if err := json.Unmarshal(respMap["account"], &accountMap); err != nil {
		t.Fatal(err)
	}
	if len(accountMap) != 5 {
		t.Fatalf("authenticated account has unexpected fields: %s", respMap["account"])
	}
	login := decodeLogin(t, ok.body)
	if login.AccessToken == "" || len(login.RefreshToken) < 32 {
		t.Fatalf("tokens missing or too short: %+v", login)
	}
	if !login.ExpiresAt.After(f.env.clock) {
		t.Fatalf("expiresAt = %v, want after %v", login.ExpiresAt, f.env.clock)
	}
	if login.Account.ID != testUserID || login.Account.Email != "user@example.com" ||
		login.Account.DisplayName != "Regular User" || login.Account.Status != StatusActive ||
		login.Account.PlatformRole != RoleUser {
		t.Fatalf("unexpected authenticated account: %+v", login.Account)
	}

	// /auth/me works for a normal user, but admin routes stay forbidden.
	rec = f.request(t, http.MethodGet, "/api/v1/auth/me", login.AccessToken, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("me status = %d body=%s", rec.Code, rec.Body.String())
	}
	var me AuthenticatedAccount
	if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil || me.ID != testUserID || me.PlatformRole != RoleUser {
		t.Fatalf("unexpected me response: %+v err=%v", me, err)
	}
	rec = f.request(t, http.MethodGet, "/api/v1/admin/accounts", login.AccessToken, "", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("regular user admin route status = %d, want 403", rec.Code)
	}

	// Refresh rotates credentials; the old refresh token cannot be reused.
	refreshedRec := f.request(t, http.MethodPost, "/api/v1/auth/refresh", "", jsonBody(t, map[string]string{
		"refreshToken": login.RefreshToken,
	}), nil)
	if refreshedRec.Code != http.StatusOK {
		t.Fatalf("refresh status = %d body=%s", refreshedRec.Code, refreshedRec.Body.String())
	}
	refreshed := decodeLogin(t, refreshedRec.Body.Bytes())
	if refreshed.AccessToken == login.AccessToken || refreshed.RefreshToken == login.RefreshToken {
		t.Fatalf("refresh did not rotate tokens")
	}
	if refreshed.Account.ID != testUserID || refreshed.Account.PlatformRole != RoleUser {
		t.Fatalf("unexpected refresh account: %+v", refreshed.Account)
	}
	rec = f.request(t, http.MethodPost, "/api/v1/auth/refresh", "", jsonBody(t, map[string]string{
		"refreshToken": login.RefreshToken,
	}), nil)
	if rec.Code != http.StatusUnauthorized || decodeError(t, rec).Code != "invalid_token" {
		t.Fatalf("reused refresh token status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Logout revokes the refresh credential and is idempotent for the same
	// authenticated caller.
	rec = f.request(t, http.MethodPost, "/api/v1/auth/logout", refreshed.AccessToken,
		jsonBody(t, map[string]string{"refreshToken": refreshed.RefreshToken}), nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(t, http.MethodPost, "/api/v1/auth/logout", refreshed.AccessToken,
		jsonBody(t, map[string]string{"refreshToken": refreshed.RefreshToken}), nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("repeated logout status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(t, http.MethodPost, "/api/v1/auth/refresh", "", jsonBody(t, map[string]string{
		"refreshToken": refreshed.RefreshToken,
	}), nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("refresh after logout status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Platform administrators use the same login flow and can administer accounts.
	adminResp := f.login(t, "admin@example.com", testAdminPassword)
	if adminResp.code != http.StatusOK {
		t.Fatalf("admin login status = %d body=%s", adminResp.code, adminResp.body)
	}
	adminLogin := decodeLogin(t, adminResp.body)
	if adminLogin.Account.PlatformRole != RolePlatformAdmin {
		t.Fatalf("admin role = %q", adminLogin.Account.PlatformRole)
	}
	rec = f.request(t, http.MethodGet, "/api/v1/admin/accounts", adminLogin.AccessToken, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin list with login token status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func orBytesEqual(a, b *httpResult) bool {
	if a.code != b.code {
		return false
	}
	return string(a.body) == string(b.body)
}

func decodeErrorBytes(t *testing.T, body []byte) ErrorResponse {
	t.Helper()
	var payload ErrorResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decode error response: %v body=%s", err, body)
	}
	return payload
}

func TestHTTPAuthValidationAndExpiry(t *testing.T) {
	f := newAPIFixture(t)

	rec := f.request(t, http.MethodPost, "/api/v1/auth/login", "", `{}`, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty login status = %d body=%s", rec.Code, rec.Body.String())
	}
	body := decodeError(t, rec)
	fields := map[string]bool{}
	for _, field := range body.FieldErrors {
		fields[field.Field] = true
	}
	if !fields["email"] || !fields["password"] {
		t.Fatalf("expected email and password field errors, got %+v", body.FieldErrors)
	}

	rec = f.request(t, http.MethodPost, "/api/v1/auth/login", "",
		`{"email":"not-an-email","password":"short"}`, nil)
	if rec.Code != http.StatusBadRequest || len(decodeError(t, rec).FieldErrors) != 2 {
		t.Fatalf("invalid login fields status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(t, http.MethodPost, "/api/v1/auth/login", "",
		`{"email":"user@example.com","password":"valid-password-123","extra":true}`, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown login field status = %d", rec.Code)
	}
	rec = f.request(t, http.MethodPost, "/api/v1/auth/refresh", "", `{}`, nil)
	if rec.Code != http.StatusBadRequest || decodeError(t, rec).FieldErrors[0].Field != "refreshToken" {
		t.Fatalf("refresh validation status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(t, http.MethodPost, "/api/v1/auth/refresh", "", `{"refreshToken":"short"}`, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("short refresh token status = %d", rec.Code)
	}
	rec = f.request(t, http.MethodGet, "/api/v1/auth/me", "", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated me status = %d", rec.Code)
	}
	rec = f.request(t, http.MethodGet, "/api/v1/auth/me", "not-a-token", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid token me status = %d", rec.Code)
	}
	rec = f.request(t, http.MethodPost, "/api/v1/admin/accounts", f.adminToken,
		`{"email":"nopass@example.com","displayName":"No Password"}`, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("create without initialPassword status=%d body=%s", rec.Code, rec.Body.String())
	}
	if fields := decodeError(t, rec).FieldErrors; len(fields) != 1 || fields[0].Field != "initialPassword" {
		t.Fatalf("expected initialPassword field error, got %+v", fields)
	}

	loginResp := f.login(t, "user@example.com", testUserPassword)
	if loginResp.code != http.StatusOK {
		t.Fatalf("login status=%d body=%s", loginResp.code, loginResp.body)
	}
	login := decodeLogin(t, loginResp.body)

	rec = f.request(t, http.MethodPost, "/api/v1/auth/logout", login.AccessToken, `{}`, nil)
	if rec.Code != http.StatusBadRequest || decodeError(t, rec).FieldErrors[0].Field != "refreshToken" {
		t.Fatalf("logout validation status=%d body=%s", rec.Code, rec.Body.String())
	}

	// The access token stays valid through the configured seven-day session.
	if !login.ExpiresAt.Equal(f.env.clock.Add(7 * 24 * time.Hour)) {
		t.Fatalf("access expiry = %v, want seven days after %v", login.ExpiresAt, f.env.clock)
	}
	f.env.clock = f.env.clock.Add(6*24*time.Hour + 23*time.Hour)
	rec = f.request(t, http.MethodGet, "/api/v1/auth/me", login.AccessToken, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("access token expired before seven days: status=%d", rec.Code)
	}
	rec = f.request(t, http.MethodPost, "/api/v1/auth/refresh", "",
		jsonBody(t, map[string]string{"refreshToken": login.RefreshToken}), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("refresh after access expiry status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPAuthLoginThrottlingAndLockout(t *testing.T) {
	f := newAPIFixture(t)
	const wrongPassword = "wrong-password-123"

	for i := 0; i < 5; i++ {
		res := f.login(t, "user@example.com", wrongPassword)
		if res.code != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d body=%s", i+1, res.code, res.body)
		}
	}
	locked := f.login(t, "user@example.com", testUserPassword)
	if locked.code != http.StatusTooManyRequests {
		t.Fatalf("locked login status = %d body=%s", locked.code, locked.body)
	}
	if retry := locked.header.Get("Retry-After"); retry == "" {
		t.Fatalf("locking response missing Retry-After header")
	}
	lockedErr := decodeErrorBytes(t, locked.body)
	if lockedErr.Code != "too_many_attempts" || lockedErr.RetryAfterSeconds == nil || *lockedErr.RetryAfterSeconds < 1 {
		t.Fatalf("unexpected lockout error: %+v", lockedErr)
	}
	if locked.header.Get("Retry-After") != strconv.Itoa(*lockedErr.RetryAfterSeconds) {
		t.Fatalf("Retry-After header = %q body = %d", locked.header.Get("Retry-After"), *lockedErr.RetryAfterSeconds)
	}

	// Unknown accounts are throttled the same way.
	for i := 0; i < 5; i++ {
		res := f.login(t, "unknown@example.com", wrongPassword)
		if res.code != http.StatusUnauthorized {
			t.Fatalf("unknown attempt %d status = %d", i+1, res.code)
		}
	}
	if res := f.login(t, "unknown@example.com", wrongPassword); res.code != http.StatusTooManyRequests {
		t.Fatalf("unknown throttled status = %d body=%s", res.code, res.body)
	}

	f.env.clock = f.env.clock.Add(defaultLockoutDuration + time.Second)
	if res := f.login(t, "user@example.com", testUserPassword); res.code != http.StatusOK {
		t.Fatalf("login after lockout expiry status=%d body=%s", res.code, res.body)
	}
}

func TestHTTPAuthDeactivationRevokesSessions(t *testing.T) {
	f := newAPIFixture(t)
	loginResp := f.login(t, "user@example.com", testUserPassword)
	if loginResp.code != http.StatusOK {
		t.Fatalf("login status=%d body=%s", loginResp.code, loginResp.body)
	}
	login := decodeLogin(t, loginResp.body)

	rec := f.request(t, http.MethodDelete, "/api/v1/admin/accounts/"+testUserID, f.adminToken, "", nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("deactivate status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := f.request(t, http.MethodGet, "/api/v1/auth/me", login.AccessToken, "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("deactivated access token status = %d, want 401", rec.Code)
	}
	rec = f.request(t, http.MethodPost, "/api/v1/auth/refresh", "",
		jsonBody(t, map[string]string{"refreshToken": login.RefreshToken}), nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("deactivated refresh status = %d, want 401", rec.Code)
	}
	if res := f.login(t, "user@example.com", testUserPassword); res.code != http.StatusUnauthorized {
		t.Fatalf("deactivated login status = %d, want 401", res.code)
	}

	rec = f.request(t, http.MethodPost, "/api/v1/admin/accounts/"+testUserID+"/reactivate", f.adminToken, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("reactivate status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Reactivation must not silently restore revoked sessions.
	if rec := f.request(t, http.MethodGet, "/api/v1/auth/me", login.AccessToken, "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked access token restored after reactivation: %d", rec.Code)
	}
	rec = f.request(t, http.MethodPost, "/api/v1/auth/refresh", "",
		jsonBody(t, map[string]string{"refreshToken": login.RefreshToken}), nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked refresh token restored after reactivation: %d", rec.Code)
	}
	// A fresh login works again once the account is active.
	freshResp := f.login(t, "user@example.com", testUserPassword)
	if freshResp.code != http.StatusOK {
		t.Fatalf("fresh login after reactivation status=%d body=%s", freshResp.code, freshResp.body)
	}
	fresh := decodeLogin(t, freshResp.body)
	if rec := f.request(t, http.MethodGet, "/api/v1/auth/me", fresh.AccessToken, "", nil); rec.Code != http.StatusOK {
		t.Fatalf("fresh access token status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestCreateStoresHashedPasswordAndNeverReturnsIt(t *testing.T) {
	f := newAPIFixture(t)
	const password = "created-account-password"
	rec := f.request(t, http.MethodPost, "/api/v1/admin/accounts", f.adminToken,
		jsonBody(t, map[string]any{
			"email":           "hashed@example.com",
			"displayName":     "Hashed User",
			"initialPassword": password,
			"status":          "active",
		}), nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), password) || strings.Contains(strings.ToLower(rec.Body.String()), "password") {
		t.Fatalf("create response leaked password material: %s", rec.Body.String())
	}
	created := decodeAccount(t, rec)
	credential, err := f.repo.GetCredential(context.Background(), created.ID)
	if err != nil {
		t.Fatalf("get credential: %v", err)
	}
	if credential.PasswordHash == password || !strings.HasPrefix(credential.PasswordHash, "$pbkdf2-sha256$") {
		t.Fatalf("password was not hashed: %q", credential.PasswordHash)
	}
	if credential.PasswordChangedAt == nil || credential.FailedLoginCount != 0 || credential.LockedUntil != nil {
		t.Fatalf("unexpected initial credential state: %+v", credential)
	}
	for _, event := range f.events.Events {
		data, _ := json.Marshal(event)
		if strings.Contains(strings.ToLower(string(data)), "password") {
			t.Fatalf("event leaked password material: %s", data)
		}
	}
	for _, audit := range f.auditRepo.AuditEntries() {
		for _, field := range audit.ChangedFields {
			if strings.Contains(strings.ToLower(field), "password") {
				t.Fatalf("audit changed fields leaked password: %+v", audit)
			}
		}
	}
}
