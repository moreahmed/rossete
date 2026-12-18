package accounts

import (
	"context"
	"sort"
	"strings"
	"sync"
)

// ListFilter is the repository-level account query.
type ListFilter struct {
	Query        string
	Status       *AccountStatus
	PlatformRole *PlatformRole
}

// Repository is the persistence contract for the account aggregate.
// Mutations accept an audit entry and must persist it in the same transaction.
type Repository interface {
	Create(ctx context.Context, account Account, audit AuditEntry) error
	CreateWithCredential(ctx context.Context, account Account, credential Credential, audit AuditEntry) error
	Get(ctx context.Context, id string) (Account, error)
	GetByEmail(ctx context.Context, email string) (Account, error)
	List(ctx context.Context, filter ListFilter) ([]Account, error)
	Update(ctx context.Context, account Account, expectedVersion int, audit AuditEntry) error
	CountActiveAdminsExcluding(ctx context.Context, accountID string) (int, error)
	CountActiveSuperAdminsExcluding(ctx context.Context, accountID string) (int, error)
	HasSuperAdmin(ctx context.Context) (bool, error)
	GetCredential(ctx context.Context, accountID string) (Credential, error)
	UpdateCredential(ctx context.Context, credential Credential) error
}

// MemoryRepository is a concurrency-safe in-memory repository used by the
// reference server and tests. The SQL schema lives in server/migrations.
type MemoryRepository struct {
	mu          sync.RWMutex
	accounts    map[string]Account
	emails      map[string]string
	credentials map[string]Credential
	audit       []AuditEntry
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{
		accounts:    make(map[string]Account),
		emails:      make(map[string]string),
		credentials: make(map[string]Credential),
	}
}

// Seed inserts an account without producing audit or events. It is intended
// for initial bootstrap data only.
func (r *MemoryRepository) Seed(account Account) {
	r.mu.Lock()
	defer r.mu.Unlock()
	stored := cloneAccount(account)
	r.accounts[stored.ID] = stored
	r.emails[normalizeEmail(stored.Email)] = stored.ID
}

// SeedCredential inserts a credential record without producing audit or
// events. It is intended for initial bootstrap data only.
func (r *MemoryRepository) SeedCredential(credential Credential) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.credentials[credential.AccountID] = cloneCredential(credential)
}

func (r *MemoryRepository) Create(_ context.Context, account Account, audit AuditEntry) error {
	return r.createLocked(account, nil, audit)
}

func (r *MemoryRepository) CreateWithCredential(_ context.Context, account Account, credential Credential, audit AuditEntry) error {
	return r.createLocked(account, &credential, audit)
}

func (r *MemoryRepository) createLocked(account Account, credential *Credential, audit AuditEntry) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	email := normalizeEmail(account.Email)
	if _, exists := r.emails[email]; exists {
		return ErrEmailExists
	}
	if credential != nil {
		if credential.AccountID != account.ID {
			return ErrCredentialNotFound
		}
		if _, exists := r.credentials[credential.AccountID]; exists {
			return ErrEmailExists
		}
	}
	stored := cloneAccount(account)
	stored.Email = email
	r.accounts[stored.ID] = stored
	r.emails[email] = stored.ID
	if credential != nil {
		r.credentials[credential.AccountID] = cloneCredential(*credential)
	}
	r.audit = append(r.audit, cloneAudit(audit))
	return nil
}

func (r *MemoryRepository) Get(_ context.Context, id string) (Account, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	account, ok := r.accounts[id]
	if !ok {
		return Account{}, ErrNotFound
	}
	return cloneAccount(account), nil
}

func (r *MemoryRepository) GetByEmail(_ context.Context, email string) (Account, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	id, ok := r.emails[normalizeEmail(email)]
	if !ok {
		return Account{}, ErrNotFound
	}
	account, ok := r.accounts[id]
	if !ok {
		return Account{}, ErrNotFound
	}
	return cloneAccount(account), nil
}

func (r *MemoryRepository) List(_ context.Context, filter ListFilter) ([]Account, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	query := strings.ToLower(strings.TrimSpace(filter.Query))
	result := make([]Account, 0, len(r.accounts))
	for _, account := range r.accounts {
		if filter.Status != nil && account.Status != *filter.Status {
			continue
		}
		if filter.PlatformRole != nil && account.PlatformRole != *filter.PlatformRole {
			continue
		}
		if query != "" {
			if !strings.Contains(strings.ToLower(account.Email), query) &&
				!strings.Contains(strings.ToLower(account.DisplayName), query) {
				continue
			}
		}
		result = append(result, cloneAccount(account))
	}

	// Deterministic ordering: newest first, then ascending ID for ties.
	sort.Slice(result, func(i, j int) bool {
		if !result[i].CreatedAt.Equal(result[j].CreatedAt) {
			return result[i].CreatedAt.After(result[j].CreatedAt)
		}
		return result[i].ID < result[j].ID
	})
	return result, nil
}

func (r *MemoryRepository) Update(_ context.Context, account Account, expectedVersion int, audit AuditEntry) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	current, ok := r.accounts[account.ID]
	if !ok {
		return ErrNotFound
	}
	if current.Version != expectedVersion {
		return ErrVersionConflict
	}
	stored := cloneAccount(account)
	r.accounts[stored.ID] = stored
	r.audit = append(r.audit, cloneAudit(audit))
	return nil
}

func (r *MemoryRepository) CountActiveAdminsExcluding(_ context.Context, accountID string) (int, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	count := 0
	for id, account := range r.accounts {
		if id == accountID {
			continue
		}
		if account.Status == StatusActive && account.PlatformRole == RolePlatformAdmin {
			count++
		}
	}
	return count, nil
}

func (r *MemoryRepository) CountActiveSuperAdminsExcluding(_ context.Context, accountID string) (int, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	count := 0
	for id, account := range r.accounts {
		if id == accountID {
			continue
		}
		if account.Status == StatusActive && account.PlatformRole == RoleSuperAdmin {
			count++
		}
	}
	return count, nil
}

// HasSuperAdmin reports whether any super_admin account exists, regardless of
// status, so bootstrap never recreates a deactivated or modified super_admin.
func (r *MemoryRepository) HasSuperAdmin(_ context.Context) (bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, account := range r.accounts {
		if account.PlatformRole == RoleSuperAdmin {
			return true, nil
		}
	}
	return false, nil
}

func (r *MemoryRepository) GetCredential(_ context.Context, accountID string) (Credential, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	credential, ok := r.credentials[accountID]
	if !ok {
		return Credential{}, ErrCredentialNotFound
	}
	return cloneCredential(credential), nil
}

func (r *MemoryRepository) UpdateCredential(_ context.Context, credential Credential) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.credentials[credential.AccountID]; !ok {
		return ErrCredentialNotFound
	}
	r.credentials[credential.AccountID] = cloneCredential(credential)
	return nil
}

func (r *MemoryRepository) AuditEntries() []AuditEntry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	entries := make([]AuditEntry, len(r.audit))
	for i, entry := range r.audit {
		entries[i] = cloneAudit(entry)
	}
	return entries
}

func cloneAccount(account Account) Account {
	clone := account
	clone.AvatarURL = cloneStringPtr(account.AvatarURL)
	clone.DeactivatedAt = cloneTimePtr(account.DeactivatedAt)
	return clone
}

func cloneAudit(entry AuditEntry) AuditEntry {
	clone := entry
	clone.ChangedFields = append([]string(nil), entry.ChangedFields...)
	return clone
}

// Ensure MemoryRepository satisfies Repository at compile time.
var _ Repository = (*MemoryRepository)(nil)
