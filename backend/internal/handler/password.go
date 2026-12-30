package handler

import (
	"fmt"
	"unicode/utf8"
)

const (
	// minPasswordLength is the shortest password a new user can choose, in
	// characters (Unicode code points).
	minPasswordLength = 12
	// maxPasswordBytes is the most bcrypt hashes: GenerateFromPassword fails on
	// a longer password. It counts bytes, not characters.
	maxPasswordBytes = 72
)

// ValidatePassword reports why password cannot be the password of a new user,
// or nil. Only the length is checked; no mix of character classes is required.
//
// It is for sign-up only. Sign-in must not call it, so that a password set
// before these limits still works.
//
// The schema in spec/openapi.yaml enforces minLength/maxLength in Unicode code
// points; this check remains the final guard for the 72-byte UTF-8 bcrypt limit
// and returns a descriptive message when exceeded.
func ValidatePassword(password string) error {
	if utf8.RuneCountInString(password) < minPasswordLength {
		return fmt.Errorf("must be at least %d characters long", minPasswordLength)
	}
	if len(password) > maxPasswordBytes {
		return fmt.Errorf("must be at most %d bytes long", maxPasswordBytes)
	}
	return nil
}
