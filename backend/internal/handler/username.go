package handler

import (
	"fmt"
	"strings"
)

const (
	// minNameLength and maxNameLength bound the length of a new user name, in
	// characters. maxNameLength is well within users.name (VARCHAR(50)).
	minNameLength = 3
	maxNameLength = 30
)

// reservedNames are user names that cannot be taken: the first path segments
// of the API and names that are likely to be used by the service itself.
var reservedNames = map[string]struct{}{
	"admin": {}, "api": {}, "auth": {}, "bookmarks": {}, "signin": {},
	"signup": {}, "signout": {}, "login": {}, "logout": {}, "settings": {},
	"me": {}, "users": {}, "user": {}, "tags": {}, "health": {},
	"static": {}, "public": {}, "root": {}, "support": {}, "www": {},
}

// ValidateUsername reports why name cannot be the name of a new user, or nil.
//
// A valid name is made of lowercase ASCII letters, digits, "-" and "_" only
// (all unreserved URL characters, so it can be used as is in the path of
// GET /bookmarks/@{username}), is minNameLength to maxNameLength characters
// long, starts and ends with a letter or a digit, and is not reserved.
// Uppercase letters are rejected rather than folded, so that the exact-match
// uniqueness of users.name is also a case-insensitive one.
func ValidateUsername(name string) error {
	if name == "" {
		return fmt.Errorf("must not be empty")
	}
	// The character check comes before the length check: once it has passed,
	// the name is ASCII, so len(name) is the number of characters and the
	// length message is accurate (a Japanese name is reported for its
	// characters, not for its byte count).
	for i := 0; i < len(name); i++ {
		if !isNameChar(name[i]) {
			return fmt.Errorf("may contain only lowercase letters, digits, '-' and '_'")
		}
	}
	if n := len(name); n < minNameLength || n > maxNameLength {
		return fmt.Errorf("must be %d to %d characters long", minNameLength, maxNameLength)
	}
	if !isAlnum(name[0]) || !isAlnum(name[len(name)-1]) {
		return fmt.Errorf("must start and end with a lowercase letter or a digit")
	}
	if _, ok := reservedNames[name]; ok {
		return fmt.Errorf("must not be a reserved name")
	}
	return nil
}

func isAlnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9'
}

func isNameChar(c byte) bool {
	return isAlnum(c) || c == '-' || c == '_'
}

// normalizeUsername turns an arbitrary string into a candidate for a user
// name: it is lowercased, every run of characters a name cannot hold becomes a
// single "-", the edges are stripped of "-" and "_", and the result is cut to
// maxNameLength characters (and stripped again). The result may still not
// pass ValidateUsername (it can be empty, too short or reserved).
func normalizeUsername(s string) string {
	var b strings.Builder
	pendingDash := false
	for _, r := range strings.ToLower(s) {
		if r < 0x80 && isNameChar(byte(r)) {
			if pendingDash {
				b.WriteByte('-')
				pendingDash = false
			}
			b.WriteByte(byte(r))
			continue
		}
		pendingDash = true
	}
	return trimNameEdges(truncateRunes(strings.Trim(b.String(), "-_"), maxNameLength))
}

func trimNameEdges(s string) string {
	return strings.Trim(s, "-_")
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
