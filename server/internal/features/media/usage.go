package media

import (
	"context"
	"strings"

	"rossete/internal/features/accounts"
	"rossete/internal/features/cards"
)

// DocumentAccess checks whether the caller may read a document, used to filter
// visible media usages placed inside restricted documents.
type DocumentAccess interface {
	CanReadDocument(ctx context.Context, actor accounts.Principal, worldID, documentID string) (bool, error)
}

// UsageRecord is one derived reference to a media asset. Visible is false for
// references hidden from the caller (for example inside restricted documents);
// hidden usages still block unconfirmed removal.
type UsageRecord struct {
	MediaID string
	Usage   MediaUsage
	Visible bool
}

// UsageProvider derives media usages from a feature's own persisted data.
type UsageProvider interface {
	ListUsages(ctx context.Context, actor accounts.Principal, worldID string) ([]UsageRecord, error)
}

// CardsUsageProvider derives usages from active Cards and active Card templates.
type CardsUsageProvider struct {
	repo cards.Repository
	docs DocumentAccess
}

func NewCardsUsageProvider(repo cards.Repository, docs DocumentAccess) *CardsUsageProvider {
	return &CardsUsageProvider{repo: repo, docs: docs}
}

func (p *CardsUsageProvider) SetDocumentAccess(docs DocumentAccess) {
	p.docs = docs
}

func (p *CardsUsageProvider) ListUsages(ctx context.Context, actor accounts.Principal, worldID string) ([]UsageRecord, error) {
	worldID = normalizeID(worldID)
	result := make([]UsageRecord, 0)

	worldCards, err := p.repo.ListCards(ctx, cards.CardListFilter{WorldID: worldID})
	if err != nil {
		return nil, err
	}
	for _, card := range worldCards {
		if card.Status != cards.CardStatusActive {
			continue
		}
		visible := true
		if card.ParentDocumentID != nil && p.docs != nil {
			allowed, err := p.docs.CanReadDocument(ctx, actor, worldID, normalizeID(*card.ParentDocumentID))
			if err != nil {
				return nil, err
			}
			visible = allowed
		}
		if card.CoverImage != nil {
			mediaID := normalizeID(card.CoverImage.MediaID)
			if mediaID != "" {
				result = append(result, UsageRecord{
					MediaID: mediaID,
					Usage: MediaUsage{
						ResourceType: ResourceTypeCard,
						ResourceID:   normalizeID(card.ID),
						ResourceName: card.Name,
						Role:         UsageRoleCover,
						BlockID:      nil,
					},
					Visible: visible,
				})
			}
		}
		result = append(result, contentBlockUsages(
			ResourceTypeCard, normalizeID(card.ID), card.Name, card.ContentBlocks, visible,
		)...)
	}

	templates, err := p.repo.ListCardTemplates(ctx, cards.CardTemplateListFilter{
		WorldID:         worldID,
		IncludeArchived: false,
	})
	if err != nil {
		return nil, err
	}
	for _, template := range templates {
		if template.Status != cards.CardTemplateStatusActive {
			continue
		}
		result = append(result, contentBlockUsages(
			ResourceTypeCardTemplate, normalizeID(template.ID), template.Name, template.ContentBlocks, true,
		)...)
	}
	return result, nil
}

func contentBlockUsages(resourceType, resourceID, resourceName string, blocks []cards.ContentBlock, visible bool) []UsageRecord {
	result := make([]UsageRecord, 0)
	for _, block := range blocks {
		mediaIDs := make(map[string]struct{})
		collectMediaIDs(block.Data, mediaIDs)
		for mediaID := range mediaIDs {
			blockID := normalizeID(block.ID)
			result = append(result, UsageRecord{
				MediaID: mediaID,
				Usage: MediaUsage{
					ResourceType: resourceType,
					ResourceID:   resourceID,
					ResourceName: resourceName,
					Role:         UsageRoleContentBlock,
					BlockID:      &blockID,
				},
				Visible: visible,
			})
		}
	}
	return result
}

func collectMediaIDs(value any, out map[string]struct{}) {
	switch typed := value.(type) {
	case map[string]any:
		for key, entry := range typed {
			if strings.EqualFold(key, "mediaId") {
				if mediaID, ok := entry.(string); ok {
					normalized := normalizeID(mediaID)
					if normalized != "" {
						out[normalized] = struct{}{}
					}
				}
			}
			collectMediaIDs(entry, out)
		}
	case map[string]string:
		for key, entry := range typed {
			if strings.EqualFold(key, "mediaId") {
				normalized := normalizeID(entry)
				if normalized != "" {
					out[normalized] = struct{}{}
				}
			}
		}
	case []any:
		for _, entry := range typed {
			collectMediaIDs(entry, out)
		}
	case []map[string]any:
		for _, entry := range typed {
			collectMediaIDs(entry, out)
		}
	}
}

var _ UsageProvider = (*CardsUsageProvider)(nil)
