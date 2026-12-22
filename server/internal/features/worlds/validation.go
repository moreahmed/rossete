package worlds

import (
	"crypto/rand"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxNameLength        = 120
	maxDescriptionLength = 2000
	maxGenreLength       = 100
	maxQueryLength       = 200
)

var accentColorPattern = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

func validateName(name string) string {
	if name == "" {
		return "Name is required."
	}
	if utf8.RuneCountInString(name) > maxNameLength {
		return fmt.Sprintf("Name must be at most %d characters.", maxNameLength)
	}
	return ""
}

func validateDescription(description *string) string {
	if description == nil {
		return ""
	}
	if utf8.RuneCountInString(*description) > maxDescriptionLength {
		return fmt.Sprintf("Description must be at most %d characters.", maxDescriptionLength)
	}
	return ""
}

func validateGenre(genre *string) string {
	if genre == nil {
		return ""
	}
	if utf8.RuneCountInString(*genre) > maxGenreLength {
		return fmt.Sprintf("Genre must be at most %d characters.", maxGenreLength)
	}
	return ""
}

func validateTheme(theme Theme) []FieldError {
	fields := make([]FieldError, 0)
	if theme.colorModeSet || theme.ColorMode != "" {
		switch theme.ColorMode {
		case "light", "dark", "system":
		default:
			fields = append(fields, FieldError{
				Field:   "theme.colorMode",
				Message: "Color mode must be light, dark, or system.",
			})
		}
	}
	if theme.AccentColor != nil && !accentColorPattern.MatchString(*theme.AccentColor) {
		fields = append(fields, FieldError{
			Field:   "theme.accentColor",
			Message: "Accent color must be a six-digit hex color such as #112233.",
		})
	}
	return fields
}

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

// newUUID generates a random RFC 4122 version 4 UUID.
func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("generate uuid: %v", err))
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func cloneTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	value := *t
	return &value
}

func cloneStringPtr(s *string) *string {
	if s == nil {
		return nil
	}
	value := *s
	return &value
}
