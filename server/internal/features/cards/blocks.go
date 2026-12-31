package cards

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"rossete/internal/features/accounts"
)

// BlockRegistry validates content block types and their type-specific data.
type BlockRegistry interface {
	Validate(blockType string, data map[string]any) []FieldError
}

// MediaResolver validates that a media asset exists, belongs to the World,
// and is available to the caller.
type MediaResolver interface {
	ResolveCardMedia(ctx context.Context, worldID, actorID, mediaID string) error
}

// DocumentAccess checks document visibility and write access for Cards placed
// in the World document hierarchy.
type DocumentAccess interface {
	CanReadDocument(ctx context.Context, actor accounts.Principal, worldID, documentID string) (bool, error)
	CanWriteDocument(ctx context.Context, actor accounts.Principal, worldID, documentID string) (bool, error)
}

// DefaultBlockRegistry accepts the block types described by the SRS and
// validates the minimal shape of typed blocks.
type DefaultBlockRegistry struct{}

func NewDefaultBlockRegistry() *DefaultBlockRegistry {
	return &DefaultBlockRegistry{}
}

var defaultBlockTypes = map[string]struct{}{
	"text":          {},
	"media":         {},
	"map":           {},
	"canvas":        {},
	"timeline":      {},
	"relationTree":  {},
	"table":         {},
	"note":          {},
	"notes":         {},
	"embed":         {},
	"cardReference": {},
}

func (r *DefaultBlockRegistry) Validate(blockType string, data map[string]any) []FieldError {
	if _, ok := defaultBlockTypes[blockType]; !ok {
		return []FieldError{{Field: "type", Message: "Content block type is not registered."}}
	}
	if data == nil {
		return []FieldError{{Field: "data", Message: "Content block data must be an object."}}
	}
	switch blockType {
	case "text":
		text, hasText := data["text"]
		content, hasContent := data["content"]
		if !hasText && !hasContent {
			return []FieldError{{Field: "data.text", Message: "Text blocks require a text value."}}
		}
		check := func(value any, field string) *FieldError {
			typed, ok := value.(string)
			if !ok {
				return &FieldError{Field: field, Message: "Text block content must be a string."}
			}
			if utf8.RuneCountInString(typed) > 200000 {
				return &FieldError{Field: field, Message: "Text block content is too long."}
			}
			return nil
		}
		if hasText {
			if err := check(text, "data.text"); err != nil {
				return []FieldError{*err}
			}
		}
		if hasContent {
			if err := check(content, "data.content"); err != nil {
				return []FieldError{*err}
			}
		}
	case "media":
		mediaID, ok := data["mediaId"].(string)
		if !ok || strings.TrimSpace(mediaID) == "" {
			return []FieldError{{Field: "data.mediaId", Message: "Media blocks require a mediaId."}}
		}
		if !validateUUID(strings.TrimSpace(mediaID)) {
			return []FieldError{{Field: "data.mediaId", Message: "Media blocks require a valid mediaId UUID."}}
		}
	case "cardReference":
		cardID, ok := data["cardId"].(string)
		if !ok || strings.TrimSpace(cardID) == "" {
			return []FieldError{{Field: "data.cardId", Message: "Card reference blocks require a cardId."}}
		}
		if !validateUUID(strings.TrimSpace(cardID)) {
			return []FieldError{{Field: "data.cardId", Message: "Card reference blocks require a valid cardId UUID."}}
		}
	case "table":
		if rows, exists := data["rows"]; exists {
			if _, ok := rows.([]any); !ok {
				return []FieldError{{Field: "data.rows", Message: "Table block rows must be an array."}}
			}
		}
	}
	return nil
}

var _ BlockRegistry = (*DefaultBlockRegistry)(nil)

func formatBlockError(index int, err FieldError) FieldError {
	prefix := fmt.Sprintf("contentBlocks[%d]", index)
	if err.Field == "" {
		return FieldError{Field: prefix, Message: err.Message}
	}
	return FieldError{Field: prefix + "." + err.Field, Message: err.Message}
}
