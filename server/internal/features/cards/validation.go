package cards

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
	"math"
	"strings"
	"unicode/utf8"
)

const (
	maxCardNameLength       = 200
	maxAliasLength          = 100
	maxAliases              = 50
	maxQueryLength          = 200
	maxContentBlocks        = 100
	maxProperties           = 200
	maxBlockTypeLength      = 100
	maxTypeNameLength       = 120
	maxPropertyKeyLength    = 100
	maxPropertyLabelLength  = 120
	maxPropertyOptionLength = 120
	maxPropertyDefinitions  = 200
	maxPropertyOptions      = 100
	maxSubtypes             = 100
	maxSubtypeNameLength    = 120
	pageDefaultLimit        = 25
	pageMaximumLimit        = 100
	IdempotencyRetention    = 24 * 60 * 60 * 1_000_000_000 // 24h
)

func validateUUID(raw string) bool {
	if len(raw) != 36 {
		return false
	}
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
				return false
			}
		}
	}
	return true
}

func normalizeID(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("generate uuid: %v", err))
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func validateCardName(name string) string {
	if name == "" {
		return "Name is required."
	}
	if utf8.RuneCountInString(name) > maxCardNameLength {
		return fmt.Sprintf("Name must be at most %d characters.", maxCardNameLength)
	}
	return ""
}

func normalizeAliases(raw []string) ([]string, []FieldError) {
	aliases := make([]string, 0, len(raw))
	fields := make([]FieldError, 0)
	if len(raw) > maxAliases {
		fields = append(fields, FieldError{
			Field:   "aliases",
			Message: fmt.Sprintf("Aliases must contain at most %d items.", maxAliases),
		})
		return aliases, fields
	}
	seen := make(map[string]int, len(raw))
	for index, item := range raw {
		alias := norm.NFC.String(strings.TrimSpace(item))
		if alias == "" {
			fields = append(fields, FieldError{
				Field:   fmt.Sprintf("aliases[%d]", index),
				Message: "Alias must not be empty.",
			})
			continue
		}
		if utf8.RuneCountInString(alias) > maxAliasLength {
			fields = append(fields, FieldError{
				Field:   fmt.Sprintf("aliases[%d]", index),
				Message: fmt.Sprintf("Alias must be at most %d characters.", maxAliasLength),
			})
			continue
		}
		key := aliasKey(alias)
		if previous, exists := seen[key]; exists {
			fields = append(fields, FieldError{
				Field:   fmt.Sprintf("aliases[%d]", index),
				Message: fmt.Sprintf("Alias duplicates aliases[%d] within this Card.", previous),
			})
			continue
		}
		seen[key] = index
		aliases = append(aliases, alias)
	}
	return aliases, fields
}

func validateCoverImage(cover *CoverImage) []FieldError {
	if cover == nil {
		return nil
	}
	fields := make([]FieldError, 0)
	cover.MediaID = normalizeID(cover.MediaID)
	if !validateUUID(cover.MediaID) {
		fields = append(fields, FieldError{Field: "coverImage.mediaId", Message: "Media ID must be a valid UUID."})
	}
	switch cover.Rotation {
	case 0, 90, 180, 270:
	default:
		fields = append(fields, FieldError{Field: "coverImage.rotation", Message: "Rotation must be 0, 90, 180, or 270."})
	}
	if cover.Crop != nil {
		crop := cover.Crop
		if crop.X == nil || crop.Y == nil || crop.Width == nil || crop.Height == nil {
			fields = append(fields, FieldError{Field: "coverImage.crop", Message: "Crop requires x, y, width, and height."})
		}
		validateRange := func(field string, value *float64, min float64, exclusiveMin bool, max float64) {
			if value == nil {
				return
			}
			if math.IsNaN(*value) || math.IsInf(*value, 0) ||
				*value < min || (exclusiveMin && *value <= min) || *value > max {
				message := fmt.Sprintf("Crop value must be between %v and %v.", min, max)
				if exclusiveMin {
					message = fmt.Sprintf("Crop value must be greater than %v and at most %v.", min, max)
				}
				fields = append(fields, FieldError{Field: field, Message: message})
			}
		}
		validateRange("coverImage.crop.x", crop.X, 0, false, 1)
		validateRange("coverImage.crop.y", crop.Y, 0, false, 1)
		validateRange("coverImage.crop.width", crop.Width, 0, true, 1)
		validateRange("coverImage.crop.height", crop.Height, 0, true, 1)
		if crop.X != nil && crop.Width != nil && *crop.X+*crop.Width > 1 {
			fields = append(fields, FieldError{Field: "coverImage.crop.width", Message: "Crop rectangle exceeds the image bounds."})
		}
		if crop.Y != nil && crop.Height != nil && *crop.Y+*crop.Height > 1 {
			fields = append(fields, FieldError{Field: "coverImage.crop.height", Message: "Crop rectangle exceeds the image bounds."})
		}
	}
	return fields
}

func aliasKey(value string) string {
	return cases.Fold().String(norm.NFC.String(strings.TrimSpace(value)))
}

func validateAliasName(aliases []string, name string) []FieldError {
	var fields []FieldError
	for index, alias := range aliases {
		if aliasKey(alias) == aliasKey(name) {
			fields = append(fields, FieldError{Field: fmt.Sprintf("aliases[%d]", index), Message: "Alias must differ from the Card name."})
		}
	}
	return fields
}

func validateCardTypeName(name string) string {
	if name == "" {
		return "Name is required."
	}
	if utf8.RuneCountInString(name) > maxTypeNameLength {
		return fmt.Sprintf("Name must be at most %d characters.", maxTypeNameLength)
	}
	return ""
}

func validateCardTemplateName(name string) string {
	if name == "" {
		return "Name is required."
	}
	if utf8.RuneCountInString(name) > maxTypeNameLength {
		return fmt.Sprintf("Name must be at most %d characters.", maxTypeNameLength)
	}
	return ""
}

func validateSubtypeNames(subtypes []CardSubtype) []FieldError {
	fields := make([]FieldError, 0)
	seen := make(map[string]int, len(subtypes))
	for index, subtype := range subtypes {
		key := strings.ToLower(strings.TrimSpace(subtype.Name))
		if previous, exists := seen[key]; exists {
			fields = append(fields, FieldError{
				Field:   fmt.Sprintf("subtypes[%d].name", index),
				Message: fmt.Sprintf("Subtype name duplicates subtypes[%d] within this Card type.", previous),
			})
			continue
		}
		seen[key] = index
	}
	return fields
}

func validatePropertyDefinitions(definitions []CardPropertyDefinition) ([]CardPropertyDefinition, []FieldError) {
	fields := make([]FieldError, 0)
	normalized := make([]CardPropertyDefinition, 0, len(definitions))
	if len(definitions) > maxPropertyDefinitions {
		fields = append(fields, FieldError{
			Field:   "propertyDefinitions",
			Message: fmt.Sprintf("A Card type may define at most %d properties.", maxPropertyDefinitions),
		})
		return normalized, fields
	}
	seenKeys := make(map[string]int, len(definitions))
	for index, definition := range definitions {
		prefix := fmt.Sprintf("propertyDefinitions[%d]", index)
		definition.Key = strings.TrimSpace(definition.Key)
		definition.Label = strings.TrimSpace(definition.Label)
		if definition.Key == "" {
			fields = append(fields, FieldError{Field: prefix + ".key", Message: "Property key is required."})
		} else if utf8.RuneCountInString(definition.Key) > maxPropertyKeyLength {
			fields = append(fields, FieldError{Field: prefix + ".key", Message: fmt.Sprintf("Property key must be at most %d characters.", maxPropertyKeyLength)})
		}
		keyLower := strings.ToLower(definition.Key)
		if definition.Key != "" {
			if previous, exists := seenKeys[keyLower]; exists {
				fields = append(fields, FieldError{Field: prefix + ".key", Message: fmt.Sprintf("Property key duplicates propertyDefinitions[%d].key.", previous)})
			} else {
				seenKeys[keyLower] = index
			}
		}
		if definition.Label == "" {
			fields = append(fields, FieldError{Field: prefix + ".label", Message: "Property label is required."})
		} else if utf8.RuneCountInString(definition.Label) > maxPropertyLabelLength {
			fields = append(fields, FieldError{Field: prefix + ".label", Message: fmt.Sprintf("Property label must be at most %d characters.", maxPropertyLabelLength)})
		}
		switch definition.Kind {
		case PropertyKindText, PropertyKindNumber, PropertyKindDateTime, PropertyKindBoolean, PropertyKindOption, PropertyKindCardReference:
		default:
			fields = append(fields, FieldError{Field: prefix + ".kind", Message: "Property kind is not supported."})
		}
		if definition.Kind == PropertyKindOption {
			if len(definition.Options) == 0 {
				fields = append(fields, FieldError{Field: prefix + ".options", Message: "Option properties require at least one option."})
			} else if len(definition.Options) > maxPropertyOptions {
				fields = append(fields, FieldError{Field: prefix + ".options", Message: fmt.Sprintf("Option properties may define at most %d options.", maxPropertyOptions)})
			} else {
				normalizedOptions := make([]string, 0, len(definition.Options))
				seenOptions := make(map[string]int, len(definition.Options))
				for optionIndex, option := range definition.Options {
					option = strings.TrimSpace(option)
					optionField := fmt.Sprintf("%s.options[%d]", prefix, optionIndex)
					if option == "" {
						fields = append(fields, FieldError{Field: optionField, Message: "Option must not be empty."})
						continue
					}
					if utf8.RuneCountInString(option) > maxPropertyOptionLength {
						fields = append(fields, FieldError{Field: optionField, Message: fmt.Sprintf("Option must be at most %d characters.", maxPropertyOptionLength)})
						continue
					}
					optionKey := strings.ToLower(option)
					if previous, exists := seenOptions[optionKey]; exists {
						fields = append(fields, FieldError{Field: optionField, Message: fmt.Sprintf("Option duplicates options[%d].", previous)})
						continue
					}
					seenOptions[optionKey] = optionIndex
					normalizedOptions = append(normalizedOptions, option)
				}
				definition.Options = normalizedOptions
			}
		} else {
			if len(definition.Options) > 0 {
				fields = append(fields, FieldError{Field: prefix + ".options", Message: "Options are only valid for option properties."})
			}
			definition.Options = nil
		}
		normalized = append(normalized, definition)
	}
	return normalized, fields
}

func normalizePropertyValue(value any) any {
	switch typed := value.(type) {
	case json.Number:
		if number, err := typed.Float64(); err == nil {
			return number
		}
		return typed
	case map[string]any:
		normalized := make(map[string]any, len(typed))
		for key, entry := range typed {
			normalized[key] = normalizePropertyValue(entry)
		}
		return normalized
	case []any:
		normalized := make([]any, len(typed))
		for index, entry := range typed {
			normalized[index] = normalizePropertyValue(entry)
		}
		return normalized
	default:
		return value
	}
}
