package accounts

import (
	"encoding/json"
	"net/http"
	"testing"
)

func (f *apiFixture) createSuperAdmin(t *testing.T, email, password string) (Account, LoginResponse) {
	t.Helper()
	rec := f.request(t, http.MethodPost, "/api/v1/admin/accounts", f.adminToken, jsonBody(t, map[string]any{
		"email":           email,
		"displayName":     "Super Administrator",
		"initialPassword": password,
		"platformRole":    "super_admin",
		"status":          "active",
	}), nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create super-admin status = %d body=%s", rec.Code, rec.Body.String())
	}
	account := decodeAccount(t, rec)
	if account.PlatformRole != RoleSuperAdmin || account.Status != StatusActive {
		t.Fatalf("unexpected created super-admin: %+v", account)
	}
	loginResp := f.login(t, email, password)
	if loginResp.code != http.StatusOK {
		t.Fatalf("super-admin login status = %d body=%s", loginResp.code, loginResp.body)
	}
	login := decodeLogin(t, loginResp.body)
	if login.Account.PlatformRole != RoleSuperAdmin {
		t.Fatalf("super-admin login role = %q", login.Account.PlatformRole)
	}
	return account, login
}

func TestHTTPSuperAdminLoginAndAdministration(t *testing.T) {
	f := newAPIFixture(t)
	_, login := f.createSuperAdmin(t, "root@example.com", "super-secret-123")

	rec := f.request(t, http.MethodGet, "/api/v1/auth/me", login.AccessToken, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("super-admin me status = %d body=%s", rec.Code, rec.Body.String())
	}
	var me AuthenticatedAccount
	if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil || me.PlatformRole != RoleSuperAdmin {
		t.Fatalf("unexpected super-admin me: %+v err=%v", me, err)
	}

	rec = f.request(t, http.MethodGet, "/api/v1/admin/accounts", login.AccessToken, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("super-admin list status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Super-admins use the same refresh rotation and logout revocation flow.
	refreshedRec := f.request(t, http.MethodPost, "/api/v1/auth/refresh", "",
		jsonBody(t, map[string]string{"refreshToken": login.RefreshToken}), nil)
	if refreshedRec.Code != http.StatusOK {
		t.Fatalf("super-admin refresh status = %d body=%s", refreshedRec.Code, refreshedRec.Body.String())
	}
	refreshed := decodeLogin(t, refreshedRec.Body.Bytes())
	if refreshed.Account.PlatformRole != RoleSuperAdmin || refreshed.RefreshToken == login.RefreshToken {
		t.Fatalf("unexpected super-admin refresh response: %+v", refreshed)
	}
	rec = f.request(t, http.MethodPost, "/api/v1/auth/logout", refreshed.AccessToken,
		jsonBody(t, map[string]string{"refreshToken": refreshed.RefreshToken}), nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("super-admin logout status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPSuperAdminGlobalWorldScope(t *testing.T) {
	f := newAPIFixture(t)
	account, login := f.createSuperAdmin(t, "root@example.com", "super-secret-123")

	const globalWorldID = "55555555-5555-4555-8555-555555555555"
	const unknownWorldID = "66666666-6666-4666-8666-666666666666"
	f.worlds.worlds = map[string]bool{globalWorldID: true}

	// The platform administrator is not a member of the new World.
	rec := f.request(t, http.MethodGet, "/api/v1/admin/accounts", f.adminToken, "",
		map[string]string{"X-World-ID": globalWorldID})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("platform admin without membership status = %d, want 404", rec.Code)
	}

	// A super-admin has explicit global scope across Worlds.
	rec = f.request(t, http.MethodGet, "/api/v1/admin/accounts", login.AccessToken, "",
		map[string]string{"X-World-ID": globalWorldID})
	if rec.Code != http.StatusOK {
		t.Fatalf("super-admin world list status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(t, http.MethodGet, "/api/v1/admin/accounts/"+testUserID, login.AccessToken, "",
		map[string]string{"X-World-ID": globalWorldID})
	if rec.Code != http.StatusOK {
		t.Fatalf("super-admin world get status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Global scope still requires the World to exist.
	rec = f.request(t, http.MethodGet, "/api/v1/admin/accounts", login.AccessToken, "",
		map[string]string{"X-World-ID": unknownWorldID})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("super-admin unknown world status = %d, want 404", rec.Code)
	}

	// Super-admin mutations in a World are audited with actor, action,
	// resource/World, timestamp, and correlation id.
	rec = f.request(t, http.MethodPost, "/api/v1/admin/accounts", login.AccessToken, jsonBody(t, map[string]any{
		"email":           "world-user@example.com",
		"displayName":     "World User",
		"initialPassword": "world-user-password",
	}), map[string]string{
		"X-World-ID":   globalWorldID,
		"X-Request-ID": "req-super-world",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("super-admin world create status = %d body=%s", rec.Code, rec.Body.String())
	}
	created := decodeAccount(t, rec)

	var found bool
	for _, entry := range f.auditRepo.AuditEntries() {
		if entry.AccountID == created.ID && entry.Action == EventAccountCreated {
			found = true
			if entry.ActorID != account.ID || entry.WorldID != globalWorldID ||
				entry.CorrelationID != "req-super-world" || entry.OccurredAt.IsZero() {
				t.Fatalf("incomplete super-admin World audit entry: %+v", entry)
			}
		}
	}
	if !found {
		t.Fatal("missing audit entry for super-admin World mutation")
	}

	// The audit trail never includes authentication secrets.
	for _, entry := range f.auditRepo.AuditEntries() {
		for _, field := range entry.ChangedFields {
			if field == "password" || field == "initialPassword" {
				t.Fatalf("audit leaked password field: %+v", entry)
			}
		}
	}
}

func TestHTTPLastActiveSuperAdminProtection(t *testing.T) {
	f := newAPIFixture(t)
	first, _ := f.createSuperAdmin(t, "root1@example.com", "super-secret-123")

	// The final active super-admin cannot be demoted or deactivated.
	rec := f.request(t, http.MethodPatch, "/api/v1/admin/accounts/"+first.ID, f.adminToken,
		`{"platformRole":"platform_admin"}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusConflict || decodeError(t, rec).Code != "last_admin" {
		t.Fatalf("demote final super-admin status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(t, http.MethodDelete, "/api/v1/admin/accounts/"+first.ID, f.adminToken, "", nil)
	if rec.Code != http.StatusConflict || decodeError(t, rec).Code != "last_admin" {
		t.Fatalf("deactivate final super-admin status = %d body=%s", rec.Code, rec.Body.String())
	}

	// A second active super-admin allows deactivating the first.
	second, _ := f.createSuperAdmin(t, "root2@example.com", "super-secret-456")
	rec = f.request(t, http.MethodDelete, "/api/v1/admin/accounts/"+first.ID, f.adminToken, "", nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("deactivate non-final super-admin status = %d body=%s", rec.Code, rec.Body.String())
	}

	// The remaining super-admin is now protected.
	rec = f.request(t, http.MethodDelete, "/api/v1/admin/accounts/"+second.ID, f.adminToken, "", nil)
	if rec.Code != http.StatusConflict || decodeError(t, rec).Code != "last_admin" {
		t.Fatalf("deactivate remaining super-admin status = %d body=%s", rec.Code, rec.Body.String())
	}
}
