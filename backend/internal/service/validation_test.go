package service

import (
	"net/url"
	"slices"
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
			if got := NormalizeUsername(tt.in); got != tt.want {
				t.Errorf("NormalizeUsername(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestNormalizeUsernameIsValidWhenUsable(t *testing.T) {
	inputs := []string{
		"Alice Smith", "  x  ", "ÀÉÎ", "a\x00b", "名前 name 名前", "UPPER_lower-123",
		strings.Repeat("ab ", 40), "_" + strings.Repeat("a", 40) + "_", "😀😀😀abc😀😀😀",
	}
	for _, in := range inputs {
		got := NormalizeUsername(in)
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

func TestValidatePassword(t *testing.T) {
	const (
		tooShort = "must be at least 12 characters long"
		tooLong  = "must be at most 72 bytes long"
	)
	for name, tc := range map[string]struct {
		password string
		want     string
	}{
		"empty":                   {"", tooShort},
		"11 characters":           {strings.Repeat("a", 11), tooShort},
		"12 characters":           {strings.Repeat("a", 12), ""},
		"11 Japanese characters":  {strings.Repeat("あ", 11), tooShort},
		"12 Japanese characters":  {strings.Repeat("あ", 12), ""},
		"11 emoji":                {strings.Repeat("🔑", 11), tooShort},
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

func TestNormalizeNote(t *testing.T) {
	strPtr := func(s string) *string { return &s }

	tests := []struct {
		name    string
		in      *string
		want    string
		valid   bool
		wantErr bool
	}{
		{name: "nil", in: nil},
		{name: "plain", in: strPtr("read later"), want: "read later", valid: true},
		{name: "surrounding whitespace is removed", in: strPtr(" \n\tmemo \r\n"), want: "memo", valid: true},
		{name: "NEL at the edge is removed", in: strPtr("\u0085memo\u0085"), want: "memo", valid: true},
		{name: "blank is none", in: strPtr(" \n\t "), valid: false},
		{name: "empty is none", in: strPtr(""), valid: false},
		{name: "inner newline and tab are kept", in: strPtr("a\n\tb\r\nc"), want: "a\n\tb\r\nc", valid: true},
		{name: "exactly 2000 runes", in: strPtr(strings.Repeat("あ", 2000)), want: strings.Repeat("あ", 2000), valid: true},
		{name: "2001 runes", in: strPtr(strings.Repeat("あ", 2001)), wantErr: true},
		{name: "NUL", in: strPtr("a\x00b"), wantErr: true},
		{name: "ESC", in: strPtr("a\x1bb"), wantErr: true},
		{name: "DEL", in: strPtr("a\x7fb"), wantErr: true},
		{name: "C1 control", in: strPtr("a\u0090b"), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := normalizeNote(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr = %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if got.Valid != tt.valid || got.String != tt.want {
				t.Errorf("got = %+v, want valid = %v and %q", got, tt.valid, tt.want)
			}
		})
	}
}

func TestNormalizeBookmarkURL(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    string
		wantErr bool
	}{
		{name: "plain https", raw: "https://example.com/path?a=1", want: "https://example.com/path?a=1"},
		{name: "uppercase scheme and host", raw: "HTTPS://EXAMPLE.COM/Path?A=1", want: "https://example.com/Path?A=1"},
		{name: "root without slash", raw: "https://example.com", want: "https://example.com/"},
		{name: "root with multiple slashes", raw: "https://example.com///", want: "https://example.com/"},
		{name: "non-root trailing slash stripped", raw: "https://example.com/path/", want: "https://example.com/path"},
		{name: "non-root multiple trailing slashes stripped", raw: "https://example.com/path///", want: "https://example.com/path"},
		{name: "encoded slash in raw path preserved", raw: "https://example.com/x%2Fy/b%2F", want: "https://example.com/x%2Fy/b%2F"},
		{name: "encoded slash with trailing raw slash stripped", raw: "https://example.com/x%2Fy/b/", want: "https://example.com/x%2Fy/b"},
		{name: "utm params stripped", raw: "https://example.com/path?utm_source=x&utm_medium=social&utm_campaign=launch&id=42", want: "https://example.com/path?id=42"},
		{name: "tracking params stripped case-insensitively", raw: "https://example.com/path?UTM_SOURCE=x&FBCLID=1&gclid=2&gbraid=3&wbraid=4&msclkid=5&mc_cid=6&mc_eid=7&yclid=8&igshid=9&_ga=10&_gl=11&page=2", want: "https://example.com/path?page=2"},
		{name: "only tracking params removed leaves no query", raw: "https://example.com/path/?utm_source=x&fbclid=1", want: "https://example.com/path"},
		{name: "empty force query stripped", raw: "https://example.com/a?", want: "https://example.com/a"},
		{name: "query params sorted and re-encoded", raw: "https://example.com/path?b=two%20words&id=1", want: "https://example.com/path?b=two+words&id=1"},
		{name: "valueless query key normalized", raw: "https://example.com/path?utm_source=x&flag", want: "https://example.com/path?flag="},
		{name: "http default port", raw: "http://example.com:80/path", want: "http://example.com/path"},
		{name: "https default port", raw: "https://example.com:443/path", want: "https://example.com/path"},
		{name: "non-default port kept", raw: "https://example.com:8443/path", want: "https://example.com:8443/path"},
		{name: "http with 443 kept", raw: "http://example.com:443/path", want: "http://example.com:443/path"},
		{name: "empty port dropped", raw: "https://example.com:/path", want: "https://example.com/path"},
		{name: "ipv6 http default port", raw: "http://[::1]:80/path", want: "http://[::1]/path"},
		{name: "ipv6 https default port", raw: "https://[::1]:443/path", want: "https://[::1]/path"},
		{name: "ipv6 non-default port kept", raw: "https://[::1]:8443/path", want: "https://[::1]:8443/path"},
		{name: "fragment stripped", raw: "https://example.com/path?a=1#section", want: "https://example.com/path?a=1"},
		{name: "encoded fragment stripped", raw: "https://example.com/path#frag%20ment", want: "https://example.com/path"},
		{name: "userinfo rejected", raw: "https://user:pass@example.com/", wantErr: true},
		{name: "username only rejected", raw: "https://user@example.com/", wantErr: true},
		{name: "empty userinfo rejected", raw: "https://@example.com/", wantErr: true},
		{name: "javascript scheme rejected", raw: "javascript:alert(1)", wantErr: true},
		{name: "missing host rejected", raw: "https:///path", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parsed, err := url.Parse(tt.raw)
			if err != nil {
				t.Fatalf("url.Parse(%q): %v", tt.raw, err)
			}
			got, err := normalizeBookmarkURL(*parsed)
			if (err != nil) != tt.wantErr {
				t.Fatalf("normalizeBookmarkURL(%q) err = %v, wantErr = %v", tt.raw, err, tt.wantErr)
			}
			if !tt.wantErr && got.String() != tt.want {
				t.Errorf("normalizeBookmarkURL(%q) = %q, want %q", tt.raw, got.String(), tt.want)
			}
		})
	}
}

func TestBookmarkLookupURLs(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want []string
	}{
		{
			name: "root without slash",
			raw:  "https://example.com",
			want: []string{"https://example.com/", "https://example.com"},
		},
		{
			name: "path with trailing slash",
			raw:  "https://example.com/a/",
			want: []string{"https://example.com/a", "https://example.com/a/"},
		},
		{
			name: "encoded slash in raw path preserved",
			raw:  "https://example.com/x%2Fy/b%2F",
			want: []string{"https://example.com/x%2Fy/b%2F", "https://example.com/x%2Fy/b%2F/"},
		},
		{
			name: "tracking param with trailing slash",
			raw:  "https://example.com/a/?utm_source=x",
			want: []string{"https://example.com/a", "https://example.com/a/?utm_source=x", "https://example.com/a/", "https://example.com/a?utm_source=x"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parsed, err := url.Parse(tt.raw)
			if err != nil {
				t.Fatalf("url.Parse(%q): %v", tt.raw, err)
			}
			legacy, err := normalizeBookmarkURLLegacy(*parsed)
			if err != nil {
				t.Fatalf("normalizeBookmarkURLLegacy(%q): %v", tt.raw, err)
			}
			norm, err := normalizeBookmarkURL(*parsed)
			if err != nil {
				t.Fatalf("normalizeBookmarkURL(%q): %v", tt.raw, err)
			}
			got := bookmarkLookupURLs(legacy, norm)
			if !slices.Equal(got, tt.want) {
				t.Errorf("bookmarkLookupURLs(%q) = %v, want %v", tt.raw, got, tt.want)
			}
		})
	}
}

func TestNormalizeRate(t *testing.T) {
	intPtr := func(v int) *int { return &v }
	tests := []struct {
		name      string
		in        *int
		wantValid bool
		wantVal   int16
		wantErr   bool
	}{
		{"nil is null", nil, false, 0, false},
		{"min valid", intPtr(1), true, 1, false},
		{"max valid", intPtr(5), true, 5, false},
		{"zero rejected", intPtr(0), false, 0, true},
		{"negative rejected", intPtr(-1), false, 0, true},
		{"six rejected", intPtr(6), false, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := normalizeRate(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("normalizeRate(%v) err = %v, wantErr %v", tt.in, err, tt.wantErr)
			}
			if !tt.wantErr && (got.Valid != tt.wantValid || got.Int16 != tt.wantVal) {
				t.Errorf("normalizeRate(%v) = %+v, want valid=%v val=%d", tt.in, got, tt.wantValid, tt.wantVal)
			}
		})
	}
}
