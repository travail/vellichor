package service

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgtype"
)

const (
	// maxEmailLength is the length limit of users.email (VARCHAR(255)), counted in runes.
	maxEmailLength = 255

	// minNameLength and maxNameLength bound the length of a new user name, in
	// characters. maxNameLength is well within users.name (VARCHAR(50)).
	minNameLength = 3
	maxNameLength = 30

	// minPasswordLength is the shortest password a new user can choose, in
	// characters (Unicode code points).
	minPasswordLength = 12
	// maxPasswordBytes is the most bcrypt hashes: GenerateFromPassword fails on
	// a longer password. It counts bytes, not characters.
	maxPasswordBytes = 72

	// maxTagNameLength is the length limit of tags.name (VARCHAR(100)), counted in runes.
	maxTagNameLength = 100
	// maxNoteLength is the length limit of bookmarks.note, counted in runes.
	maxNoteLength = 2000
	// maxCustomTitleLength is the length limit of bookmarks.custom_title, counted in runes.
	maxCustomTitleLength = 255
	// maxCustomDescriptionLength is the length limit of bookmarks.custom_description, counted in runes.
	maxCustomDescriptionLength = 1000
	// maxURLLength is the byte length limit of pages.url.
	maxURLLength = 2048
	// maxDomainLength is the length limit of the domain filter, counted in runes.
	maxDomainLength = 255
	// maxTagsPerBookmark is the maximum number of tags allowed on a bookmark.
	maxTagsPerBookmark = 50
)

// reservedNames are user names that cannot be taken: the first path segments
// of the API and names that are likely to be used by the service itself.
var reservedNames = map[string]struct{}{
	"admin": {}, "api": {}, "auth": {}, "bookmarks": {}, "signin": {},
	"signup": {}, "signout": {}, "login": {}, "logout": {}, "settings": {},
	"me": {}, "users": {}, "user": {}, "tags": {}, "health": {},
	"static": {}, "public": {}, "root": {}, "support": {}, "www": {},
}

// likeEscaper escapes the characters that are special in a LIKE pattern, so
// that a search term matches literally. A single pass is required: escaping
// the backslash in a separate step would also escape the ones added for % and _.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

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
// characters before normalizing it, then enforces maxEmailLength.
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

// ValidateUsername reports why name cannot be the name of a new user, or nil.
func ValidateUsername(name string) error {
	if name == "" {
		return fmt.Errorf("must not be empty")
	}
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

// NormalizeUsername turns an arbitrary string into a candidate for a user name.
func NormalizeUsername(s string) string {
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

// ValidatePassword reports why password cannot be the password of a new user,
// or nil. Only the length is checked; no mix of character classes is required.
// It is for sign-up only. Sign-in must not call it.
func ValidatePassword(password string) error {
	if utf8.RuneCountInString(password) < minPasswordLength {
		return fmt.Errorf("must be at least %d characters long", minPasswordLength)
	}
	if len(password) > maxPasswordBytes {
		return fmt.Errorf("must be at most %d bytes long", maxPasswordBytes)
	}
	return nil
}

// trackingQueryParams are exact query parameter keys stripped during URL
// normalization (compared in lowercase). Keys starting with "utm_" are also
// stripped.
var trackingQueryParams = map[string]struct{}{
	"fbclid":  {},
	"gclid":   {},
	"gbraid":  {},
	"wbraid":  {},
	"msclkid": {},
	"mc_cid":  {},
	"mc_eid":  {},
	"yclid":   {},
	"igshid":  {},
	"_ga":     {},
	"_gl":     {},
}

func isTrackingQueryParam(key string) bool {
	lower := strings.ToLower(key)
	if strings.HasPrefix(lower, "utm_") {
		return true
	}
	_, ok := trackingQueryParams[lower]
	return ok
}

// normalizeBookmarkURLLegacy applies the pre-#173 (#147) normalization rules:
// rejecting non-http(s) schemes, empty hosts, and any userinfo, lowercasing
// scheme and host, dropping empty or default ports (:80 / :443), keeping IPv6
// brackets well-formed, and stripping fragments. It is kept so lookups against
// existing unmigrated pages rows remain backward compatible.
func normalizeBookmarkURLLegacy(raw url.URL) (url.URL, error) {
	u := raw
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return url.URL{}, errors.New("url must be an absolute http or https URL")
	}
	host := strings.ToLower(u.Hostname())
	if u.Host == "" || host == "" {
		return url.URL{}, errors.New("url must be an absolute http or https URL")
	}
	if u.User != nil {
		return url.URL{}, errors.New("url must not contain userinfo")
	}
	u.Scheme = scheme
	defaultPort := "80"
	if scheme == "https" {
		defaultPort = "443"
	}
	port := u.Port()
	switch {
	case port != "" && port != defaultPort:
		u.Host = net.JoinHostPort(host, port)
	case strings.Contains(host, ":"):
		u.Host = "[" + host + "]"
	default:
		u.Host = host
	}
	u.Fragment = ""
	u.RawFragment = ""
	return u, nil
}

// normalizeBookmarkURL validates and normalizes an http(s) bookmark URL.
// On top of normalizeBookmarkURLLegacy, it strips known tracking query
// parameters, stabilizes query parameter ordering, and normalizes trailing
// slashes.
func normalizeBookmarkURL(raw url.URL) (url.URL, error) {
	u, err := normalizeBookmarkURLLegacy(raw)
	if err != nil {
		return url.URL{}, err
	}

	if u.RawQuery == "" {
		u.ForceQuery = false
	} else if parsedQuery, err := url.ParseQuery(u.RawQuery); err == nil {
		u.ForceQuery = false
		for key := range parsedQuery {
			if isTrackingQueryParam(key) {
				delete(parsedQuery, key)
			}
		}
		if len(parsedQuery) == 0 {
			u.RawQuery = ""
		} else {
			u.RawQuery = parsedQuery.Encode()
		}
	}

	if u.RawPath == "" {
		trimmed := strings.TrimRight(u.Path, "/")
		if trimmed == "" {
			u.Path = "/"
		} else {
			u.Path = trimmed
		}
	} else {
		trimmedRaw := strings.TrimRight(u.RawPath, "/")
		if trimmedRaw == "" {
			u.Path = "/"
			u.RawPath = ""
		} else {
			n := len(u.RawPath) - len(trimmedRaw)
			if n > 0 && n <= len(u.Path) {
				u.Path = u.Path[:len(u.Path)-n]
			}
			u.RawPath = trimmedRaw
		}
	}

	return u, nil
}

// toggleTrailingSlash returns a copy of u with its trailing slash toggled
// while preserving percent-encoded slashes in RawPath.
func toggleTrailingSlash(raw url.URL) url.URL {
	u := raw
	if u.RawPath != "" {
		if strings.HasSuffix(u.RawPath, "/") {
			trimmedRaw := strings.TrimRight(u.RawPath, "/")
			if trimmedRaw == "" {
				u.Path = "/"
				u.RawPath = ""
			} else {
				n := len(u.RawPath) - len(trimmedRaw)
				if n > 0 && n <= len(u.Path) {
					u.Path = u.Path[:len(u.Path)-n]
				}
				u.RawPath = trimmedRaw
			}
		} else {
			u.Path += "/"
			u.RawPath += "/"
		}
		return u
	}

	switch u.Path {
	case "":
		u.Path = "/"
	case "/":
		u.Path = ""
	default:
		if strings.HasSuffix(u.Path, "/") {
			u.Path = strings.TrimRight(u.Path, "/")
			if u.Path == "" {
				u.Path = "/"
			}
		} else {
			u.Path += "/"
		}
	}
	return u
}

// bookmarkLookupURLs returns deduplicated candidate URL strings in stable
// order covering normalized, legacy (#147), and their trailing-slash variants
// so unmigrated rows differing only by a trailing slash are treated as identical.
func bookmarkLookupURLs(legacy, normalized url.URL) []string {
	normToggled := toggleTrailingSlash(normalized)
	legacyToggled := toggleTrailingSlash(legacy)
	candidates := []string{
		normalized.String(),
		legacy.String(),
		normToggled.String(),
		legacyToggled.String(),
	}
	seen := make(map[string]struct{}, len(candidates))
	out := make([]string, 0, len(candidates))
	for _, c := range candidates {
		if _, ok := seen[c]; ok {
			continue
		}
		seen[c] = struct{}{}
		out = append(out, c)
	}
	return out
}

// textOrNull maps the empty string to NULL, the way pages and bookmarks store "none".
func textOrNull(s string) pgtype.Text {
	return pgtype.Text{String: s, Valid: s != ""}
}

// normalizeRate validates an optional 1..5 rating and converts it to a
// nullable SMALLINT matching bookmarks.rate CHECK (rate >= 1 AND rate <= 5).
func normalizeRate(rate *int) (pgtype.Int2, error) {
	if rate == nil {
		return pgtype.Int2{}, nil
	}
	if *rate < 1 || *rate > 5 {
		return pgtype.Int2{}, errors.New("rate must be between 1 and 5")
	}
	return pgtype.Int2{Int16: int16(*rate), Valid: true}, nil
}

// normalizeNote converts the note of a request to the value stored in
// bookmarks.note.
func normalizeNote(note *string) (pgtype.Text, error) {
	return normalizeMultilineText("note", note, maxNoteLength)
}

// normalizeCustomTitle converts a customTitle override to the value stored in
// bookmarks.custom_title. Control characters (including newlines and tabs) are rejected.
func normalizeCustomTitle(title *string) (pgtype.Text, error) {
	if title == nil {
		return pgtype.Text{}, nil
	}
	s := strings.TrimSpace(*title)
	if utf8.RuneCountInString(s) > maxCustomTitleLength {
		return pgtype.Text{}, fmt.Errorf("customTitle must be at most %d characters", maxCustomTitleLength)
	}
	if strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return pgtype.Text{}, errors.New("customTitle must not contain control characters")
	}
	return textOrNull(s), nil
}

// normalizeCustomDescription converts a customDescription override to the value
// stored in bookmarks.custom_description. Newlines and tabs are allowed.
func normalizeCustomDescription(desc *string) (pgtype.Text, error) {
	return normalizeMultilineText("customDescription", desc, maxCustomDescriptionLength)
}

func normalizeMultilineText(field string, value *string, maxLen int) (pgtype.Text, error) {
	if value == nil {
		return pgtype.Text{}, nil
	}
	s := strings.TrimSpace(*value)
	if utf8.RuneCountInString(s) > maxLen {
		return pgtype.Text{}, fmt.Errorf("%s must be at most %d characters", field, maxLen)
	}
	isForbidden := func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t'
	}
	if strings.IndexFunc(s, isForbidden) >= 0 {
		return pgtype.Text{}, fmt.Errorf("%s must not contain control characters", field)
	}
	return textOrNull(s), nil
}

// normalizeSingleTagName trims surrounding whitespace, rejects empty names,
// enforces maxTagNameLength, and forbids control characters.
func normalizeSingleTagName(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", errors.New("tag name must be valid UTF-8")
	}
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", errors.New("tag name must not be empty")
	}
	if utf8.RuneCountInString(name) > maxTagNameLength {
		return "", fmt.Errorf("tag name must be at most %d characters", maxTagNameLength)
	}
	if strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", errors.New("tag name must not contain control characters")
	}
	return name, nil
}

// normalizeTagNames trims each name, drops empty ones and duplicates, and
// returns the rest sorted.
func normalizeTagNames(names []string) ([]string, error) {
	if len(names) > maxTagsPerBookmark {
		return nil, fmt.Errorf("at most %d tags are allowed", maxTagsPerBookmark)
	}
	seen := make(map[string]struct{}, len(names))
	out := make([]string, 0, len(names))
	for _, raw := range names {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		name, err := normalizeSingleTagName(raw)
		if err != nil {
			return nil, err
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

// normalizeFilterTagNames validates each tag name before trimming (rejecting
// invalid UTF-8 and control characters including whitespace-only control chars),
// drops blank items and duplicates, and returns the remaining tag names sorted.
func normalizeFilterTagNames(names []string) ([]string, error) {
	if len(names) > maxTagsPerBookmark {
		return nil, fmt.Errorf("at most %d tags are allowed", maxTagsPerBookmark)
	}
	seen := make(map[string]struct{}, len(names))
	out := make([]string, 0, len(names))
	for _, raw := range names {
		if !utf8.ValidString(raw) || strings.IndexFunc(raw, unicode.IsControl) >= 0 {
			return nil, errors.New("tag name must be valid UTF-8 without control characters")
		}
		if strings.TrimSpace(raw) == "" {
			continue
		}
		name, err := normalizeSingleTagName(raw)
		if err != nil {
			return nil, err
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}
