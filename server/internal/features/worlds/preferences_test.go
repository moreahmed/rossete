package worlds

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"rossete/internal/features/accounts"
	"rossete/internal/platform/httpapi"
)

func decodePreferences(t *testing.T, rec *httptest.ResponseRecorder) WorldPreferences {
	t.Helper()
	var payload WorldPreferences
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode preferences: %v body=%s", err, rec.Body.String())
	}
	return payload
}

func hasFieldError(payload ErrorResponse, field string) bool {
	for _, item := range payload.FieldErrors {
		if item.Field == field {
			return true
		}
	}
	return false
}

func TestHTTPWorldPreferencesDefaultsAndAuthorization(t *testing.T) {
	f := newWorldFixture(t)
	world := f.createWorld("owner", `{"name":"Preferences World"}`)
	f.addMembers(world.ID)

	rec := f.request(http.MethodGet, "/api/v1/worlds/"+world.ID+"/preferences", "owner", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get defaults status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("preferences ETag = %q", rec.Header().Get("ETag"))
	}
	defaults := decodePreferences(t, rec)
	if defaults.WorldID != world.ID || defaults.Version != 1 ||
		!defaults.AI.AssistantEnabled || !defaults.AI.EntityDetectionEnabled || !defaults.AI.AutoLinkingEnabled ||
		defaults.Appearance.ColorMode != "system" || defaults.Appearance.AccentColor != nil ||
		defaults.UpdatedAt.IsZero() || !defaults.UpdatedAt.Equal(world.CreatedAt) {
		t.Fatalf("unexpected default preferences: %+v", defaults)
	}

	for _, role := range []string{"owner", "admin", "editor", "viewer", "super"} {
		rec = f.request(http.MethodGet, "/api/v1/worlds/"+world.ID+"/preferences", role, "", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s get preferences status = %d body=%s", role, rec.Code, rec.Body.String())
		}
		wantCanUpdate := role == "owner" || role == "admin" || role == "super"
		if got := rec.Header().Get("X-Rossete-Can-Update-Preferences"); got != strconv.FormatBool(wantCanUpdate) {
			t.Fatalf("%s can-update header = %q, want %v", role, got, wantCanUpdate)
		}
	}
	for _, role := range []string{"outsider", "platform"} {
		rec = f.request(http.MethodGet, "/api/v1/worlds/"+world.ID+"/preferences", role, "", nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s get preferences status = %d body=%s", role, rec.Code, rec.Body.String())
		}
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/not-a-uuid/preferences", "owner", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid uuid status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+missingWorldID+"/preferences", "owner", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing world status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+world.ID+"/preferences", "", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPWorldPreferencesPatchMergeAndAudit(t *testing.T) {
	f := newWorldFixture(t)
	world := f.createWorld("owner", `{"name":"Patch Preferences"}`)
	f.addMembers(world.ID)
	path := "/api/v1/worlds/" + world.ID + "/preferences"

	rec := f.request(http.MethodPatch, path, "owner", `{"ai":{"assistantEnabled":false}}`, nil)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("missing If-Match status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, path, "owner", `{"ai":{"assistantEnabled":false}}`, map[string]string{"If-Match": `"9"`})
	if rec.Code != http.StatusPreconditionFailed || rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("stale If-Match status = %d etag=%q body=%s", rec.Code, rec.Header().Get("ETag"), rec.Body.String())
	}

	rec = f.request(http.MethodPatch, path, "owner", `{}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty patch status = %d body=%s", rec.Code, rec.Body.String())
	}
	if payload := decodeWorldError(t, rec); !hasFieldError(payload, "preferences") {
		t.Fatalf("empty patch missing preferences field error: %+v", payload.FieldErrors)
	}
	for _, emptySection := range []string{`{"ai":{}}`, `{"appearance":{}}`} {
		rec = f.request(http.MethodPatch, path, "owner", emptySection, map[string]string{"If-Match": `"1"`})
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("empty section %s status = %d body=%s", emptySection, rec.Code, rec.Body.String())
		}
		if payload := decodeWorldError(t, rec); !hasFieldError(payload, "preferences") {
			t.Fatalf("empty section %s missing preferences field error: %+v", emptySection, payload.FieldErrors)
		}
	}
	rec = f.request(http.MethodPatch, path, "owner", `{"ai":{"assistantEnabled":true}}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("no-op patch status = %d body=%s", rec.Code, rec.Body.String())
	}
	if payload := decodeWorldError(t, rec); !hasFieldError(payload, "ai.assistantEnabled") {
		t.Fatalf("no-op patch missing ai.assistantEnabled field error: %+v", payload.FieldErrors)
	}

	invalidCases := []struct {
		name   string
		body   string
		status int
		field  string
	}{
		{"unknown top-level", `{"unknown":true}`, http.StatusUnprocessableEntity, "unknown"},
		{"unknown nested ai", `{"ai":{"unknown":true}}`, http.StatusUnprocessableEntity, "ai.unknown"},
		{"unknown nested appearance", `{"appearance":{"unknown":true}}`, http.StatusUnprocessableEntity, "appearance.unknown"},
		{"non-boolean ai", `{"ai":{"assistantEnabled":"yes"}}`, http.StatusUnprocessableEntity, "ai.assistantEnabled"},
		{"numeric ai", `{"ai":{"autoLinkingEnabled":1}}`, http.StatusUnprocessableEntity, "ai.autoLinkingEnabled"},
		{"null ai value", `{"ai":{"entityDetectionEnabled":null}}`, http.StatusUnprocessableEntity, "ai.entityDetectionEnabled"},
		{"invalid color mode", `{"appearance":{"colorMode":"neon"}}`, http.StatusUnprocessableEntity, "appearance.colorMode"},
		{"empty color mode", `{"appearance":{"colorMode":""}}`, http.StatusUnprocessableEntity, "appearance.colorMode"},
		{"whitespace color mode", `{"appearance":{"colorMode":" light "}}`, http.StatusUnprocessableEntity, "appearance.colorMode"},
		{"null color mode", `{"appearance":{"colorMode":null}}`, http.StatusUnprocessableEntity, "appearance.colorMode"},
		{"numeric color mode", `{"appearance":{"colorMode":123}}`, http.StatusUnprocessableEntity, "appearance.colorMode"},
		{"malformed accent", `{"appearance":{"accentColor":"red"}}`, http.StatusUnprocessableEntity, "appearance.accentColor"},
		{"short hex accent", `{"appearance":{"accentColor":"#123"}}`, http.StatusUnprocessableEntity, "appearance.accentColor"},
		{"long hex accent", `{"appearance":{"accentColor":"#12345678"}}`, http.StatusUnprocessableEntity, "appearance.accentColor"},
		{"accent missing hash", `{"appearance":{"accentColor":"112233"}}`, http.StatusUnprocessableEntity, "appearance.accentColor"},
		{"whitespace accent", `{"appearance":{"accentColor":" #112233 "}}`, http.StatusUnprocessableEntity, "appearance.accentColor"},
		{"null ai object", `{"ai":null}`, http.StatusUnprocessableEntity, "ai"},
		{"non-object appearance", `{"appearance":[]}`, http.StatusUnprocessableEntity, "appearance"},
		{"malformed json", `{"ai":`, http.StatusBadRequest, ""},
		{"trailing json", `{"ai":{"assistantEnabled":false}}{}`, http.StatusBadRequest, ""},
		{"empty body", ``, http.StatusBadRequest, ""},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			rec := f.request(http.MethodPatch, path, "owner", tc.body, map[string]string{"If-Match": `"1"`})
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d body=%s", rec.Code, tc.status, rec.Body.String())
			}
			if tc.field != "" {
				payload := decodeWorldError(t, rec)
				if !hasFieldError(payload, tc.field) {
					t.Fatalf("missing field error %q: %+v", tc.field, payload.FieldErrors)
				}
			}
		})
	}

	// Multiple validation failures in one appearance patch are all returned.
	rec = f.request(http.MethodPatch, path, "owner",
		`{"appearance":{"colorMode":"neon","accentColor":"bad"}}`,
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("combined invalid appearance status = %d body=%s", rec.Code, rec.Body.String())
	}
	combined := decodeWorldError(t, rec)
	if !hasFieldError(combined, "appearance.colorMode") || !hasFieldError(combined, "appearance.accentColor") {
		t.Fatalf("expected both colorMode and accentColor field errors, got: %+v", combined.FieldErrors)
	}

	rec = f.request(http.MethodPatch, path, "owner",
		`{"ai":{"assistantEnabled":false,"entityDetectionEnabled":false},"appearance":{"colorMode":"dark","accentColor":"#4A88A0"}}`,
		map[string]string{
			"Content-Type": "application/merge-patch+json",
			"If-Match":     `"1"`,
			"X-Request-ID": "req-prefs-update",
		})
	if rec.Code != http.StatusOK {
		t.Fatalf("patch status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("patch ETag = %q", rec.Header().Get("ETag"))
	}
	if rec.Header().Get("X-Rossete-Can-Update-Preferences") != "true" {
		t.Fatalf("patch can-update header = %q, want true", rec.Header().Get("X-Rossete-Can-Update-Preferences"))
	}
	updated := decodePreferences(t, rec)
	if updated.WorldID != world.ID || updated.Version != 2 ||
		updated.AI.AssistantEnabled || updated.AI.EntityDetectionEnabled || !updated.AI.AutoLinkingEnabled ||
		updated.Appearance.ColorMode != "dark" || updated.Appearance.AccentColor == nil ||
		*updated.Appearance.AccentColor != "#4A88A0" {
		t.Fatalf("unexpected updated preferences: %+v", updated)
	}
	if !updated.UpdatedAt.After(world.UpdatedAt) {
		t.Fatalf("preferences updatedAt did not advance: %+v", updated)
	}

	audits := f.repo.AuditEntries()
	last := audits[len(audits)-1]
	if last.Action != EventWorldPreferencesUpdated || last.WorldID != world.ID ||
		last.ActorID != ownerID || last.CorrelationID != "req-prefs-update" {
		t.Fatalf("unexpected audit: %+v", last)
	}
	wantChanged := map[string]bool{
		"ai.assistantEnabled":       true,
		"ai.entityDetectionEnabled": true,
		"appearance.colorMode":      true,
		"appearance.accentColor":    true,
	}
	for _, field := range last.ChangedFields {
		delete(wantChanged, field)
	}
	if len(wantChanged) != 0 {
		t.Fatalf("missing changed preference paths %v in %+v", wantChanged, last.ChangedFields)
	}
	if len(f.events.Events) == 0 || f.events.Events[len(f.events.Events)-1].Type != EventWorldPreferencesUpdated {
		t.Fatalf("missing preferences event: %+v", f.events.Events)
	}

	// Partial merge leaves omitted values unchanged and explicit null clears accent.
	rec = f.request(http.MethodPatch, path, "owner", `{"appearance":{"accentColor":null}}`,
		map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusOK {
		t.Fatalf("clear accent status = %d body=%s", rec.Code, rec.Body.String())
	}
	cleared := decodePreferences(t, rec)
	if cleared.Version != 3 || cleared.Appearance.AccentColor != nil ||
		cleared.Appearance.ColorMode != "dark" || cleared.AI.AssistantEnabled {
		t.Fatalf("unexpected cleared preferences: %+v", cleared)
	}

	// Shared World version increments metadata updates too.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+world.ID, "owner", `{"name":"Renamed"}`,
		map[string]string{"If-Match": `"3"`})
	if rec.Code != http.StatusOK {
		t.Fatalf("metadata update status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, path, "owner", "", nil)
	got := decodePreferences(t, rec)
	if got.Version != 4 || rec.Header().Get("ETag") != `"4"` {
		t.Fatalf("preferences did not observe shared World version: %+v", got)
	}
	if !got.UpdatedAt.Equal(cleared.UpdatedAt) {
		t.Fatalf("metadata update changed preference updatedAt: got=%v want=%v", got.UpdatedAt, cleared.UpdatedAt)
	}
}

func TestHTTPWorldPreferencesResetAndDeletedWorlds(t *testing.T) {
	f := newWorldFixture(t)
	world := f.createWorld("owner", `{"name":"Resettable"}`)
	f.addMembers(world.ID)
	path := "/api/v1/worlds/" + world.ID + "/preferences"

	rec := f.request(http.MethodPatch, path, "owner",
		`{"ai":{"autoLinkingEnabled":false},"appearance":{"colorMode":"light","accentColor":"#112233"}}`,
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK {
		t.Fatalf("patch status = %d body=%s", rec.Code, rec.Body.String())
	}

	rec = f.request(http.MethodDelete, path, "owner", "", nil)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("reset missing If-Match status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodDelete, path, "owner", "", map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusPreconditionFailed || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("reset stale status = %d etag=%q body=%s", rec.Code, rec.Header().Get("ETag"), rec.Body.String())
	}
	rec = f.request(http.MethodDelete, path, "owner", "", map[string]string{"If-Match": `"2"`, "X-Request-ID": "req-prefs-reset"})
	if rec.Code != http.StatusOK {
		t.Fatalf("reset status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("ETag") != `"3"` {
		t.Fatalf("reset ETag = %q", rec.Header().Get("ETag"))
	}
	if rec.Header().Get("X-Rossete-Can-Update-Preferences") != "true" {
		t.Fatalf("reset can-update header = %q, want true", rec.Header().Get("X-Rossete-Can-Update-Preferences"))
	}
	reset := decodePreferences(t, rec)
	if reset.Version != 3 || !reset.AI.AssistantEnabled || !reset.AI.EntityDetectionEnabled || !reset.AI.AutoLinkingEnabled ||
		reset.Appearance.ColorMode != "system" || reset.Appearance.AccentColor != nil {
		t.Fatalf("unexpected reset preferences: %+v", reset)
	}

	audits := f.repo.AuditEntries()
	last := audits[len(audits)-1]
	if last.Action != EventWorldPreferencesReset || last.CorrelationID != "req-prefs-reset" {
		t.Fatalf("unexpected reset audit: %+v", last)
	}
	wantResetFields := map[string]bool{
		"ai.autoLinkingEnabled":  true,
		"appearance.colorMode":   true,
		"appearance.accentColor": true,
	}
	for _, field := range last.ChangedFields {
		delete(wantResetFields, field)
	}
	if len(wantResetFields) != 0 {
		t.Fatalf("missing reset changed paths %v in %+v", wantResetFields, last.ChangedFields)
	}
	eventsAfterReset := len(f.events.Events)

	// Idempotent reset does not increment version or write another audit/event,
	// even when supplied an older If-Match; If-Match remains mandatory.
	rec = f.request(http.MethodDelete, path, "owner", "", nil)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("idempotent reset missing If-Match status = %d body=%s", rec.Code, rec.Body.String())
	}
	for _, ifMatch := range []string{`"3"`, `"1"`} {
		rec = f.request(http.MethodDelete, path, "owner", "", map[string]string{"If-Match": ifMatch})
		if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"3"` {
			t.Fatalf("idempotent reset with If-Match %s status = %d etag=%q body=%s", ifMatch, rec.Code, rec.Header().Get("ETag"), rec.Body.String())
		}
		if rec.Header().Get("X-Rossete-Can-Update-Preferences") != "true" {
			t.Fatalf("idempotent reset can-update header = %q, want true", rec.Header().Get("X-Rossete-Can-Update-Preferences"))
		}
		if got := decodePreferences(t, rec); got.Version != 3 || !got.UpdatedAt.Equal(reset.UpdatedAt) {
			t.Fatalf("idempotent reset mutated preferences: %+v", got)
		}
	}
	if len(f.repo.AuditEntries()) != len(audits) || len(f.events.Events) != eventsAfterReset {
		t.Fatalf("idempotent reset wrote audit or event")
	}

	// Editor/viewer/outsider authorization for mutations.
	for _, role := range []string{"editor", "viewer"} {
		rec = f.request(http.MethodPatch, path, role, `{"ai":{"assistantEnabled":false}}`, map[string]string{"If-Match": `"3"`})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s patch status = %d body=%s", role, rec.Code, rec.Body.String())
		}
		rec = f.request(http.MethodDelete, path, role, "", map[string]string{"If-Match": `"3"`})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s reset status = %d body=%s", role, rec.Code, rec.Body.String())
		}
	}
	rec = f.request(http.MethodPatch, path, "outsider", `{"ai":{"assistantEnabled":false}}`, map[string]string{"If-Match": `"3"`})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("outsider patch status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, path, "admin", `{"ai":{"assistantEnabled":false}}`, map[string]string{"If-Match": `"3"`})
	if rec.Code != http.StatusOK {
		t.Fatalf("admin patch status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodDelete, path, "super", "", map[string]string{"If-Match": `"4"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"5"` {
		t.Fatalf("super reset status = %d etag=%q body=%s", rec.Code, rec.Header().Get("ETag"), rec.Body.String())
	}

	// Deleted Worlds reject all preference operations and retain values until restoration.
	rec = f.request(http.MethodPatch, path, "owner", `{"appearance":{"colorMode":"dark"}}`, map[string]string{"If-Match": `"5"`})
	if rec.Code != http.StatusOK {
		t.Fatalf("pre-delete patch status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+world.ID, "owner", "", map[string]string{"If-Match": `"6"`})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete world status = %d body=%s", rec.Code, rec.Body.String())
	}
	for _, role := range []string{"owner", "super"} {
		rec = f.request(http.MethodGet, path, role, "", nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s deleted get preferences status = %d body=%s", role, rec.Code, rec.Body.String())
		}
		rec = f.request(http.MethodPatch, path, role, `{"appearance":{"colorMode":"light"}}`, map[string]string{"If-Match": `"7"`})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s deleted patch preferences status = %d body=%s", role, rec.Code, rec.Body.String())
		}
		rec = f.request(http.MethodDelete, path, role, "", map[string]string{"If-Match": `"7"`})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s deleted reset preferences status = %d body=%s", role, rec.Code, rec.Body.String())
		}
	}
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+world.ID+"/restore", "owner", "", map[string]string{"If-Match": `"7"`})
	if rec.Code != http.StatusOK {
		t.Fatalf("restore status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, path, "owner", "", nil)
	retained := decodePreferences(t, rec)
	if retained.Version != 8 || retained.Appearance.ColorMode != "dark" {
		t.Fatalf("preferences not retained across deletion: %+v", retained)
	}
}

func TestPreferencesStorageRoundTrip(t *testing.T) {
	repo := NewMemoryRepository()
	now := time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC)
	world := World{
		ID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", OwnerAccountID: ownerID, Name: "Seeded",
		Theme: DefaultTheme(), Status: StatusActive, CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	repo.Seed(world)
	got, err := repo.Get(context.Background(), world.ID)
	if err != nil {
		t.Fatalf("get seeded world: %v", err)
	}
	if !preferencesInitialized(got.Preferences) || !preferencesEqual(got.Preferences, DefaultPreferences()) ||
		!got.PreferencesUpdatedAt.Equal(now) {
		t.Fatalf("seed did not initialize default preferences: %+v", got.Preferences)
	}
}

type failingPreferencesRepo struct {
	*MemoryRepository
	getErr    error
	updateErr error
}

func (r *failingPreferencesRepo) Get(ctx context.Context, id string) (World, error) {
	if r.getErr != nil {
		return World{}, r.getErr
	}
	return r.MemoryRepository.Get(ctx, id)
}

func (r *failingPreferencesRepo) Update(ctx context.Context, world World, expectedVersion int, audit AuditEntry) error {
	if r.updateErr != nil {
		return r.updateErr
	}
	return r.MemoryRepository.Update(ctx, world, expectedVersion, audit)
}

func TestHTTPWorldPreferencesMembershipStatesAndPlatformAdmin(t *testing.T) {
	f := newWorldFixture(t)
	world := f.createWorld("owner", `{"name":"Access Matrix"}`)
	path := "/api/v1/worlds/" + world.ID + "/preferences"

	// Deactivated actor cannot access preferences.
	f.auth.principals["token-inactive"] = accounts.Principal{
		AccountID: ownerID, PlatformRole: accounts.RoleUser, Status: accounts.StatusDeactivated,
	}
	rec := f.request(http.MethodGet, path, "token-inactive", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("inactive actor status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Invited and removed memberships do not grant access.
	for _, status := range []string{MembershipInvited, MembershipRemoved} {
		f.repo.SeedMembership(Membership{
			WorldID: world.ID, AccountID: viewerID, RoleID: RoleAdmin, Status: status,
		})
		rec = f.request(http.MethodGet, path, "viewer", "", nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s membership get status = %d body=%s", status, rec.Code, rec.Body.String())
		}
		rec = f.request(http.MethodPatch, path, "viewer", `{"ai":{"assistantEnabled":false}}`, map[string]string{"If-Match": `"1"`})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s membership patch status = %d body=%s", status, rec.Code, rec.Body.String())
		}
		rec = f.request(http.MethodDelete, path, "viewer", "", map[string]string{"If-Match": `"1"`})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s membership reset status = %d body=%s", status, rec.Code, rec.Body.String())
		}
	}

	// platform_admin follows ordinary World membership roles.
	f.repo.SeedMembership(Membership{
		WorldID: world.ID, AccountID: platformAdminID, RoleID: RoleViewer, Status: MembershipActive,
	})
	rec = f.request(http.MethodGet, path, "platform", "", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("X-Rossete-Can-Update-Preferences") != "false" {
		t.Fatalf("platform viewer get status = %d header=%q body=%s", rec.Code, rec.Header().Get("X-Rossete-Can-Update-Preferences"), rec.Body.String())
	}
	rec = f.request(http.MethodPatch, path, "platform", `{"ai":{"assistantEnabled":false}}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("platform viewer patch status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodDelete, path, "platform", "", map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("platform viewer reset status = %d body=%s", rec.Code, rec.Body.String())
	}

	f.repo.SeedMembership(Membership{
		WorldID: world.ID, AccountID: platformAdminID, RoleID: RoleAdmin, Status: MembershipActive,
	})
	rec = f.request(http.MethodGet, path, "platform", "", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("X-Rossete-Can-Update-Preferences") != "true" {
		t.Fatalf("platform admin get status = %d header=%q body=%s", rec.Code, rec.Header().Get("X-Rossete-Can-Update-Preferences"), rec.Body.String())
	}
	rec = f.request(http.MethodPatch, path, "platform", `{"ai":{"assistantEnabled":false}}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("platform admin patch status = %d etag=%q body=%s", rec.Code, rec.Header().Get("ETag"), rec.Body.String())
	}
}

func TestHTTPWorldPreferencesUnavailableAndVersionConflictRace(t *testing.T) {
	base := NewMemoryRepository()
	repo := &failingPreferencesRepo{MemoryRepository: base}
	events := &RecordingPublisher{}
	service := NewService(repo, events)
	auth := &fakeAuthenticator{principals: map[string]accounts.Principal{
		"token-owner": {AccountID: ownerID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive},
	}}
	handler := NewHandler(service, auth, log.New(io.Discard, "", 0))
	mux := http.NewServeMux()
	handler.Register(mux)
	root := httpapi.Correlation(httpapi.CORS([]string{"http://localhost:5173"})(mux))

	doReq := func(method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, reader)
		req.Header.Set("Authorization", "Bearer token-owner")
		req.Header.Set("Origin", "http://localhost:5173")
		if body != "" {
			req.Header.Set("Content-Type", "application/merge-patch+json")
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		root.ServeHTTP(rec, req)
		return rec
	}

	world, svcErr := service.Create(context.Background(), accounts.Principal{
		AccountID: ownerID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive,
	}, CreateRequest{Name: "Resilient"})
	if svcErr != nil {
		t.Fatalf("create world: %v", svcErr)
	}
	path := "/api/v1/worlds/" + world.ID + "/preferences"

	// CORS exposes the preference capability header.
	rec := doReq(http.MethodGet, path, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d body=%s", rec.Code, rec.Body.String())
	}
	if exposed := rec.Header().Get("Access-Control-Expose-Headers"); !strings.Contains(exposed, "X-Rossete-Can-Update-Preferences") {
		t.Fatalf("Access-Control-Expose-Headers = %q, missing X-Rossete-Can-Update-Preferences", exposed)
	}

	// Dependency failure on store returns 503 with Retry-After and emits no event/audit.
	auditsBefore := len(base.AuditEntries())
	eventsBefore := len(events.Events)
	repo.updateErr = errors.New("database unavailable")
	rec = doReq(http.MethodPatch, path, `{"ai":{"assistantEnabled":false}}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("update unavailable status = %d retry-after=%q body=%s", rec.Code, rec.Header().Get("Retry-After"), rec.Body.String())
	}
	if len(base.AuditEntries()) != auditsBefore || len(events.Events) != eventsBefore {
		t.Fatalf("failed update wrote audit or event")
	}

	// Optimistic concurrency conflict race returns 412 with latest ETag and emits no event/audit.
	repo.updateErr = ErrVersionConflict
	rec = doReq(http.MethodPatch, path, `{"ai":{"assistantEnabled":false}}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusPreconditionFailed || rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("update race status = %d etag=%q body=%s", rec.Code, rec.Header().Get("ETag"), rec.Body.String())
	}
	if len(base.AuditEntries()) != auditsBefore || len(events.Events) != eventsBefore {
		t.Fatalf("conflicted update wrote audit or event")
	}

	// Auth dependency failure returns 503.
	repo.updateErr = nil
	auth.err = errors.New("auth down")
	rec = doReq(http.MethodGet, path, "", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("auth unavailable status = %d body=%s", rec.Code, rec.Body.String())
	}
	auth.err = nil

	// Store read failure returns 503.
	repo.getErr = errors.New("db down")
	rec = doReq(http.MethodGet, path, "", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("read unavailable status = %d body=%s", rec.Code, rec.Body.String())
	}
	repo.getErr = nil

	// Reset race after mutating preferences returns 412 with latest ETag.
	rec = doReq(http.MethodPatch, path, `{"ai":{"assistantEnabled":false}}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("setup patch status = %d etag=%q body=%s", rec.Code, rec.Header().Get("ETag"), rec.Body.String())
	}
	repo.updateErr = ErrVersionConflict
	rec = doReq(http.MethodDelete, path, "", map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusPreconditionFailed || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("reset race status = %d etag=%q body=%s", rec.Code, rec.Header().Get("ETag"), rec.Body.String())
	}
}
