package accounts

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestBootstrapSuperAdminRequiresCompleteCredentials(t *testing.T) {
	ctx := context.Background()
	repo := NewMemoryRepository()

	if _, _, err := BootstrapSuperAdmin(ctx, repo, fastTestHasher, "", ""); err == nil {
		t.Fatal("expected error when no super_admin exists and credentials are missing")
	}
	if _, _, err := BootstrapSuperAdmin(ctx, repo, fastTestHasher, "root@example.com", ""); err == nil {
		t.Fatal("expected error when password is missing")
	}
	if _, _, err := BootstrapSuperAdmin(ctx, repo, fastTestHasher, "", "super-secret-123"); err == nil {
		t.Fatal("expected error when username is missing")
	}
	if _, _, err := BootstrapSuperAdmin(ctx, repo, fastTestHasher, "not-an-email", "super-secret-123"); err == nil {
		t.Fatal("expected error for invalid username email")
	}
	if _, _, err := BootstrapSuperAdmin(ctx, repo, fastTestHasher, "root@example.com", "short"); err == nil {
		t.Fatal("expected error for invalid bootstrap password")
	}
	if len(repo.accounts) != 0 {
		t.Fatalf("failed bootstrap created accounts: %+v", repo.accounts)
	}
}

func TestBootstrapSuperAdminCreatesOnceAndNeverResets(t *testing.T) {
	ctx := context.Background()
	repo := NewMemoryRepository()
	const originalPassword = "super-secret-123"
	const otherPassword = "different-secret-456"

	account, created, err := BootstrapSuperAdmin(ctx, repo, fastTestHasher, "  ROOT@Example.com ", originalPassword)
	if err != nil {
		t.Fatalf("bootstrap failed: %v", err)
	}
	if !created {
		t.Fatal("expected bootstrap to create the initial super-admin")
	}
	if account.Email != "root@example.com" || account.PlatformRole != RoleSuperAdmin ||
		account.Status != StatusActive || account.DisplayName == "" || account.Version != 1 {
		t.Fatalf("unexpected bootstrap account: %+v", account)
	}
	if account.DeactivatedAt != nil {
		t.Fatalf("bootstrap account deactivatedAt = %v", account.DeactivatedAt)
	}

	credential, err := repo.GetCredential(ctx, account.ID)
	if err != nil {
		t.Fatalf("get bootstrap credential: %v", err)
	}
	if credential.PasswordHash == originalPassword || !strings.HasPrefix(credential.PasswordHash, "$pbkdf2-sha256$") {
		t.Fatalf("bootstrap password was not hashed: %q", credential.PasswordHash)
	}
	if credential.PasswordChangedAt == nil || credential.FailedLoginCount != 0 || credential.LockedUntil != nil {
		t.Fatalf("unexpected bootstrap credential state: %+v", credential)
	}
	verified, err := fastTestHasher.Verify(originalPassword, credential.PasswordHash)
	if err != nil || !verified {
		t.Fatalf("bootstrap password does not verify against stored hash: verified=%v err=%v", verified, err)
	}

	// A restart with different environment values must not reset the persisted
	// account, role, status, or credential.
	second, created, err := BootstrapSuperAdmin(ctx, repo, fastTestHasher, "other@example.com", otherPassword)
	if err != nil || created {
		t.Fatalf("second bootstrap created=%v err=%v", created, err)
	}
	if second.ID != "" {
		t.Fatalf("second bootstrap returned an account: %+v", second)
	}
	stored, err := repo.Get(ctx, account.ID)
	if err != nil || stored.Email != "root@example.com" || stored.PlatformRole != RoleSuperAdmin {
		t.Fatalf("stored super-admin changed: %+v err=%v", stored, err)
	}
	unchanged, err := repo.GetCredential(ctx, account.ID)
	if err != nil || unchanged.PasswordHash != credential.PasswordHash || unchanged.PasswordChangedAt == nil ||
		!unchanged.PasswordChangedAt.Equal(*credential.PasswordChangedAt) {
		t.Fatalf("stored credential changed across restart: %+v err=%v", unchanged, err)
	}
	if len(repo.accounts) != 1 {
		t.Fatalf("bootstrap created additional accounts: %d", len(repo.accounts))
	}

	// Missing environment configuration is allowed once a super-admin exists.
	if _, created, err := BootstrapSuperAdmin(ctx, repo, fastTestHasher, "", ""); err != nil || created {
		t.Fatalf("bootstrap with existing super-admin and no env: created=%v err=%v", created, err)
	}

	auth := NewAuthManager(repo, NewMemorySessionStore(), "test-secret")
	auth.hasher = fastTestHasher
	login, svcErr := auth.Login(ctx, LoginRequest{Email: "root@example.com", Password: originalPassword})
	if svcErr != nil || login.Account.PlatformRole != RoleSuperAdmin {
		t.Fatalf("bootstrap account login failed: %+v %v", login, svcErr)
	}
	if _, svcErr := auth.Login(ctx, LoginRequest{Email: "root@example.com", Password: otherPassword}); svcErr == nil || svcErr.Code != "invalid_credentials" {
		t.Fatalf("reset environment password must not authenticate: %+v", svcErr)
	}
}

func TestBootstrapSuperAdminDoesNotRecreateDeactivatedSuperAdmin(t *testing.T) {
	ctx := context.Background()
	repo := NewMemoryRepository()
	account, created, err := BootstrapSuperAdmin(ctx, repo, fastTestHasher, "root@example.com", "super-secret-123")
	if err != nil || !created {
		t.Fatalf("bootstrap failed: created=%v err=%v", created, err)
	}

	now := time.Now().UTC()
	deactivated := cloneAccount(account)
	deactivated.Status = StatusDeactivated
	deactivated.DeactivatedAt = &now
	deactivated.UpdatedAt = now
	deactivated.Version = 2
	audit := AuditEntry{
		ID:            newUUID(),
		ActorID:       account.ID,
		AccountID:     account.ID,
		Action:        EventAccountDeactivated,
		ChangedFields: []string{"status", "deactivatedAt"},
		OccurredAt:    now,
	}
	if err := repo.Update(ctx, deactivated, account.Version, audit); err != nil {
		t.Fatalf("deactivate persist failed: %v", err)
	}

	if _, created, err := BootstrapSuperAdmin(ctx, repo, fastTestHasher, "root@example.com", "super-secret-123"); err != nil || created {
		t.Fatalf("bootstrap recreated deactivated super-admin: created=%v err=%v", created, err)
	}
	if len(repo.accounts) != 1 {
		t.Fatalf("bootstrap created another account after deactivation: %d", len(repo.accounts))
	}
}

func TestBootstrapSuperAdminRejectsEmailUsedByAnotherAccount(t *testing.T) {
	ctx := context.Background()
	repo := NewMemoryRepository()
	repo.Seed(Account{
		ID:           "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
		Email:        "root@example.com",
		DisplayName:  "Existing User",
		Status:       StatusActive,
		PlatformRole: RoleUser,
		CreatedAt:    time.Now().UTC(),
		UpdatedAt:    time.Now().UTC(),
		Version:      1,
	})
	if _, created, err := BootstrapSuperAdmin(ctx, repo, fastTestHasher, "root@example.com", "super-secret-123"); err == nil || created {
		t.Fatalf("expected bootstrap failure for conflicting email: created=%v err=%v", created, err)
	}
}
