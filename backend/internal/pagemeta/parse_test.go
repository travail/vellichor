package pagemeta

import (
	"net/url"
	"strings"
	"testing"
)

func mustParseURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestNormalize(t *testing.T) {
	tests := []struct {
		in   string
		max  int
		want string
	}{
		{"a\x00b", 10, "ab"}, // Postgres rejects NUL in text
		{"a\x1fb\x7fc", 10, "abc"},
		{"  a \n\t b  ", 10, "a b"},
		{"a\xffb", 10, "a�b"},
		{"abcdef", 3, "abc"},
		{"ab cd", 3, "ab"}, // no trailing space after the cut
		{"あいうえお", 3, "あいう"},
		{"", 3, ""},
	}
	for _, tt := range tests {
		if got := normalize(tt.in, tt.max); got != tt.want {
			t.Errorf("normalize(%q, %d) = %q, want %q", tt.in, tt.max, got, tt.want)
		}
	}
}

func TestParse(t *testing.T) {
	long := strings.Repeat("あ", 300)
	tests := []struct {
		name        string
		contentType string
		doc         string
		want        Meta
	}{
		{
			name: "og preferred over standard tags",
			doc: `<html><head><title>Plain</title>
				<meta name="description" content="plain desc">
				<meta property="og:title" content="OG title">
				<meta property="og:description" content="OG desc">
				<link rel="icon" href="/fav.png"></head><body></body></html>`,
			want: Meta{Title: "OG title", Description: "OG desc", FaviconURL: "https://example.com/fav.png"},
		},
		{
			name: "title and meta description only",
			doc:  `<head><title>  Hello   World </title><meta name="Description" content="d"></head>`,
			want: Meta{Title: "Hello World", Description: "d"},
		},
		{
			name: "og tags given with name attribute and any case",
			doc:  `<head><META NAME="OG:TITLE" CONTENT="Upper"></head>`,
			want: Meta{Title: "Upper"},
		},
		{
			name: "empty og falls back to standard",
			doc:  `<head><meta property="og:title" content="  "><title>Fallback</title></head>`,
			want: Meta{Title: "Fallback"},
		},
		{
			name: "shortcut icon, relative to the page",
			doc:  `<head><link rel="shortcut icon" href="../img/f.ico"></head>`,
			want: Meta{FaviconURL: "https://example.com/img/f.ico"},
		},
		{
			name: "apple-touch-icon is not a favicon",
			doc:  `<head><link rel="apple-touch-icon" href="/a.png"><link rel="mask-icon" href="/m.svg"></head>`,
			want: Meta{},
		},
		{
			name: "first icon wins",
			doc:  `<head><link rel="icon" href="/1.png"><link rel="icon" href="/2.png"></head>`,
			want: Meta{FaviconURL: "https://example.com/1.png"},
		},
		{
			name: "data URI favicon dropped",
			doc:  `<head><link rel="icon" href="data:image/png;base64,AAAA"></head>`,
			want: Meta{},
		},
		{
			name: "javascript favicon dropped",
			doc:  `<head><link rel="icon" href="javascript:alert(1)"></head>`,
			want: Meta{},
		},
		{
			name: "protocol-relative favicon keeps the page scheme",
			doc:  `<head><link rel="icon" href="//cdn.example.net/f.png"></head>`,
			want: Meta{FaviconURL: "https://cdn.example.net/f.png"},
		},
		{
			name: "too long favicon dropped",
			doc:  `<head><link rel="icon" href="/` + strings.Repeat("a", 2100) + `"></head>`,
			want: Meta{},
		},
		{
			name: "tags after head are ignored",
			doc:  `<head><title>T</title></head><body><meta name="description" content="late"><title>Late</title></body>`,
			want: Meta{Title: "T"},
		},
		{
			name: "no head element: stops at body",
			doc:  `<title>T</title><body><meta property="og:title" content="late"></body>`,
			want: Meta{Title: "T"},
		},
		{
			name: "entities are decoded",
			doc:  `<head><title>A &amp; B &lt;c&gt;</title></head>`,
			want: Meta{Title: "A & B <c>"},
		},
		{
			// The HTML tokenizer turns NUL into U+FFFD before normalize sees it.
			name: "NUL never reaches the result, control characters are removed, whitespace collapsed",
			doc:  "<head><title>a\x00b\x01c\n\td e</title></head>",
			want: Meta{Title: "a�bc d e"},
		},
		{
			name:        "invalid UTF-8 is replaced",
			contentType: "text/html; charset=utf-8",
			doc:         "<head><title>a\xffb</title></head>",
			want:        Meta{Title: "a�b"},
		},
		{
			name: "title cut to 255 runes",
			doc:  `<head><title>` + long + `</title></head>`,
			want: Meta{Title: strings.Repeat("あ", 255)},
		},
		{
			name: "description cut to 1000 runes",
			doc:  `<head><meta name="description" content="` + strings.Repeat("x", 1500) + `"></head>`,
			want: Meta{Description: strings.Repeat("x", 1000)},
		},
		{
			name:        "Shift_JIS from the header",
			contentType: "text/html; charset=Shift_JIS",
			// "日本語" in Shift_JIS.
			doc:  "<head><title>\x93\xfa\x96\x7b\x8c\xea</title></head>",
			want: Meta{Title: "日本語"},
		},
		{
			name: "charset from a meta tag",
			doc:  "<head><meta charset=\"shift_jis\"><title>\x93\xfa\x96\x7b\x8c\xea</title></head>",
			want: Meta{Title: "日本語"},
		},
		{
			name: "nothing found",
			doc:  `<html><head></head><body>hi</body></html>`,
			want: Meta{},
		},
		{
			name: "truncated document still yields what was read",
			doc:  `<head><title>T</title><meta name="description" content="unterminated`,
			want: Meta{Title: "T"},
		},
	}
	base := mustParseURL(t, "https://example.com/dir/page")
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ct := tt.contentType
			if ct == "" {
				ct = "text/html"
			}
			got, err := parse(strings.NewReader(tt.doc), ct, base)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if got != tt.want {
				t.Errorf("parse = %+v, want %+v", got, tt.want)
			}
		})
	}
}
