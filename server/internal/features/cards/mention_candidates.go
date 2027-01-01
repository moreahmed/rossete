package cards

import (
	"context"
	"encoding/json"
	"sort"

	"rossete/internal/features/accounts"
)

// MentionCandidatePage is an internal, bounded projection for exact detection.
// NextID advances over unreadable rows too, without disclosing them to clients.
type MentionCandidatePage struct {
	Items  []Card
	NextID string
}

type mentionCandidateRepository interface {
	MentionCandidates(context.Context, string, string, int) ([]Card, error)
}

func (s *Service) MentionCandidates(ctx context.Context, actor accounts.Principal, worldID, afterID string) (MentionCandidatePage, *ServiceError) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return MentionCandidatePage{}, svcErr
	}
	repo, ok := s.repo.(mentionCandidateRepository)
	if !ok {
		return MentionCandidatePage{}, unavailable("Card detection is temporarily unavailable.")
	}
	const limit = 256
	rows, err := repo.MentionCandidates(ctx, auth.world.ID, afterID, limit)
	if err != nil {
		return MentionCandidatePage{}, unavailable("Card detection is temporarily unavailable.")
	}
	page := MentionCandidatePage{Items: make([]Card, 0, len(rows))}
	if len(rows) == limit {
		page.NextID = rows[len(rows)-1].ID
	}
	for _, card := range rows {
		if normalizeID(card.WorldID) != normalizeID(auth.world.ID) || card.Status != CardStatusActive {
			continue
		}
		if card.ParentDocumentID != nil {
			allowed, err := s.canReadDocument(ctx, actor, auth.world.ID, *card.ParentDocumentID)
			if err != nil {
				return MentionCandidatePage{}, err
			}
			if !allowed {
				continue
			}
		}
		page.Items = append(page.Items, card)
	}
	return page, nil
}

func (r *PostgresRepository) MentionCandidates(ctx context.Context, worldID, afterID string, limit int) ([]Card, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, world_id, name, aliases, parent_document_id FROM cards
 WHERE world_id = $1 AND status = 'active' AND ($2 = '' OR id::text > $2)
 ORDER BY id ASC LIMIT $3`, normalizeID(worldID), afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]Card, 0, limit)
	for rows.Next() {
		var card Card
		var aliases []byte
		if err := rows.Scan(&card.ID, &card.WorldID, &card.Name, &aliases, &card.ParentDocumentID); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(aliases, &card.Aliases); err != nil {
			return nil, err
		}
		card.Status = CardStatusActive
		result = append(result, card)
	}
	return result, rows.Err()
}

func (r *MemoryRepository) MentionCandidates(_ context.Context, worldID, afterID string, limit int) ([]Card, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]Card, 0)
	for _, card := range r.cards {
		if normalizeID(card.WorldID) == normalizeID(worldID) && card.Status == CardStatusActive && card.ID > afterID {
			result = append(result, cloneCard(card))
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	if len(result) > limit {
		result = result[:limit]
	}
	return result, nil
}
