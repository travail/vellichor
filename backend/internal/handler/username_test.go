package handler

import (
	"strings"
	"testing"
)

func TestValidateUsername(t *testing.T) {
	valid := []string{
		"abc",
		"alice",
		"alice-smith",
		"alice_smith",
		"a1b",
		"123",
		"a-b-c",
		"a__b",
		strings.Repeat("a", maxNameLength),
	}
	for _, name := range valid {
		if err := ValidateUsername(name); err != nil {
			t.Errorf("ValidateUsername(%q) = %v, want nil", name, err)
		}
	}

	invalid := map[string]string{
		"empty":                "",
		"blank":                "   ",
		"one character":        "a",
		"two characters":       "ab",
		"31 characters":        strings.Repeat("a", maxNameLength+1),
		"uppercase":            "Alice",
		"uppercase inside":     "aliCe",
		"space":                "alice smith",
		"leading space":        " alice",
		"trailing newline":     "alice\n",
		"slash":                "alice/smith",
		"at sign":              "@alice",
		"dot":                  "alice.smith",
		"percent":              "alice%2Fsmith",
		"japanese":             "山田太郎",
		"non-ASCII letter":     "café",
		"emoji":                "alice😀",
		"control character":    "alice\x00smith",
		"leading hyphen":       "-alice",
		"leading underscore":   "_alice",
		"trailing hyphen":      "alice-",
		"trailing underscore":  "alice_",
		"only separators":      "---",
		"reserved":             "admin",
		"reserved api path":    "bookmarks",
		"reserved placeholder": "user",
	}
	for desc, name := range invalid {
		if err := ValidateUsername(name); err == nil {
			t.Errorf("%s: ValidateUsername(%q) = nil, want an error", desc, name)
		}
	}
}

// The reason is checked in a fixed order, so that a name is reported for its
// real problem (a Japanese name of 11 characters is 33 bytes, but its problem
// is its characters, not its length).
func TestValidateUsernameReason(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", "must not be empty"},
		{"11 Japanese characters (33 bytes)", strings.Repeat("あ", 11), "may contain only lowercase letters, digits, '-' and '_'"},
		{"too short", "ab", "must be 3 to 30 characters long"},
		{"too long", strings.Repeat("a", 31), "must be 3 to 30 characters long"},
		{"leading hyphen", "-alice", "must start and end with a lowercase letter or a digit"},
		{"reserved", "admin", "must not be a reserved name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateUsername(tt.in)
			if err == nil || err.Error() != tt.want {
				t.Errorf("ValidateUsername(%q) = %v, want %q", tt.in, err, tt.want)
			}
		})
	}
}

// A reserved name written with an uppercase letter or a stray character could
// never match a name that passes the character check, so it would be a dead
// entry. (Names shorter than minNameLength, such as "me", are rejected by the
// length check anyway; they stay listed so the list reads as the full set.)
func TestReservedNamesAreWellFormed(t *testing.T) {
	for name := range reservedNames {
		for i := 0; i < len(name); i++ {
			if !isNameChar(name[i]) {
				t.Errorf("reserved name %q contains %q, which a name cannot hold", name, name[i])
			}
		}
	}
}

func TestNormalizeUsername(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"already valid", "alice", "alice"},
		{"lowercased", "Alice", "alice"},
		{"trimmed", "  Alice  ", "alice"},
		{"spaces become a hyphen", "Alice Smith", "alice-smith"},
		{"a run of invalid characters becomes one hyphen", "a !? b", "a-b"},
		{"separators at the edges are stripped", "--_alice_--", "alice"},
		{"non-ASCII only", "山田太郎", ""},
		{"non-ASCII between ASCII", "ab山田cd", "ab-cd"},
		{"dots", "Taro.Yamada", "taro-yamada"},
		{"only symbols", "!!!", ""},
		{"empty", "", ""},
		{"cut to 30 characters", strings.Repeat("a", 60), strings.Repeat("a", 30)},
		{"stripped again after the cut", strings.Repeat("a", 29) + "-b", strings.Repeat("a", 29)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalizeUsername(tt.in); got != tt.want {
				t.Errorf("normalizeUsername(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// Whatever comes in, a result that is long enough and not reserved must be a
// valid name; normalization never produces a name that only looks fine.
func TestNormalizeUsernameIsValidWhenUsable(t *testing.T) {
	inputs := []string{
		"Alice Smith", "  x  ", "ÀÉÎ", "a\x00b", "名前 name 名前", "UPPER_lower-123",
		strings.Repeat("ab ", 40), "_" + strings.Repeat("a", 40) + "_", "😀😀😀abc😀😀😀",
	}
	for _, in := range inputs {
		got := normalizeUsername(in)
		if got == "" {
			continue
		}
		if len(got) >= minNameLength {
			if _, reserved := reservedNames[got]; reserved {
				continue
			}
			if err := ValidateUsername(got); err != nil {
				t.Errorf("normalizeUsername(%q) = %q is not valid: %v", in, got, err)
			}
		}
	}
}
