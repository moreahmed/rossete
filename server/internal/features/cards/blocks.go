package cards

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"sort"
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
	allowed := map[string][]string{
		"text": {"text", "content"}, "note": {"text"}, "notes": {"text"},
		"media": {"mediaId", "caption"}, "cardReference": {"cardId"}, "table": {"rows"},
		"embed": {"url"}, "map": {"config"}, "canvas": {"config"}, "timeline": {"config"}, "relationTree": {"config"},
	}
	keys := make([]string, 0, len(data))
	for key := range data {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		known := false
		for _, candidate := range allowed[blockType] {
			if key == candidate {
				known = true
				break
			}
		}
		if !known {
			return []FieldError{{Field: "data." + key, Message: "Unknown field for this block type."}}
		}
	}
	if fields := validateSafeBlockValue(data, "data"); len(fields) > 0 {
		return fields
	}
	switch blockType {
	case "text", "note", "notes":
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
		if caption, exists := data["caption"]; exists {
			if _, ok := caption.(string); !ok {
				return []FieldError{{Field: "data.caption", Message: "Caption must be a string."}}
			}
		}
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
		} else {
			return []FieldError{{Field: "data.rows", Message: "Table rows are required."}}
		}
	case "embed":
		raw, ok := data["url"].(string)
		parsed, err := url.Parse(raw)
		if !ok || err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil {
			return []FieldError{{Field: "data.url", Message: "Embed URL must be an absolute HTTP or HTTPS URL."}}
		}
	case "map", "canvas", "timeline", "relationTree":
		if _, ok := data["config"].(map[string]any); !ok {
			return []FieldError{{Field: "data.config", Message: "Configuration must be an object."}}
		}
	}
	return nil
}

var executableMarkup = regexp.MustCompile(`(?i)<\s*/?\s*[a-z!][^>]*>|(?:javascript|vbscript|data)\s*:`)

func validateSafeBlockValue(value any, path string) []FieldError {
	switch typed := value.(type) {
	case string:
		if executableMarkup.MatchString(typed) {
			return []FieldError{{Field: path, Message: "Executable markup and unsafe URLs are not allowed."}}
		}
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			lower := strings.ToLower(key)
			if lower == "html" || lower == "innerhtml" || lower == "srcdoc" || lower == "script" || (strings.HasPrefix(lower, "on") && len(lower) > 2) {
				return []FieldError{{Field: path + "." + key, Message: "Executable fields are not allowed."}}
			}
			if fields := validateSafeBlockValue(typed[key], path+"."+key); len(fields) > 0 {
				return fields
			}
		}
	case []any:
		for i, entry := range typed {
			if fields := validateSafeBlockValue(entry, fmt.Sprintf("%s[%d]", path, i)); len(fields) > 0 {
				return fields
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
