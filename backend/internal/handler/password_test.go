package handler

import (
	"strings"
	"testing"
)

func TestValidatePassword(t *testing.T) {
	const (
		tooShort = "must be at least 12 characters long"
		tooLong  = "must be at most 72 bytes long"
	)
	for name, tc := range map[string]struct {
		password string
		want     string // empty: accepted
	}{
		"empty":                   {"", tooShort},
		"11 characters":           {strings.Repeat("a", 11), tooShort},
		"12 characters":           {strings.Repeat("a", 12), ""},
		"11 Japanese characters":  {strings.Repeat("あ", 11), tooShort}, // 33 bytes
		"12 Japanese characters":  {strings.Repeat("あ", 12), ""},
		"11 emoji":                {strings.Repeat("🔑", 11), tooShort}, // 22 UTF-16 units
		"12 spaces":               {strings.Repeat(" ", 12), ""},
		"72 bytes":                {strings.Repeat("a", 72), ""},
		"73 bytes":                {strings.Repeat("a", 73), tooLong},
		"72 bytes, 24 characters": {strings.Repeat("あ", 24), ""},
		"75 bytes, 25 characters": {strings.Repeat("あ", 25), tooLong},
	} {
		var got string
		if err := ValidatePassword(tc.password); err != nil {
			got = err.Error()
		}
		if got != tc.want {
			t.Errorf("%s: ValidatePassword = %q, want %q", name, got, tc.want)
		}
	}
}
