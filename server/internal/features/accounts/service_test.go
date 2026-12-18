package accounts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

var fastTestHasher = PBKDF2Hasher{Iterations: 1000}

type testEnv struct {
	repo     *MemoryRepository
	service  *Service
	events   *RecordingPublisher
	sessions *MemorySessionStore
	auth     *AuthManager
	clock    time.Time
	seq      int
}

func newTestEnv() *testEnv {
	env := &testEnv{
		repo:   NewMemoryRepository(),
		events: &RecordingPublisher{},
		clock:  time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC),
	}
	env.service = NewService(env.repo, env.events, nil)
	env.service.hasher = fastTestHasher
	env.service.now = func() time.Time { return env.clock }
	env.service.newID = func() string {
		env.seq++
		return fmt.Sprintf("00000000-0000-4000-8000-%012d", env.seq)
	}
	env.sessions = NewMemorySessionStore()
	env.auth = NewAuthManager(env.repo, env.sessions, "test-secret")
	env.auth.hasher = fastTestHasher
	env.auth.now = func() time.Time { return env.clock }
	env.service.SetSessionRevoker(env.auth)
	return env
}

func adminActor() Principal {
	return Principal{AccountID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", PlatformRole: RolePlatformAdmin, Status: StatusActive}
}

func userActor() Principal {
	return Principal{AccountID: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", PlatformRole: RoleUser, Status: StatusActive}
}

func (e *testEnv) createAccount(t *testing.T, req CreateRequest) Account {
	t.Helper()
	if req.Email == "" {
		req.Email = fmt.Sprintf("user%d@example.com", e.seq+1)
	}
	if req.DisplayName == "" {
		req.DisplayName = "Test User"
	}
	if req.InitialPassword == "" {
		req.InitialPassword = "initial-password-123"
	}
	account, svcErr := e.service.Create(context.Background(), adminActor(), req)
	if svcErr != nil {
		t.Fatalf("create account: %v", svcErr)
	}
	return account
}

type failingRepository struct {
	Repository
	createErr error
	updateErr error
	listErr   error
	getErr    error
}

func (f *failingRepository) Create(ctx context.Context, account Account, audit AuditEntry) error {
	if f.createErr != nil {
		return f.createErr
	}
	return f.Repository.Create(ctx, account, audit)
}

func (f *failingRepository) CreateWithCredential(ctx context.Context, account Account, credential Credential, audit AuditEntry) error {
	if f.createErr != nil {
		return f.createErr
	}
	return f.Repository.CreateWithCredential(ctx, account, credential, audit)
}

func (f *failingRepository) Update(ctx context.Context, account Account, expectedVersion int, audit AuditEntry) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	return f.Repository.Update(ctx, account, expectedVersion, audit)
}

func (f *failingRepository) List(ctx context.Context, filter ListFilter) ([]Account, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.Repository.List(ctx, filter)
}

func (f *failingRepository) Get(ctx context.Context, id string) (Account, error) {
	if f.getErr != nil {
		return Account{}, f.getErr
	}
	return f.Repository.Get(ctx, id)
}

type fakeWorlds struct {
	allowed map[string]string // worldID -> actorID
	worlds  map[string]bool   // known worlds without membership
	err     error
}

func (f *fakeWorlds) WorldExists(_ context.Context, worldID string) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	if f.allowed[worldID] != "" || f.worlds[worldID] {
		return true, nil
	}
	return false, nil
}

func (f *fakeWorlds) CanAccessWorld(_ context.Context, actorID, worldID string) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	return f.allowed[worldID] == actorID, nil
}

func TestCreateAccountDefaultsAndNormalizes(t *testing.T) {
	env := newTestEnv()
	avatar := " https://cdn.example.com/avatar.png "
	account, svcErr := env.service.Create(context.Background(), adminActor(), CreateRequest{
		Email:           "  New.User@Example.COM ",
		DisplayName:     "  New User  ",
		AvatarURL:       &avatar,
		InitialPassword: "initial-password-123",
	})
	if svcErr != nil {
		t.Fatalf("unexpected error: %v", svcErr)
	}
	if account.Email != "new.user@example.com" {
		t.Fatalf("email = %q", account.Email)
	}
	if account.DisplayName != "New User" {
		t.Fatalf("displayName = %q", account.DisplayName)
	}
	if account.Status != StatusPending {
		t.Fatalf("status = %q, want pending", account.Status)
	}
	if account.PlatformRole != RoleUser {
		t.Fatalf("platformRole = %q, want user", account.PlatformRole)
	}
	if account.Version != 1 {
		t.Fatalf("version = %d, want 1", account.Version)
	}
	if account.AvatarURL == nil || *account.AvatarURL != "https://cdn.example.com/avatar.png" {
		t.Fatalf("avatarUrl = %v", account.AvatarURL)
	}
	if account.DeactivatedAt != nil {
		t.Fatalf("deactivatedAt = %v, want nil", account.DeactivatedAt)
	}
	if !account.CreatedAt.Equal(env.clock) || !account.UpdatedAt.Equal(env.clock) {
		t.Fatalf("timestamps not set from clock: %v %v", account.CreatedAt, account.UpdatedAt)
	}

	audits := env.repo.AuditEntries()
	if len(audits) != 1 {
		t.Fatalf("audit entries = %d, want 1", len(audits))
	}
	if audits[0].Action != EventAccountCreated || audits[0].ActorID != adminActor().AccountID || audits[0].AccountID != account.ID {
		t.Fatalf("unexpected audit entry: %+v", audits[0])
	}
	if len(env.events.Events) != 1 || env.events.Events[0].Type != EventAccountCreated {
		t.Fatalf("unexpected events: %+v", env.events.Events)
	}
	if len(env.events.Events[0].ChangedFields) == 0 {
		t.Fatalf("expected changed fields in event")
	}
}

func TestCreateValidationAndDuplicateEmail(t *testing.T) {
	env := newTestEnv()
	_, svcErr := env.service.Create(context.Background(), adminActor(), CreateRequest{
		Email:           "not-an-email",
		DisplayName:     strings.Repeat("x", 101),
		AvatarURL:       strPtr("ftp://example.com/a.png"),
		InitialPassword: "short",
		PlatformRole:    "superuser",
		Status:          StatusDeactivated,
	})
	if svcErr == nil {
		t.Fatal("expected validation error")
	}
	if svcErr.Status != http.StatusBadRequest || svcErr.Code != "validation_error" {
		t.Fatalf("unexpected error: %+v", svcErr)
	}
	fields := map[string]bool{}
	for _, field := range svcErr.FieldErrors {
		fields[field.Field] = true
	}
	for _, expected := range []string{"email", "displayName", "avatarUrl", "initialPassword", "platformRole", "status"} {
		if !fields[expected] {
			t.Errorf("missing field error for %s", expected)
		}
	}

	env.createAccount(t, CreateRequest{Email: "dupe@example.com"})
	_, svcErr = env.service.Create(context.Background(), adminActor(), CreateRequest{
		Email:           "  DUPE@example.com ",
		DisplayName:     "Duplicate",
		InitialPassword: "initial-password-123",
	})
	if svcErr == nil || svcErr.Status != http.StatusConflict || svcErr.Code != "duplicate_email" {
		t.Fatalf("expected duplicate conflict, got %+v", svcErr)
	}
	if len(svcErr.FieldErrors) != 1 || svcErr.FieldErrors[0].Field != "email" {
		t.Fatalf("expected email field error, got %+v", svcErr.FieldErrors)
	}

	active := env.createAccount(t, CreateRequest{
		Email:        "active@example.com",
		DisplayName:  "Active Admin",
		Status:       StatusActive,
		PlatformRole: RolePlatformAdmin,
	})
	if active.Status != StatusActive || active.PlatformRole != RolePlatformAdmin {
		t.Fatalf("explicit create fields not honored: %+v", active)
	}
}

func TestUpdateOptimisticConcurrencyAndAudit(t *testing.T) {
	env := newTestEnv()
	created := env.createAccount(t, CreateRequest{Email: "edit@example.com", DisplayName: "Original"})
	env.clock = env.clock.Add(time.Minute)

	name := "Updated Name"
	updated, svcErr := env.service.Update(context.Background(), adminActor(), created.ID, UpdateRequest{
		DisplayName: &name,
	}, `"1"`)
	if svcErr != nil {
		t.Fatalf("update failed: %v", svcErr)
	}
	if updated.DisplayName != "Updated Name" || updated.Version != 2 {
		t.Fatalf("unexpected updated account: %+v", updated)
	}
	if !updated.UpdatedAt.Equal(env.clock) {
		t.Fatalf("updatedAt not advanced")
	}

	_, svcErr = env.service.Update(context.Background(), adminActor(), created.ID, UpdateRequest{
		DisplayName: &name,
	}, `"1"`)
	if svcErr == nil || svcErr.Status != http.StatusConflict || svcErr.Code != "stale_version" {
		t.Fatalf("expected stale version conflict, got %+v", svcErr)
	}

	// Clearing avatarUrl via explicit null.
	updated, svcErr = env.service.Update(context.Background(), adminActor(), created.ID, UpdateRequest{
		AvatarURLSet: true,
		AvatarURL:    nil,
	}, `W/"2"`)
	if svcErr != nil || updated.Version != 2 {
		// No actual field change: no version bump, still succeeds.
		t.Fatalf("no-op update should succeed without version bump: %+v %v", updated, svcErr)
	}

	avatar := "https://cdn.example.com/a.png"
	updated, svcErr = env.service.Update(context.Background(), adminActor(), created.ID, UpdateRequest{
		AvatarURLSet: true,
		AvatarURL:    &avatar,
	}, `"2"`)
	if svcErr != nil || updated.Version != 3 || updated.AvatarURL == nil {
		t.Fatalf("avatar update failed: %+v %v", updated, svcErr)
	}

	updated, svcErr = env.service.Update(context.Background(), adminActor(), created.ID, UpdateRequest{
		AvatarURLSet: true,
		AvatarURL:    nil,
	}, `"3"`)
	if svcErr != nil || updated.Version != 4 || updated.AvatarURL != nil {
		t.Fatalf("avatar clear failed: %+v %v", updated, svcErr)
	}

	_, svcErr = env.service.Update(context.Background(), adminActor(), created.ID, UpdateRequest{}, `"4"`)
	if svcErr == nil || svcErr.Status != http.StatusBadRequest {
		t.Fatalf("empty patch should be rejected, got %+v", svcErr)
	}

	_, svcErr = env.service.Update(context.Background(), adminActor(), created.ID, UpdateRequest{}, "not-a-version")
	if svcErr == nil || svcErr.Code != "invalid_if_match" {
		t.Fatalf("invalid If-Match should be rejected, got %+v", svcErr)
	}

	audits := env.repo.AuditEntries()
	if len(audits) != 4 { // create + name + avatar set + avatar clear
		t.Fatalf("audit count = %d, want 4", len(audits))
	}
	if audits[len(audits)-1].Action != EventAccountUpdated {
		t.Fatalf("last audit action = %q", audits[len(audits)-1].Action)
	}
	if len(env.events.Events) != 4 {
		t.Fatalf("event count = %d, want 4", len(env.events.Events))
	}
}

func TestUpdateValidation(t *testing.T) {
	env := newTestEnv()
	created := env.createAccount(t, CreateRequest{Email: "validate@example.com"})
	empty := "   "
	badAvatar := "javascript:alert(1)"
	badRole := PlatformRole("owner")
	_, svcErr := env.service.Update(context.Background(), adminActor(), created.ID, UpdateRequest{
		DisplayName:  &empty,
		AvatarURLSet: true,
		AvatarURL:    &badAvatar,
		PlatformRole: &badRole,
	}, "")
	if svcErr == nil || svcErr.Status != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %+v", svcErr)
	}
	if len(svcErr.FieldErrors) != 3 {
		t.Fatalf("field errors = %+v", svcErr.FieldErrors)
	}
}

func TestLastActiveAdministratorProtection(t *testing.T) {
	env := newTestEnv()
	lastAdmin := env.createAccount(t, CreateRequest{
		Email:        "admin@example.com",
		DisplayName:  "Last Admin",
		Status:       StatusActive,
		PlatformRole: RolePlatformAdmin,
	})

	demote := RoleUser
	_, svcErr := env.service.Update(context.Background(), adminActor(), lastAdmin.ID, UpdateRequest{PlatformRole: &demote}, "")
	if svcErr == nil || svcErr.Status != http.StatusConflict || svcErr.Code != "last_admin" {
		t.Fatalf("expected last_admin conflict on demote, got %+v", svcErr)
	}
	svcErr = env.service.Deactivate(context.Background(), adminActor(), lastAdmin.ID, DeactivateRequest{})
	if svcErr == nil || svcErr.Status != http.StatusConflict || svcErr.Code != "last_admin" {
		t.Fatalf("expected last_admin conflict on deactivate, got %+v", svcErr)
	}

	// A pending admin does not count as active.
	env.createAccount(t, CreateRequest{
		Email:        "pending-admin@example.com",
		DisplayName:  "Pending Admin",
		Status:       StatusPending,
		PlatformRole: RolePlatformAdmin,
	})
	svcErr = env.service.Deactivate(context.Background(), adminActor(), lastAdmin.ID, DeactivateRequest{})
	if svcErr == nil || svcErr.Code != "last_admin" {
		t.Fatalf("pending admin must not satisfy active admin requirement, got %+v", svcErr)
	}

	// Adding a second active admin permits demotion of the first.
	second := env.createAccount(t, CreateRequest{
		Email:        "admin2@example.com",
		DisplayName:  "Second Admin",
		Status:       StatusActive,
		PlatformRole: RolePlatformAdmin,
	})
	_, svcErr = env.service.Update(context.Background(), Principal{AccountID: second.ID, PlatformRole: RolePlatformAdmin, Status: StatusActive}, lastAdmin.ID, UpdateRequest{PlatformRole: &demote}, "")
	if svcErr != nil {
		t.Fatalf("demote with another active admin failed: %v", svcErr)
	}
}

func TestDeactivateIdempotentAndReactivation(t *testing.T) {
	env := newTestEnv()
	created := env.createAccount(t, CreateRequest{
		Email:        "remove@example.com",
		DisplayName:  "Remove Me",
		Status:       StatusActive,
		PlatformRole: RolePlatformAdmin,
	})
	other := env.createAccount(t, CreateRequest{
		Email:        "other-admin@example.com",
		DisplayName:  "Other Admin",
		Status:       StatusActive,
		PlatformRole: RolePlatformAdmin,
	})
	_ = other

	svcErr := env.service.Deactivate(context.Background(), adminActor(), created.ID, DeactivateRequest{Reason: "Offboarded"})
	if svcErr != nil {
		t.Fatalf("deactivate failed: %v", svcErr)
	}
	stored, err := env.repo.Get(context.Background(), created.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if stored.Status != StatusDeactivated || stored.DeactivatedAt == nil || stored.Version != 2 {
		t.Fatalf("unexpected deactivated account: %+v", stored)
	}
	if stored.PlatformRole != RolePlatformAdmin {
		t.Fatalf("deactivation should preserve platform role for audit/history")
	}

	auditCount := len(env.repo.AuditEntries())
	eventCount := len(env.events.Events)
	if svcErr := env.service.Deactivate(context.Background(), adminActor(), created.ID, DeactivateRequest{}); svcErr != nil {
		t.Fatalf("repeated deactivate should be idempotent: %v", svcErr)
	}
	if len(env.repo.AuditEntries()) != auditCount || len(env.events.Events) != eventCount {
		t.Fatalf("idempotent deactivate must not add audit/event")
	}

	reactivated, svcErr := env.service.Reactivate(context.Background(), adminActor(), created.ID, "")
	if svcErr != nil {
		t.Fatalf("reactivate failed: %v", svcErr)
	}
	if reactivated.Status != StatusActive || reactivated.DeactivatedAt != nil || reactivated.Version != 3 {
		t.Fatalf("unexpected reactivated account: %+v", reactivated)
	}
	if reactivated.PlatformRole != RolePlatformAdmin {
		t.Fatalf("reactivation must not silently alter platform role")
	}
	if _, svcErr := env.service.Reactivate(context.Background(), adminActor(), created.ID, ""); svcErr == nil || svcErr.Code != "invalid_state" {
		t.Fatalf("expected invalid_state on active account, got %+v", svcErr)
	}
}

func TestActivatePendingAccount(t *testing.T) {
	env := newTestEnv()
	pending := env.createAccount(t, CreateRequest{
		Email:        "pending@example.com",
		DisplayName:  "Pending User",
		Status:       StatusPending,
		PlatformRole: RoleUser,
	})

	activated, svcErr := env.service.Activate(context.Background(), adminActor(), pending.ID, "")
	if svcErr != nil {
		t.Fatalf("activate failed: %v", svcErr)
	}
	if activated.Status != StatusActive || activated.Version != 2 || activated.DeactivatedAt != nil {
		t.Fatalf("unexpected activated account: %+v", activated)
	}
	if activated.PlatformRole != RoleUser {
		t.Fatalf("activation must not change platform role")
	}
	audits := env.repo.AuditEntries()
	if len(audits) != 2 || audits[1].Action != EventAccountActivated ||
		len(audits[1].ChangedFields) != 1 || audits[1].ChangedFields[0] != "status" {
		t.Fatalf("activation audit missing or incorrect: %+v", audits)
	}
	if len(env.events.Events) != 2 || env.events.Events[1].Type != EventAccountActivated {
		t.Fatalf("activation event missing: %+v", env.events.Events)
	}

	if _, svcErr := env.service.Activate(context.Background(), adminActor(), pending.ID, ""); svcErr == nil || svcErr.Code != "invalid_state" {
		t.Fatalf("expected invalid_state on active account, got %+v", svcErr)
	}
}

func TestListFiltersAndPagination(t *testing.T) {
	env := newTestEnv()
	var created []Account
	for i := 0; i < 5; i++ {
		env.clock = env.clock.Add(time.Minute)
		created = append(created, env.createAccount(t, CreateRequest{
			Email:        fmt.Sprintf("creator%d@example.com", i),
			DisplayName:  fmt.Sprintf("Creator %d", i),
			Status:       StatusActive,
			PlatformRole: RoleUser,
		}))
	}
	env.clock = env.clock.Add(time.Minute)
	admin := env.createAccount(t, CreateRequest{
		Email:        "admin-list@example.com",
		DisplayName:  "Admin List",
		Status:       StatusPending,
		PlatformRole: RolePlatformAdmin,
	})

	page, svcErr := env.service.List(context.Background(), adminActor(), ListRequest{Limit: 2})
	if svcErr != nil {
		t.Fatalf("list failed: %v", svcErr)
	}
	if len(page.Items) != 2 || page.NextCursor == nil {
		t.Fatalf("expected 2 items and next cursor, got %d cursor=%v", len(page.Items), page.NextCursor)
	}
	// Newest first: admin then creator4.
	if page.Items[0].ID != admin.ID || page.Items[1].ID != created[4].ID {
		t.Fatalf("unexpected order: %s, %s", page.Items[0].Email, page.Items[1].Email)
	}

	seen := map[string]bool{}
	cursor := ""
	total := 0
	for {
		p, err := env.service.List(context.Background(), adminActor(), ListRequest{Limit: 2, Cursor: cursor})
		if err != nil {
			t.Fatalf("page list failed: %v", err)
		}
		for _, item := range p.Items {
			if seen[item.ID] {
				t.Fatalf("duplicate item across pages: %s", item.ID)
			}
			seen[item.ID] = true
			total++
		}
		if p.NextCursor == nil {
			break
		}
		cursor = *p.NextCursor
	}
	if total != 6 {
		t.Fatalf("total paginated items = %d, want 6", total)
	}

	status := StatusPending
	filtered, svcErr := env.service.List(context.Background(), adminActor(), ListRequest{Status: &status})
	if svcErr != nil || len(filtered.Items) != 1 || filtered.Items[0].ID != admin.ID {
		t.Fatalf("status filter failed: %+v %v", filtered, svcErr)
	}
	role := RolePlatformAdmin
	byRole, svcErr := env.service.List(context.Background(), adminActor(), ListRequest{PlatformRole: &role})
	if svcErr != nil || len(byRole.Items) != 1 {
		t.Fatalf("role filter failed: %+v %v", byRole, svcErr)
	}
	search, svcErr := env.service.List(context.Background(), adminActor(), ListRequest{Query: "CREATOR3"})
	if svcErr != nil || len(search.Items) != 1 || !strings.Contains(search.Items[0].Email, "creator3") {
		t.Fatalf("query filter failed: %+v %v", search, svcErr)
	}

	if _, svcErr := env.service.List(context.Background(), adminActor(), ListRequest{Cursor: "bad"}); svcErr == nil || svcErr.Code != "invalid_cursor" {
		t.Fatalf("expected invalid cursor, got %+v", svcErr)
	}
	badStatus := AccountStatus("unknown")
	if _, svcErr := env.service.List(context.Background(), adminActor(), ListRequest{Status: &badStatus}); svcErr == nil || svcErr.Status != http.StatusBadRequest {
		t.Fatalf("expected invalid status 400, got %+v", svcErr)
	}
	if _, svcErr := env.service.List(context.Background(), adminActor(), ListRequest{Limit: 101}); svcErr == nil || svcErr.Status != http.StatusBadRequest {
		t.Fatalf("expected invalid limit 400, got %+v", svcErr)
	}
}

func TestWorldContextValidation(t *testing.T) {
	env := newTestEnv()
	actor := adminActor()
	world := "44444444-4444-4444-8444-444444444444"
	env.service.worlds = &fakeWorlds{allowed: map[string]string{world: actor.AccountID}}
	env.createAccount(t, CreateRequest{Email: "world@example.com"})

	if _, svcErr := env.service.List(context.Background(), actor, ListRequest{WorldID: "not-a-uuid"}); svcErr == nil || svcErr.Status != http.StatusBadRequest {
		t.Fatalf("malformed world should be 400, got %+v", svcErr)
	}
	if _, svcErr := env.service.List(context.Background(), actor, ListRequest{WorldID: "55555555-5555-4555-8555-555555555555"}); svcErr == nil || svcErr.Status != http.StatusNotFound {
		t.Fatalf("invisible world should be 404, got %+v", svcErr)
	}
	if _, svcErr := env.service.List(context.Background(), actor, ListRequest{WorldID: world}); svcErr != nil {
		t.Fatalf("visible world should succeed: %v", svcErr)
	}

	env.service.worlds = &fakeWorlds{err: errors.New("dependency down")}
	if _, svcErr := env.service.List(context.Background(), actor, ListRequest{WorldID: world}); svcErr == nil || svcErr.Status != http.StatusServiceUnavailable {
		t.Fatalf("world dependency failure should be 503, got %+v", svcErr)
	}
}

func TestServiceAuthorization(t *testing.T) {
	env := newTestEnv()
	if _, svcErr := env.service.Create(context.Background(), Principal{}, CreateRequest{Email: "a@example.com", DisplayName: "A", InitialPassword: "initial-password-123"}); svcErr == nil || svcErr.Status != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated actor, got %+v", svcErr)
	}
	if _, svcErr := env.service.List(context.Background(), userActor(), ListRequest{}); svcErr == nil || svcErr.Status != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin, got %+v", svcErr)
	}
	inactive := adminActor()
	inactive.Status = StatusDeactivated
	if _, svcErr := env.service.List(context.Background(), inactive, ListRequest{}); svcErr == nil || svcErr.Status != http.StatusUnauthorized {
		t.Fatalf("expected 401 for inactive actor, got %+v", svcErr)
	}
}

func TestEventsNotPublishedWhenRepositoryFails(t *testing.T) {
	base := NewMemoryRepository()
	failing := &failingRepository{Repository: base, createErr: ErrUnavailable}
	env := newTestEnv()
	service := NewService(failing, env.events, nil)
	service.now = env.service.now
	service.newID = env.service.newID

	_, svcErr := service.Create(context.Background(), adminActor(), CreateRequest{Email: "fail@example.com", DisplayName: "Fail", InitialPassword: "initial-password-123"})
	if svcErr == nil || svcErr.Status != http.StatusServiceUnavailable || svcErr.RetryAfterSeconds == nil {
		t.Fatalf("expected 503 with retry guidance, got %+v", svcErr)
	}
	if len(env.events.Events) != 0 {
		t.Fatalf("events published despite failed commit: %+v", env.events.Events)
	}
}

func TestAccessTokenLifecycle(t *testing.T) {
	env := newTestEnv()
	const email = "token@example.com"
	const password = "initial-password-123"
	created := env.createAccount(t, CreateRequest{
		Email:        email,
		DisplayName:  "Token User",
		Status:       StatusActive,
		PlatformRole: RolePlatformAdmin,
	})
	login, svcErr := env.auth.Login(context.Background(), LoginRequest{Email: email, Password: password})
	if svcErr != nil {
		t.Fatalf("login failed: %v", svcErr)
	}

	principal, err := env.auth.Authenticate(context.Background(), login.AccessToken)
	if err != nil || principal.PlatformRole != RolePlatformAdmin || principal.Status != StatusActive {
		t.Fatalf("unexpected principal: %+v err=%v", principal, err)
	}
	if _, err := env.auth.Authenticate(context.Background(), "wrong"); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("expected unauthenticated for unknown token, got %v", err)
	}

	second := env.createAccount(t, CreateRequest{
		Email:        "token2@example.com",
		DisplayName:  "Second Admin",
		Status:       StatusActive,
		PlatformRole: RolePlatformAdmin,
	})
	_ = second

	// Role changes are reflected on the next request.
	demote := RoleUser
	if _, svcErr := env.service.Update(context.Background(), adminActor(), created.ID, UpdateRequest{PlatformRole: &demote}, ""); svcErr != nil {
		t.Fatalf("demote failed: %v", svcErr)
	}
	principal, err = env.auth.Authenticate(context.Background(), login.AccessToken)
	if err != nil || principal.PlatformRole != RoleUser {
		t.Fatalf("role was not resolved from current account: %+v %v", principal, err)
	}

	// Deactivation blocks authentication and permanently revokes existing
	// sessions; reactivation does not restore them.
	if svcErr := env.service.Deactivate(context.Background(), adminActor(), created.ID, DeactivateRequest{}); svcErr != nil {
		t.Fatalf("deactivate failed: %v", svcErr)
	}
	if _, err := env.auth.Authenticate(context.Background(), login.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("deactivated account authenticated: %v", err)
	}
	if _, svcErr := env.service.Reactivate(context.Background(), adminActor(), created.ID, ""); svcErr != nil {
		t.Fatalf("reactivate failed: %v", svcErr)
	}
	if _, err := env.auth.Authenticate(context.Background(), login.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("revoked session was restored after reactivation: %v", err)
	}
	freshLogin, svcErr := env.auth.Login(context.Background(), LoginRequest{Email: email, Password: password})
	if svcErr != nil {
		t.Fatalf("fresh login after reactivation failed: %v", svcErr)
	}
	if _, err := env.auth.Authenticate(context.Background(), freshLogin.AccessToken); err != nil {
		t.Fatalf("fresh access token failed: %v", err)
	}
}

func strPtr(s string) *string { return &s }

// Ensure event JSON never leaks authentication secrets.
func TestEventJSONContainsNoSecrets(t *testing.T) {
	event := Event{Type: EventAccountCreated, AccountID: "id", Version: 1}
	data, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(data)), "password") || strings.Contains(strings.ToLower(string(data)), "token") {
		t.Fatalf("unexpected sensitive field in event: %s", data)
	}
}
