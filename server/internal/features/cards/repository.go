package cards

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"
)

// CardListFilter is the repository-level Card query.
type CardListFilter struct {
	WorldID          string
	Query            string
	TypeID           string
	ParentDocumentID string
}

// Repository is the persistence contract for Cards and Card types.
// Mutations accept an audit entry and must persist it in the same transaction.
type Repository interface {
	CreateCard(ctx context.Context, card Card, idempotency *IdempotencyRecord, audit AuditEntry) (Card, bool, error)
	GetCard(ctx context.Context, worldID, cardID string) (Card, error)
	ListCards(ctx context.Context, filter CardListFilter) ([]Card, error)
	ListCardsByType(ctx context.Context, worldID, typeID string) ([]Card, error)
	UpdateCard(ctx context.Context, card Card, expectedVersion int, audit AuditEntry) error

	CreateCardType(ctx context.Context, cardType CardType, audit AuditEntry) error
	GetCardType(ctx context.Context, worldID, typeID string) (CardType, error)
	ListCardTypes(ctx context.Context, worldID string) ([]CardType, error)
	UpdateCardType(ctx context.Context, cardType CardType, expectedVersion int, audit AuditEntry) error
}

type idempotencyEntry struct {
	CardID    string
	CreatedAt time.Time
}

// MemoryRepository is a concurrency-safe in-memory repository used by tests.
type MemoryRepository struct {
	mu          sync.RWMutex
	cards       map[string]Card
	cardTypes   map[string]CardType
	idempotency map[string]idempotencyEntry
	audit       []AuditEntry
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{
		cards:       make(map[string]Card),
		cardTypes:   make(map[string]CardType),
		idempotency: make(map[string]idempotencyEntry),
	}
}

func idempotencyStorageKey(worldID, actorID, key string) string {
	return normalizeID(worldID) + "|" + normalizeID(actorID) + "|" + normalizeID(key)
}

// SeedCardType inserts a Card type without producing audit entries or events.
func (r *MemoryRepository) SeedCardType(cardType CardType) {
	r.mu.Lock()
	defer r.mu.Unlock()
	stored := cloneCardType(cardType)
	stored.ID = normalizeID(stored.ID)
	stored.WorldID = normalizeID(stored.WorldID)
	if stored.Status == "" {
		stored.Status = CardTypeStatusActive
	}
	if stored.Version == 0 {
		stored.Version = 1
	}
	r.cardTypes[stored.ID] = stored
}

// SeedCard inserts a Card without producing audit entries or events.
func (r *MemoryRepository) SeedCard(card Card) {
	r.mu.Lock()
	defer r.mu.Unlock()
	stored := cloneCard(card)
	stored.ID = normalizeID(stored.ID)
	stored.WorldID = normalizeID(stored.WorldID)
	stored.TypeID = normalizeID(stored.TypeID)
	if stored.ParentDocumentID != nil {
		value := normalizeID(*stored.ParentDocumentID)
		stored.ParentDocumentID = &value
	}
	if stored.SubtypeID != nil {
		value := normalizeID(*stored.SubtypeID)
		stored.SubtypeID = &value
	}
	if stored.Status == "" {
		stored.Status = CardStatusActive
	}
	if stored.Version == 0 {
		stored.Version = 1
	}
	r.cards[stored.ID] = stored
}

func (r *MemoryRepository) CreateCard(_ context.Context, card Card, idempotency *IdempotencyRecord, audit AuditEntry) (Card, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if idempotency != nil {
		key := idempotencyStorageKey(idempotency.WorldID, idempotency.ActorID, idempotency.Key)
		if existing, ok := r.idempotency[key]; ok {
			if idempotency.CreatedAt.Before(existing.CreatedAt.Add(IdempotencyRetention)) {
				if stored, exists := r.cards[existing.CardID]; exists {
					return cloneCard(stored), false, nil
				}
			}
			delete(r.idempotency, key)
		}
	}

	id := normalizeID(card.ID)
	if _, exists := r.cards[id]; exists {
		return Card{}, false, ErrCardExists
	}
	stored := cloneCard(card)
	stored.ID = id
	stored.WorldID = normalizeID(stored.WorldID)
	stored.TypeID = normalizeID(stored.TypeID)
	r.cards[id] = stored
	if idempotency != nil {
		key := idempotencyStorageKey(idempotency.WorldID, idempotency.ActorID, idempotency.Key)
		r.idempotency[key] = idempotencyEntry{CardID: id, CreatedAt: idempotency.CreatedAt}
	}
	r.audit = append(r.audit, cloneAudit(audit))
	return cloneCard(stored), true, nil
}

func (r *MemoryRepository) GetCard(_ context.Context, worldID, cardID string) (Card, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	card, ok := r.cards[normalizeID(cardID)]
	if !ok || normalizeID(card.WorldID) != normalizeID(worldID) {
		return Card{}, ErrCardNotFound
	}
	return cloneCard(card), nil
}

func (r *MemoryRepository) ListCards(_ context.Context, filter CardListFilter) ([]Card, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	worldID := normalizeID(filter.WorldID)
	query := strings.ToLower(strings.TrimSpace(filter.Query))
	typeID := normalizeID(filter.TypeID)
	parentDocumentID := normalizeID(filter.ParentDocumentID)
	result := make([]Card, 0)
	for _, card := range r.cards {
		if normalizeID(card.WorldID) != worldID || card.Status != CardStatusActive {
			continue
		}
		if typeID != "" && normalizeID(card.TypeID) != typeID {
			continue
		}
		if parentDocumentID != "" {
			if card.ParentDocumentID == nil || normalizeID(*card.ParentDocumentID) != parentDocumentID {
				continue
			}
		}
		if query != "" {
			matched := strings.Contains(strings.ToLower(card.Name), query)
			if !matched {
				for _, alias := range card.Aliases {
					if strings.Contains(strings.ToLower(alias), query) {
						matched = true
						break
					}
				}
			}
			if !matched {
				continue
			}
		}
		result = append(result, cloneCard(card))
	}

	sort.Slice(result, func(i, j int) bool {
		if !result[i].UpdatedAt.Equal(result[j].UpdatedAt) {
			return result[i].UpdatedAt.After(result[j].UpdatedAt)
		}
		return result[i].ID < result[j].ID
	})
	return result, nil
}

func (r *MemoryRepository) ListCardsByType(_ context.Context, worldID, typeID string) ([]Card, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	world := normalizeID(worldID)
	cardType := normalizeID(typeID)
	result := make([]Card, 0)
	for _, card := range r.cards {
		if normalizeID(card.WorldID) != world || normalizeID(card.TypeID) != cardType || card.Status != CardStatusActive {
			continue
		}
		result = append(result, cloneCard(card))
	}
	sort.Slice(result, func(i, j int) bool {
		if !result[i].UpdatedAt.Equal(result[j].UpdatedAt) {
			return result[i].UpdatedAt.After(result[j].UpdatedAt)
		}
		return result[i].ID < result[j].ID
	})
	return result, nil
}

func (r *MemoryRepository) UpdateCard(_ context.Context, card Card, expectedVersion int, audit AuditEntry) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := normalizeID(card.ID)
	current, ok := r.cards[id]
	if !ok || normalizeID(current.WorldID) != normalizeID(card.WorldID) {
		return ErrCardNotFound
	}
	if current.Version != expectedVersion {
		return ErrCardVersionConflict
	}
	stored := cloneCard(card)
	stored.ID = id
	stored.WorldID = normalizeID(stored.WorldID)
	stored.TypeID = normalizeID(stored.TypeID)
	r.cards[id] = stored
	r.audit = append(r.audit, cloneAudit(audit))
	return nil
}

func (r *MemoryRepository) CreateCardType(_ context.Context, cardType CardType, audit AuditEntry) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := normalizeID(cardType.ID)
	if _, exists := r.cardTypes[id]; exists {
		return ErrCardTypeNameExists
	}
	for _, existing := range r.cardTypes {
		if normalizeID(existing.WorldID) == normalizeID(cardType.WorldID) &&
			normalizeID(string(existing.Status)) == normalizeID(string(CardTypeStatusActive)) &&
			strings.EqualFold(strings.TrimSpace(existing.Name), strings.TrimSpace(cardType.Name)) {
			return ErrCardTypeNameExists
		}
	}
	stored := cloneCardType(cardType)
	stored.ID = id
	stored.WorldID = normalizeID(stored.WorldID)
	r.cardTypes[id] = stored
	r.audit = append(r.audit, cloneAudit(audit))
	return nil
}

func (r *MemoryRepository) GetCardType(_ context.Context, worldID, typeID string) (CardType, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	cardType, ok := r.cardTypes[normalizeID(typeID)]
	if !ok || normalizeID(cardType.WorldID) != normalizeID(worldID) {
		return CardType{}, ErrCardTypeNotFound
	}
	return cloneCardType(cardType), nil
}

func (r *MemoryRepository) ListCardTypes(_ context.Context, worldID string) ([]CardType, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	world := normalizeID(worldID)
	result := make([]CardType, 0)
	for _, cardType := range r.cardTypes {
		if normalizeID(cardType.WorldID) != world {
			continue
		}
		result = append(result, cloneCardType(cardType))
	}
	sort.Slice(result, func(i, j int) bool {
		left := strings.ToLower(result[i].Name)
		right := strings.ToLower(result[j].Name)
		if left != right {
			return left < right
		}
		return result[i].ID < result[j].ID
	})
	return result, nil
}

func (r *MemoryRepository) UpdateCardType(_ context.Context, cardType CardType, expectedVersion int, audit AuditEntry) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := normalizeID(cardType.ID)
	current, ok := r.cardTypes[id]
	if !ok || normalizeID(current.WorldID) != normalizeID(cardType.WorldID) {
		return ErrCardTypeNotFound
	}
	if current.Version != expectedVersion {
		return ErrCardTypeVersionConflict
	}
	if normalizeID(string(cardType.Status)) == normalizeID(string(CardTypeStatusActive)) {
		for otherID, existing := range r.cardTypes {
			if otherID == id {
				continue
			}
			if normalizeID(existing.WorldID) == normalizeID(cardType.WorldID) &&
				normalizeID(string(existing.Status)) == normalizeID(string(CardTypeStatusActive)) &&
				strings.EqualFold(strings.TrimSpace(existing.Name), strings.TrimSpace(cardType.Name)) {
				return ErrCardTypeNameExists
			}
		}
	}
	stored := cloneCardType(cardType)
	stored.ID = id
	stored.WorldID = normalizeID(stored.WorldID)
	r.cardTypes[id] = stored
	r.audit = append(r.audit, cloneAudit(audit))
	return nil
}

// AuditEntries returns persisted audit entries in insertion order.
func (r *MemoryRepository) AuditEntries() []AuditEntry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	entries := make([]AuditEntry, len(r.audit))
	for i, entry := range r.audit {
		entries[i] = cloneAudit(entry)
	}
	return entries
}

var _ Repository = (*MemoryRepository)(nil)
