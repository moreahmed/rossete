package accounts

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// BootstrapSuperAdmin provisions the initial super_admin account from
// deployment configuration. It is idempotent: when any super_admin account
// already exists it does nothing and never resets the persisted password,
// role, or status. The deployment variables are only used for initial
// provisioning, never as a second authentication path.
func BootstrapSuperAdmin(ctx context.Context, repo Repository, hasher PasswordHasher, username, password string) (Account, bool, error) {
	if repo == nil {
		return Account{}, false, errors.New("super-admin bootstrap requires a repository")
	}
	if hasher == nil {
		hasher = PBKDF2Hasher{}
	}

	exists, err := repo.HasSuperAdmin(ctx)
	if err != nil {
		return Account{}, false, fmt.Errorf("check existing super-admin accounts: %w", err)
	}

	username = normalizeEmail(username)
	if username == "" || password == "" {
		if exists {
			return Account{}, false, nil
		}
		return Account{}, false, errors.New("super-admin bootstrap requires both ROSSETE_SUPERADMIN_USERNAME and ROSSETE_SUPERADMIN_PASSWORD when no super_admin account exists")
	}
	if msg := validateEmail(username); msg != "" {
		return Account{}, false, fmt.Errorf("ROSSETE_SUPERADMIN_USERNAME must be a valid email address: %s", msg)
	}
	if msg := validatePassword(password); msg != "" {
		return Account{}, false, fmt.Errorf("ROSSETE_SUPERADMIN_PASSWORD is invalid: %s", msg)
	}
	if exists {
		return Account{}, false, nil
	}

	passwordHash, err := hasher.Hash(password)
	if err != nil {
		return Account{}, false, fmt.Errorf("hash super-admin password: %w", err)
	}

	now := time.Now().UTC()
	changedAt := now
	account := Account{
		ID:           newUUID(),
		Email:        username,
		DisplayName:  "Super Administrator",
		Status:       StatusActive,
		PlatformRole: RoleSuperAdmin,
		CreatedAt:    now,
		UpdatedAt:    now,
		Version:      1,
	}
	credential := Credential{
		AccountID:         account.ID,
		PasswordHash:      passwordHash,
		PasswordChangedAt: &changedAt,
	}
	audit := AuditEntry{
		ID:            newUUID(),
		ActorID:       account.ID,
		AccountID:     account.ID,
		Action:        EventAccountCreated,
		ChangedFields: []string{"email", "displayName", "platformRole", "status"},
		CorrelationID: "bootstrap",
		OccurredAt:    now,
	}
	if err := repo.CreateWithCredential(ctx, account, credential, audit); err != nil {
		if errors.Is(err, ErrEmailExists) {
			return Account{}, false, fmt.Errorf("ROSSETE_SUPERADMIN_USERNAME %q is already used by another account", username)
		}
		return Account{}, false, fmt.Errorf("persist super-admin account: %w", err)
	}
	return cloneAccount(account), true, nil
}
