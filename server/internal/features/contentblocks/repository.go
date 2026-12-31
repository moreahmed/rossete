package contentblocks

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

var (
	// ErrBlockNotFound is returned when a block does not belong to the
	// addressed document and World.
	ErrBlockNotFound = errors.New("content block not found")
	// ErrIdempotencyReused is returned when a creation key was already used
	// with a different request payload.
	ErrIdempotencyReused = errors.New("idempotency key reused")
)

// Snapshot is the current persisted ordered collection loaded inside a
// serialized mutation transaction.
type Snapshot struct {
	DocumentID string
	Version    int
	Blocks     []Block
}

// AuditEntry is the structural audit record written in the same transaction
// as a content-block mutation. Rich-text payloads and media bytes are never
// included.
type AuditEntry struct {
	WorldID           string
	DocumentID        string
	ActorID           string
	BlockID           string
	Action            string
	OldPosition       *int
	NewPosition       *int
	ChangedFields     []string
	CollectionVersion int
	OccurredAt        time.Time
	CorrelationID     string
}

// CreationKey persists the idempotency result for block creation.
type CreationKey struct {
	WorldID     string
	ActorID     string
	Key         string
	DocumentID  string
	BlockID     string
	RequestHash string
	CreatedAt   time.Time
}

// Mutation is the complete desired post-mutation collection returned by the
// service callback. The repository persists it atomically with the audit
// record and version increment.
type Mutation struct {
	Blocks      []Block
	Block       *Block
	Audit       AuditEntry
	CreationKey *CreationKey
}

// MutationRequest identifies the active document collection being mutated.
type MutationRequest struct {
	WorldID        string
	DocumentID     string
	ActorID        string
	IdempotencyKey string
	RequestHash    string
	CorrelationID  string
	Now            time.Time
}

// MutationResult is the canonical committed result of a mutation or replay.
type MutationResult struct {
	Version  int
	Blocks   []Block
	Block    *Block
	Replayed bool
}

// Repository is the persistence contract for ordered document content blocks.
type Repository interface {
	List(ctx context.Context, worldID, documentID string) (Collection, error)
	GetBlock(ctx context.Context, worldID, documentID, blockID string) (Block, int, error)
	Mutate(ctx context.Context, req MutationRequest, apply func(Snapshot) (Mutation, error)) (MutationResult, error)
}

type memoryCollection struct {
	version int
	blocks  []Block
}

type memoryIdempotency struct {
	documentID  string
	blockID     string
	requestHash string
}

// MemoryRepository is a concurrency-safe in-memory repository used by tests.
type MemoryRepository struct {
	mu          sync.Mutex
	collections map[string]*memoryCollection
	idempotency map[string]memoryIdempotency
	audits      []AuditEntry
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{
		collections: make(map[string]*memoryCollection),
		idempotency: make(map[string]memoryIdempotency),
	}
}

func memoryCollectionKey(worldID, documentID string) string {
	return normalizeID(worldID) + ":" + normalizeID(documentID)
}

func memoryIdempotencyKey(worldID, actorID, key string) string {
	return normalizeID(worldID) + ":" + normalizeID(actorID) + ":" + normalizeID(key)
}

// Audits returns a copy of persisted in-memory audit records for assertions.
func (r *MemoryRepository) Audits() []AuditEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	result := make([]AuditEntry, len(r.audits))
	copy(result, r.audits)
	return result
}

func (r *MemoryRepository) List(_ context.Context, worldID, documentID string) (Collection, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	worldID, documentID = normalizeID(worldID), normalizeID(documentID)
	collection := Collection{DocumentID: documentID, Version: 1, Items: make([]Block, 0)}
	stored, ok := r.collections[memoryCollectionKey(worldID, documentID)]
	if !ok || stored == nil {
		return collection, nil
	}
	collection.Version = stored.version
	collection.Items = cloneBlocks(stored.blocks)
	for index := range collection.Items {
		collection.Items[index].WorldID = worldID
	}
	return collection, nil
}

func (r *MemoryRepository) GetBlock(_ context.Context, worldID, documentID, blockID string) (Block, int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	worldID, documentID, blockID = normalizeID(worldID), normalizeID(documentID), normalizeID(blockID)
	stored, ok := r.collections[memoryCollectionKey(worldID, documentID)]
	if !ok || stored == nil {
		return Block{}, 1, ErrBlockNotFound
	}
	for _, block := range stored.blocks {
		if normalizeID(block.ID) == blockID {
			block.WorldID = worldID
			return cloneBlock(block), stored.version, nil
		}
	}
	return Block{}, stored.version, ErrBlockNotFound
}

func (r *MemoryRepository) Mutate(
	_ context.Context,
	req MutationRequest,
	apply func(Snapshot) (Mutation, error),
) (MutationResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	worldID := normalizeID(req.WorldID)
	documentID := normalizeID(req.DocumentID)
	actorID := normalizeID(req.ActorID)
	key := memoryCollectionKey(worldID, documentID)
	stored := r.collections[key]
	version := 1
	blocks := []Block{}
	if stored != nil {
		version = stored.version
		blocks = cloneBlocks(stored.blocks)
	}

	if req.IdempotencyKey != "" {
		record, exists := r.idempotency[memoryIdempotencyKey(worldID, actorID, req.IdempotencyKey)]
		if exists {
			if record.requestHash != req.RequestHash || normalizeID(record.documentID) != documentID {
				return MutationResult{}, ErrIdempotencyReused
			}
			for _, block := range blocks {
				if normalizeID(block.ID) == normalizeID(record.blockID) {
					block.WorldID = worldID
					replayed := cloneBlock(block)
					return MutationResult{Version: version, Blocks: cloneBlocks(blocks), Block: &replayed, Replayed: true}, nil
				}
			}
			return MutationResult{}, ErrBlockNotFound
		}
	}

	snapshot := Snapshot{DocumentID: documentID, Version: version, Blocks: cloneBlocks(blocks)}
	mutation, err := apply(snapshot)
	if err != nil {
		return MutationResult{}, err
	}
	nextVersion := version + 1
	nextBlocks := cloneBlocks(mutation.Blocks)
	for index := range nextBlocks {
		nextBlocks[index].WorldID = worldID
		nextBlocks[index].DocumentID = documentID
	}
	if r.collections[key] == nil {
		r.collections[key] = &memoryCollection{}
	}
	r.collections[key].version = nextVersion
	r.collections[key].blocks = nextBlocks
	if mutation.Audit.Action != "" {
		audit := mutation.Audit
		audit.WorldID = worldID
		audit.DocumentID = documentID
		audit.ActorID = actorID
		audit.CollectionVersion = nextVersion
		r.audits = append(r.audits, audit)
	}
	if mutation.CreationKey != nil {
		creation := *mutation.CreationKey
		creation.WorldID = worldID
		creation.DocumentID = documentID
		creation.ActorID = actorID
		r.idempotency[memoryIdempotencyKey(worldID, actorID, creation.Key)] = memoryIdempotency{
			documentID:  documentID,
			blockID:     normalizeID(creation.BlockID),
			requestHash: creation.RequestHash,
		}
	}

	var resultBlock *Block
	if mutation.Block != nil {
		block := cloneBlock(*mutation.Block)
		block.WorldID = worldID
		block.DocumentID = documentID
		resultBlock = &block
	}
	responseBlocks := cloneBlocks(nextBlocks)
	for index := range responseBlocks {
		responseBlocks[index].WorldID = worldID
	}
	return MutationResult{Version: nextVersion, Blocks: responseBlocks, Block: resultBlock}, nil
}

func trimTypeKey(value string) string {
	return strings.TrimSpace(value)
}
