package media

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxNameLength         = 200
	maxTags               = 20
	maxTagLength          = 50
	maxQueryLength        = 200
	pageDefaultLimit      = 25
	pageMaximumLimit      = 100
	maxImagePixels        = int64(40_000_000)
	maxThumbnailEdge      = 512
	defaultThumbnailJPEGQ = 85
	maxUploadFormOverhead = int64(2 * 1024 * 1024)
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

func normalizeName(raw string) string {
	return strings.TrimSpace(raw)
}

func validateName(name string, field string) *FieldError {
	if name == "" {
		return &FieldError{Field: field, Message: "Name is required."}
	}
	if utf8.RuneCountInString(name) > maxNameLength {
		return &FieldError{Field: field, Message: fmt.Sprintf("Name must be at most %d characters.", maxNameLength)}
	}
	return nil
}

// normalizeTags trims, lowercases, deduplicates, sorts, and validates tags.
func normalizeTags(raw []string) ([]string, []FieldError) {
	fields := make([]FieldError, 0)
	if len(raw) > maxTags {
		fields = append(fields, FieldError{
			Field:   "tags",
			Message: fmt.Sprintf("Tags must contain at most %d items.", maxTags),
		})
		return []string{}, fields
	}
	seen := make(map[string]struct{}, len(raw))
	result := make([]string, 0, len(raw))
	for index, item := range raw {
		tag := strings.ToLower(strings.TrimSpace(item))
		if tag == "" {
			fields = append(fields, FieldError{
				Field:   fmt.Sprintf("tags[%d]", index),
				Message: "Tag must not be empty.",
			})
			continue
		}
		if utf8.RuneCountInString(tag) > maxTagLength {
			fields = append(fields, FieldError{
				Field:   fmt.Sprintf("tags[%d]", index),
				Message: fmt.Sprintf("Tag must be at most %d characters.", maxTagLength),
			})
			continue
		}
		if _, exists := seen[tag]; exists {
			continue
		}
		seen[tag] = struct{}{}
		result = append(result, tag)
	}
	sort.Strings(result)
	return result, fields
}

func normalizeFilterTags(raw []string) ([]string, []FieldError) {
	fields := make([]FieldError, 0)
	seen := make(map[string]struct{}, len(raw))
	result := make([]string, 0, len(raw))
	for _, item := range raw {
		tag := strings.ToLower(strings.TrimSpace(item))
		if tag == "" {
			fields = append(fields, FieldError{
				Field:   "tag",
				Message: "Tag filter must not be empty.",
			})
			continue
		}
		if utf8.RuneCountInString(tag) > maxTagLength {
			fields = append(fields, FieldError{
				Field:   "tag",
				Message: fmt.Sprintf("Tag filter must be at most %d characters.", maxTagLength),
			})
			continue
		}
		if _, exists := seen[tag]; exists {
			continue
		}
		seen[tag] = struct{}{}
		result = append(result, tag)
	}
	return result, fields
}

func cleanOriginalFilename(raw string) string {
	filename := strings.ReplaceAll(raw, "\\", "/")
	if index := strings.LastIndex(filename, "/"); index >= 0 {
		filename = filename[index+1:]
	}
	filename = strings.TrimSpace(filename)
	if filename == "" || filename == "." || filename == ".." {
		filename = "image"
	}
	runes := []rune(filename)
	if len(runes) > maxNameLength {
		filename = string(runes[:maxNameLength])
	}
	return filename
}

type precondition struct {
	wildcard bool
	versions []int
}

func (p precondition) matches(version int) bool {
	if p.wildcard {
		return true
	}
	for _, candidate := range p.versions {
		if candidate == version {
			return true
		}
	}
	return false
}

func parseRequiredIfMatch(raw, resource string) (precondition, *ServiceError) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return precondition{}, preconditionRequired(resource)
	}
	result := precondition{versions: make([]int, 0, 1)}
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		part = strings.TrimPrefix(part, "W/")
		part = strings.TrimSpace(part)
		part = strings.Trim(part, "\"")
		if part == "*" {
			result.wildcard = true
			continue
		}
		version, err := strconv.Atoi(part)
		if err != nil || version < 1 {
			return precondition{}, badRequest("invalid_if_match", "If-Match header must contain a valid "+resource+" version ETag.")
		}
		result.versions = append(result.versions, version)
	}
	if !result.wildcard && len(result.versions) == 0 {
		return precondition{}, badRequest("invalid_if_match", "If-Match header must contain a valid "+resource+" version ETag.")
	}
	return result, nil
}

func encodeAssetCursor(asset MediaAsset) string {
	raw := strconv.FormatInt(asset.CreatedAt.UTC().UnixNano(), 10) + "|" + asset.ID
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeAssetCursor(cursor string) (int64, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, "", err
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 2 {
		return 0, "", fmt.Errorf("invalid cursor")
	}
	nanos, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || !validateUUID(parts[1]) {
		return 0, "", fmt.Errorf("invalid cursor")
	}
	return nanos, normalizeID(parts[1]), nil
}

func isAfterAssetCursor(asset MediaAsset, cursorNanos int64, cursorID string) bool {
	nanos := asset.CreatedAt.UTC().UnixNano()
	if nanos != cursorNanos {
		return nanos < cursorNanos
	}
	return normalizeID(asset.ID) > cursorID
}

func usageBlockIDValue(blockID *string) string {
	if blockID == nil {
		return ""
	}
	return normalizeID(*blockID)
}

func compareUsage(left, right MediaUsage) int {
	if left.ResourceType != right.ResourceType {
		return strings.Compare(left.ResourceType, right.ResourceType)
	}
	if left.ResourceID != right.ResourceID {
		return strings.Compare(left.ResourceID, right.ResourceID)
	}
	if left.Role != right.Role {
		return strings.Compare(left.Role, right.Role)
	}
	return strings.Compare(usageBlockIDValue(left.BlockID), usageBlockIDValue(right.BlockID))
}

type usageCursor struct {
	ResourceType string
	ResourceID   string
	Role         string
	BlockID      string
}

func encodeUsageCursor(usage MediaUsage) string {
	raw := usage.ResourceType + "|" + usage.ResourceID + "|" + usage.Role + "|" + usageBlockIDValue(usage.BlockID)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeUsageCursor(cursor string) (usageCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return usageCursor{}, err
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 4 {
		return usageCursor{}, fmt.Errorf("invalid cursor")
	}
	if !validateUUID(parts[1]) || (parts[3] != "" && !validateUUID(parts[3])) {
		return usageCursor{}, fmt.Errorf("invalid cursor")
	}
	return usageCursor{
		ResourceType: parts[0],
		ResourceID:   normalizeID(parts[1]),
		Role:         parts[2],
		BlockID:      normalizeID(parts[3]),
	}, nil
}

func isAfterUsageCursor(usage MediaUsage, cursor usageCursor) bool {
	left := MediaUsage{ResourceType: cursor.ResourceType, ResourceID: cursor.ResourceID, Role: cursor.Role}
	if cursor.BlockID != "" {
		value := cursor.BlockID
		left.BlockID = &value
	}
	return compareUsage(usage, left) > 0
}
