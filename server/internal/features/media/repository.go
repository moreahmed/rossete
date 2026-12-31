package media

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"
)

// Repository is the persistence contract for media assets and upload idempotency.
// Mutations accept an audit entry and must persist it in the same transaction.
type Repository interface {
	CreateAsset(ctx context.Context, asset MediaAsset, idempotency *UploadIdempotency, audit AuditEntry) (MediaAsset, bool, error)
	FindUploadIdempotency(ctx context.Context, worldID, actorID, key string) (UploadIdempotency, bool, error)
	GetAsset(ctx context.Context, worldID, assetID string) (MediaAsset, error)
	ListAssets(ctx context.Context, filter AssetListFilter) ([]MediaAsset, error)
	UpdateAsset(ctx context.Context, asset MediaAsset, expectedVersion int, audit AuditEntry) error
	ListTags(ctx context.Context, worldID string) ([]TagCount, error)
}

type idempotencyEntry struct {
	AssetID   string
	Sha256    string
	CreatedAt int64
}

// MemoryRepository is a concurrency-safe in-memory repository used by tests.
type MemoryRepository struct {
	mu          sync.RWMutex
	assets      map[string]MediaAsset
	idempotency map[string]idempotencyEntry
	audit       []AuditEntry
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{
		assets:      make(map[string]MediaAsset),
		idempotency: make(map[string]idempotencyEntry),
	}
}

func mediaIdempotencyKey(worldID, actorID, key string) string {
	return normalizeID(worldID) + "|" + normalizeID(actorID) + "|" + normalizeID(key)
}

// SeedAsset inserts a media asset without producing audit entries.
func (r *MemoryRepository) SeedAsset(asset MediaAsset) {
	r.mu.Lock()
	defer r.mu.Unlock()
	stored := cloneAsset(asset)
	stored.ID = normalizeID(stored.ID)
	stored.WorldID = normalizeID(stored.WorldID)
	if stored.Status == "" {
		stored.Status = StatusActive
	}
	if stored.Kind == "" {
		stored.Kind = KindImage
	}
	if stored.Version == 0 {
		stored.Version = 1
	}
	if stored.Tags == nil {
		stored.Tags = []string{}
	}
	r.assets[stored.ID] = stored
}

// AuditEntries returns copies of recorded audit entries in insertion order.
func (r *MemoryRepository) AuditEntries() []AuditEntry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	entries := make([]AuditEntry, len(r.audit))
	copy(entries, r.audit)
	return entries
}

func cloneAudit(entry AuditEntry) AuditEntry {
	clone := entry
	clone.ChangedFields = append([]string(nil), entry.ChangedFields...)
	return clone
}

func (r *MemoryRepository) CreateAsset(_ context.Context, asset MediaAsset, idempotency *UploadIdempotency, audit AuditEntry) (MediaAsset, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if idempotency != nil {
		key := mediaIdempotencyKey(idempotency.WorldID, idempotency.ActorID, idempotency.Key)
		if existing, ok := r.idempotency[key]; ok {
			if existing.Sha256 != idempotency.Sha256 {
				return MediaAsset{}, false, ErrIdempotencyKeyReused
			}
			stored, exists := r.assets[normalizeID(existing.AssetID)]
			if !exists {
				return MediaAsset{}, false, ErrMediaNotFound
			}
			return cloneAsset(stored), false, nil
		}
	}

	id := normalizeID(asset.ID)
	stored := cloneAsset(asset)
	stored.ID = id
	stored.WorldID = normalizeID(stored.WorldID)
	if stored.Tags == nil {
		stored.Tags = []string{}
	}
	r.assets[id] = stored
	if idempotency != nil {
		key := mediaIdempotencyKey(idempotency.WorldID, idempotency.ActorID, idempotency.Key)
		r.idempotency[key] = idempotencyEntry{
			AssetID:   id,
			Sha256:    idempotency.Sha256,
			CreatedAt: idempotency.CreatedAt.UTC().UnixNano(),
		}
	}
	r.audit = append(r.audit, cloneAudit(audit))
	return cloneAsset(stored), true, nil
}

func (r *MemoryRepository) FindUploadIdempotency(_ context.Context, worldID, actorID, key string) (UploadIdempotency, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	entry, ok := r.idempotency[mediaIdempotencyKey(worldID, actorID, key)]
	if !ok {
		return UploadIdempotency{}, false, nil
	}
	return UploadIdempotency{
		WorldID:   normalizeID(worldID),
		ActorID:   normalizeID(actorID),
		Key:       normalizeID(key),
		AssetID:   normalizeID(entry.AssetID),
		Sha256:    entry.Sha256,
		CreatedAt: time.Unix(0, entry.CreatedAt).UTC(),
	}, true, nil
}

func (r *MemoryRepository) GetAsset(_ context.Context, worldID, assetID string) (MediaAsset, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	asset, ok := r.assets[normalizeID(assetID)]
	if !ok || normalizeID(asset.WorldID) != normalizeID(worldID) {
		return MediaAsset{}, ErrMediaNotFound
	}
	return cloneAsset(asset), nil
}

func (r *MemoryRepository) ListAssets(_ context.Context, filter AssetListFilter) ([]MediaAsset, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	worldID := normalizeID(filter.WorldID)
	status := filter.Status
	if status == "" {
		status = StatusActive
	}
	query := strings.ToLower(strings.TrimSpace(filter.Query))
	tags := filter.Tags
	result := make([]MediaAsset, 0)
	for _, asset := range r.assets {
		if normalizeID(asset.WorldID) != worldID || asset.Status != status {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(asset.Name), query) {
			continue
		}
		if !assetHasAllTags(asset, tags) {
			continue
		}
		result = append(result, cloneAsset(asset))
	}
	sort.Slice(result, func(i, j int) bool {
		left, right := result[i], result[j]
		if !left.CreatedAt.Equal(right.CreatedAt) {
			return left.CreatedAt.After(right.CreatedAt)
		}
		return left.ID < right.ID
	})
	return result, nil
}

func assetHasAllTags(asset MediaAsset, filterTags []string) bool {
	if len(filterTags) == 0 {
		return true
	}
	have := make(map[string]struct{}, len(asset.Tags))
	for _, tag := range asset.Tags {
		have[strings.ToLower(tag)] = struct{}{}
	}
	for _, tag := range filterTags {
		if _, ok := have[strings.ToLower(tag)]; !ok {
			return false
		}
	}
	return true
}

func (r *MemoryRepository) UpdateAsset(_ context.Context, asset MediaAsset, expectedVersion int, audit AuditEntry) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := normalizeID(asset.ID)
	current, ok := r.assets[id]
	if !ok || normalizeID(current.WorldID) != normalizeID(asset.WorldID) {
		return ErrMediaNotFound
	}
	if current.Version != expectedVersion {
		return ErrVersionConflict
	}
	stored := cloneAsset(current)
	stored.Name = asset.Name
	stored.Tags = append([]string{}, asset.Tags...)
	stored.Status = asset.Status
	stored.DeletedAt = cloneTimePtr(asset.DeletedAt)
	stored.UpdatedBy = normalizeID(asset.UpdatedBy)
	stored.UpdatedAt = asset.UpdatedAt
	stored.Version = asset.Version
	r.assets[id] = stored
	r.audit = append(r.audit, cloneAudit(audit))
	return nil
}

func (r *MemoryRepository) ListTags(_ context.Context, worldID string) ([]TagCount, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	worldID = normalizeID(worldID)
	counts := make(map[string]int)
	for _, asset := range r.assets {
		if normalizeID(asset.WorldID) != worldID || asset.Status != StatusActive {
			continue
		}
		for _, tag := range asset.Tags {
			counts[strings.ToLower(tag)]++
		}
	}
	result := make([]TagCount, 0, len(counts))
	for tag, count := range counts {
		result = append(result, TagCount{Tag: tag, Count: count})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Tag < result[j].Tag })
	return result, nil
}

var _ Repository = (*MemoryRepository)(nil)
