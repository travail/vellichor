package handler

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxEmailLength is the length limit of users.email (VARCHAR(255)), counted in runes.
const maxEmailLength = 255

// normalizeEmail trims surrounding whitespace and lowercases an email address
// so that comparisons and stored addresses are case-insensitive.
func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// isCleanEmail reports whether email is valid UTF-8 and contains no control
// characters (including NUL, which PostgreSQL rejects in text parameters).
func isCleanEmail(email string) bool {
	return utf8.ValidString(email) && strings.IndexFunc(email, unicode.IsControl) < 0
}

// validateAndNormalizeEmail checks the raw email for invalid UTF-8 or control
// characters before normalizing it (strings.ToLower replaces invalid UTF-8
// bytes with U+FFFD), then enforces maxEmailLength.
func validateAndNormalizeEmail(raw string) (string, error) {
	if !isCleanEmail(raw) {
		return "", errors.New("email must be valid UTF-8 without control characters")
	}
	email := normalizeEmail(raw)
	if utf8.RuneCountInString(email) > maxEmailLength {
		return "", fmt.Errorf("email must be at most %d characters", maxEmailLength)
	}
	return email, nil
}
