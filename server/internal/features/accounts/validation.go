package accounts

import (
	"fmt"
	"net/mail"
	"net/url"
	"strings"
	"unicode/utf8"
)

const (
	maxEmailLength       = 320
	maxDisplayNameLength = 100
	maxAvatarURLLength   = 2048
	maxQueryLength       = 200
	maxReasonLength      = 500
	minPasswordLength    = 12
	maxPasswordLength    = 128
)

// normalizeEmail trims surrounding whitespace and lower-cases the address.
func normalizeEmail(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func validateEmail(email string) string {
	if email == "" {
		return "Email is required."
	}
	if len(email) > maxEmailLength {
		return fmt.Sprintf("Email must be at most %d characters.", maxEmailLength)
	}
	if strings.ContainsAny(email, " \t\r\n<>") {
		return "Email must be a valid email address."
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || addr.Name != "" {
		return "Email must be a valid email address."
	}
	at := strings.LastIndex(email, "@")
	if at <= 0 || at == len(email)-1 || !strings.Contains(email[at+1:], ".") {
		return "Email must be a valid email address."
	}
	if strings.HasPrefix(email[at+1:], ".") || strings.HasSuffix(email[at+1:], ".") ||
		strings.Contains(email[at+1:], "..") {
		return "Email must be a valid email address."
	}
	return ""
}

func validateDisplayName(name string) string {
	if name == "" {
		return "Display name is required."
	}
	if utf8.RuneCountInString(name) > maxDisplayNameLength {
		return fmt.Sprintf("Display name must be at most %d characters.", maxDisplayNameLength)
	}
	return ""
}

func validateAvatarURL(raw string) string {
	if len(raw) > maxAvatarURLLength {
		return fmt.Sprintf("Avatar URL must be at most %d characters.", maxAvatarURLLength)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "Avatar URL must be a valid absolute URL."
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "Avatar URL must use http or https."
	}
	if strings.ContainsAny(raw, " \t\r\n") {
		return "Avatar URL must not contain whitespace."
	}
	return ""
}

func validatePassword(password string) string {
	if password == "" {
		return "Password is required."
	}
	count := utf8.RuneCountInString(password)
	if count < minPasswordLength {
		return fmt.Sprintf("Password must be at least %d characters.", minPasswordLength)
	}
	if count > maxPasswordLength {
		return fmt.Sprintf("Password must be at most %d characters.", maxPasswordLength)
	}
	return ""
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
