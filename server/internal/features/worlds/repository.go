package worlds

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"
)

// ListFilter is the repository-level World query.
type ListFilter struct {
	Query      string
	ActorID    string
	SuperAdmin bool
	Deleted    bool
}

// Repository is the persistence contract for the World aggregate.
// Mutations accept an audit entry and must persist it in the same transaction.
type Repository interface {
	CreateWorld(ctx context.Context, world World, ownership Membership, audit AuditEntry, idempotency *IdempotencyRecord) (World, bool, error)
	Get(ctx context.Context, id string) (World, error)
	GetMembership(ctx context.Context, worldID, accountID string) (Membership, error)
	List(ctx context.Context, filter ListFilter) ([]World, error)
	Update(ctx context.Context, world World, expectedVersion int, audit AuditEntry) error
	WorldExists(ctx context.Context, worldID string) (bool, error)
	CanAccessWorld(ctx context.Context, actorID, worldID string) (bool, error)
}

// MemoryRepository is a concurrency-safe in-memory repository used by tests.
type memoryIdempotencyEntry struct {
	WorldID   string
	CreatedAt time.Time
}

type MemoryRepository struct {
	mu          sync.RWMutex
	worlds      map[string]World
	memberships map[string]map[string]Membership
	audit       []AuditEntry
	idempotency map[string]memoryIdempotencyEntry
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{
		worlds:      make(map[string]World),
		memberships: make(map[string]map[string]Membership),
		idempotency: make(map[string]memoryIdempotencyEntry),
	}
}

func worldIdempotencyStorageKey(actorID, key string) string {
	return normalizeID(actorID) + "|" + normalizeID(key)
}

// Seed inserts a World without producing audit entries or events.
func (r *MemoryRepository) Seed(world World) {
	r.mu.Lock()
	defer r.mu.Unlock()
	stored := cloneWorld(world)
	stored.ID = normalizeID(stored.ID)
	stored.OwnerAccountID = normalizeID(stored.OwnerAccountID)
	if !preferencesInitialized(stored.Preferences) {
		stored.Preferences = DefaultPreferences()
	}
	if stored.PreferencesUpdatedAt.IsZero() {
		stored.PreferencesUpdatedAt = stored.UpdatedAt
	}
	r.worlds[stored.ID] = stored
}

// SeedMembership inserts a membership without producing audit entries or events.
func (r *MemoryRepository) SeedMembership(membership Membership) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seedMembershipLocked(membership)
}

func (r *MemoryRepository) seedMembershipLocked(membership Membership) {
	worldID := normalizeID(membership.WorldID)
	accountID := normalizeID(membership.AccountID)
	if _, ok := r.memberships[worldID]; !ok {
		r.memberships[worldID] = make(map[string]Membership)
	}
	membership.WorldID = worldID
	membership.AccountID = accountID
	r.memberships[worldID][accountID] = membership
}

func (r *MemoryRepository) CreateWorld(_ context.Context, world World, ownership Membership, audit AuditEntry, idempotency *IdempotencyRecord) (World, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if idempotency != nil {
		key := worldIdempotencyStorageKey(idempotency.ActorID, idempotency.Key)
		if existing, ok := r.idempotency[key]; ok {
			if !idempotency.CreatedAt.After(existing.CreatedAt.Add(WorldCreationIdempotencyRetention)) {
				if stored, exists := r.worlds[existing.WorldID]; exists {
					return cloneWorld(stored), false, nil
				}
			}
			delete(r.idempotency, key)
		}
	}
	id := normalizeID(world.ID)
	if _, exists := r.worlds[id]; exists {
		return World{}, false, ErrWorldExists
	}
	stored := cloneWorld(world)
	stored.ID = id
	stored.OwnerAccountID = normalizeID(stored.OwnerAccountID)
	if !preferencesInitialized(stored.Preferences) {
		stored.Preferences = DefaultPreferences()
	}
	if stored.PreferencesUpdatedAt.IsZero() {
		stored.PreferencesUpdatedAt = stored.UpdatedAt
	}
	r.worlds[id] = stored
	r.seedMembershipLocked(ownership)
	r.audit = append(r.audit, cloneAudit(audit))
	if idempotency != nil {
		key := worldIdempotencyStorageKey(idempotency.ActorID, idempotency.Key)
		r.idempotency[key] = memoryIdempotencyEntry{WorldID: id, CreatedAt: idempotency.CreatedAt}
	}
	return cloneWorld(stored), true, nil
}

func (r *MemoryRepository) Get(_ context.Context, id string) (World, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	world, ok := r.worlds[normalizeID(id)]
	if !ok {
		return World{}, ErrWorldNotFound
	}
	return cloneWorld(world), nil
}

func (r *MemoryRepository) GetMembership(_ context.Context, worldID, accountID string) (Membership, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	members, ok := r.memberships[normalizeID(worldID)]
	if !ok {
		return Membership{}, ErrMembershipNotFound
	}
	membership, ok := members[normalizeID(accountID)]
	if !ok {
		return Membership{}, ErrMembershipNotFound
	}
	return membership, nil
}

func (r *MemoryRepository) List(_ context.Context, filter ListFilter) ([]World, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	query := strings.ToLower(strings.TrimSpace(filter.Query))
	actorID := normalizeID(filter.ActorID)
	targetStatus := StatusActive
	if filter.Deleted {
		targetStatus = StatusDeleted
	}

	result := make([]World, 0)
	for id, world := range r.worlds {
		if world.Status != targetStatus {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(world.Name), query) {
			continue
		}
		if !filter.SuperAdmin {
			visible := normalizeID(world.OwnerAccountID) == actorID
			if !visible {
				if membership, ok := r.memberships[id][actorID]; ok && isActiveMembership(membership) {
					if filter.Deleted {
						visible = isOwnerRole(membership.RoleID)
					} else {
						visible = true
					}
				}
			}
			if !visible {
				continue
			}
		}
		result = append(result, cloneWorld(world))
	}

	// Stable ordering: most recently updated first, then ascending ID.
	sort.Slice(result, func(i, j int) bool {
		if !result[i].UpdatedAt.Equal(result[j].UpdatedAt) {
			return result[i].UpdatedAt.After(result[j].UpdatedAt)
		}
		return result[i].ID < result[j].ID
	})
	return result, nil
}

func (r *MemoryRepository) Update(_ context.Context, world World, expectedVersion int, audit AuditEntry) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := normalizeID(world.ID)
	current, ok := r.worlds[id]
	if !ok {
		return ErrWorldNotFound
	}
	if current.Version != expectedVersion {
		return ErrVersionConflict
	}
	stored := cloneWorld(world)
	stored.ID = id
	r.worlds[id] = stored
	r.audit = append(r.audit, cloneAudit(audit))
	return nil
}

func (r *MemoryRepository) WorldExists(_ context.Context, worldID string) (bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.worlds[normalizeID(worldID)]
	return ok, nil
}

func (r *MemoryRepository) CanAccessWorld(_ context.Context, actorID, worldID string) (bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	id := normalizeID(worldID)
	world, ok := r.worlds[id]
	if !ok || world.Status != StatusActive {
		return false, nil
	}
	actor := normalizeID(actorID)
	if normalizeID(world.OwnerAccountID) == actor {
		return true, nil
	}
	membership, ok := r.memberships[id][actor]
	if !ok {
		return false, nil
	}
	return isActiveMembership(membership), nil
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

func isActiveMembership(membership Membership) bool {
	return strings.EqualFold(membership.Status, MembershipActive)
}

func isOwnerRole(role string) bool {
	return strings.EqualFold(role, RoleOwner)
}

func canUpdateRole(role string) bool {
	return strings.EqualFold(role, RoleOwner) || strings.EqualFold(role, RoleAdmin)
}

var _ Repository = (*MemoryRepository)(nil)
var _ AccessStore = (*MemoryRepository)(nil)
