package cards

import (
	"context"
	"rossete/internal/features/accounts"
)

// AuthorizeRelationshipCard reuses canonical Card and document authorization for
// relationships without exposing Card storage or duplicating role rules.
func (s *Service) AuthorizeRelationshipCard(ctx context.Context, actor accounts.Principal, worldID, cardID string, write bool) (Card, *ServiceError) {
	card, err := s.GetCard(ctx, actor, worldID, cardID)
	if err != nil || !write {
		return card, err
	}
	capabilities, err := s.Capabilities(ctx, actor, worldID)
	if err != nil {
		return Card{}, err
	}
	if !capabilities.CanUpdate {
		return Card{}, forbidden("You do not have permission to manage Card relationships.")
	}
	if card.ParentDocumentID != nil {
		allowed, err := s.canWriteDocument(ctx, actor, worldID, *card.ParentDocumentID)
		if err != nil {
			return Card{}, err
		}
		if !allowed {
			return Card{}, forbidden("You do not have permission to manage relationships in this document.")
		}
	}
	return card, nil
}
