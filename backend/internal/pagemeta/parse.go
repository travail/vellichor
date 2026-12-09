package pagemeta

import (
	"errors"
	"io"
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

const (
	// maxTitleRunes is the limit of pages.title (VARCHAR(255)), counted in
	// characters.
	maxTitleRunes = 255
	// maxDescriptionRunes bounds pages.description, which is TEXT, so a huge
	// meta description is not stored.
	maxDescriptionRunes = 1000
	// maxFaviconURLLength bounds the stored favicon URL.
	maxFaviconURLLength = 2048
)

// parse extracts the metadata from the head of an HTML document. contentType
// is the response's Content-Type header, used to pick the character set, and
// base is the final URL of the response, against which a relative favicon
// href is resolved. A read error after some metadata was found is not
// reported: the head is all that is needed.
func parse(r io.Reader, contentType string, base *url.URL) (Meta, error) {
	body, err := charset.NewReader(r, contentType)
	if err != nil {
		return Meta{}, err
	}

	var ogTitle, docTitle, ogDescription, metaDescription, favicon string
	z := html.NewTokenizer(body)
scan:
	for {
		switch z.Next() {
		case html.ErrorToken:
			break scan
		case html.EndTagToken:
			if name, _ := z.TagName(); string(name) == "head" {
				break scan
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			switch string(name) {
			case "body":
				break scan
			case "title":
				// <title> is RCDATA, so the tokenizer returns its whole content as
				// one text token. Only the first one counts.
				if z.Next() == html.TextToken && docTitle == "" {
					docTitle = string(z.Text())
				}
			case "meta":
				if !hasAttr {
					continue
				}
				attrs := readAttrs(z)
				key := strings.ToLower(attrs["property"])
				if key == "" {
					key = strings.ToLower(attrs["name"])
				}
				content := attrs["content"]
				switch key {
				case "og:title":
					setFirst(&ogTitle, content)
				case "og:description":
					setFirst(&ogDescription, content)
				case "description":
					setFirst(&metaDescription, content)
				}
			case "link":
				if !hasAttr || favicon != "" {
					continue
				}
				attrs := readAttrs(z)
				if hasToken(attrs["rel"], "icon") {
					favicon = resolveFavicon(base, attrs["href"])
				}
			}
		}
	}

	meta := Meta{
		Title:       normalize(first(ogTitle, docTitle), maxTitleRunes),
		Description: normalize(first(ogDescription, metaDescription), maxDescriptionRunes),
		FaviconURL:  favicon,
	}
	if err := z.Err(); err != nil && !errors.Is(err, io.EOF) && meta == (Meta{}) {
		return Meta{}, err
	}
	return meta, nil
}

// readAttrs returns the attributes of the current tag with lower-cased names.
// The first occurrence of a repeated attribute wins, as in browsers.
func readAttrs(z *html.Tokenizer) map[string]string {
	attrs := make(map[string]string)
	for {
		key, val, more := z.TagAttr()
		k := strings.ToLower(string(key))
		if _, seen := attrs[k]; !seen {
			attrs[k] = string(val)
		}
		if !more {
			return attrs
		}
	}
}

// hasToken reports whether the space-separated, case-insensitive list
// contains token. "shortcut icon" therefore matches "icon", while
// "apple-touch-icon" does not.
func hasToken(list, token string) bool {
	return slices.Contains(strings.Fields(strings.ToLower(list)), token)
}

// resolveFavicon resolves href against base and returns it only when it is an
// http or https URL of reasonable length; otherwise it returns "".
func resolveFavicon(base *url.URL, href string) string {
	href = strings.TrimSpace(href)
	if href == "" {
		return ""
	}
	ref, err := url.Parse(href)
	if err != nil {
		return ""
	}
	u := base.ResolveReference(ref)
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	u.User = nil
	u.Fragment = ""
	u.RawFragment = ""
	s := u.String()
	if len(s) > maxFaviconURLLength {
		return ""
	}
	return s
}

func setFirst(dst *string, v string) {
	if *dst == "" {
		*dst = v
	}
}

// first returns a if it has any content after normalization, else b.
func first(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// normalize makes s safe to store: invalid UTF-8 is replaced, whitespace runs
// collapse to one space, other control characters (NUL included, which
// Postgres rejects in text) are dropped, and the result is cut to max runes.
func normalize(s string, max int) string {
	s = strings.ToValidUTF8(s, "�")
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > max {
		s = string([]rune(s)[:max])
	}
	return strings.TrimSpace(s)
}
