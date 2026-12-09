package bookmarkhtml

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// chromeFile is shaped like a Chrome export: two top-level containers, a
// nested folder, and unclosed <DT> and <p> elements.
const chromeFile = `<!DOCTYPE NETSCAPE-Bookmark-file-1>
<!-- This is an automatically generated file.
     It will be read and overwritten.
     DO NOT EDIT! -->
<META HTTP-EQUIV="Content-Type" CONTENT="text/html; charset=UTF-8">
<TITLE>Bookmarks</TITLE>
<H1>Bookmarks</H1>
<DL><p>
    <DT><H3 ADD_DATE="1600000000" LAST_MODIFIED="1600000001" PERSONAL_TOOLBAR_FOLDER="true">Bookmarks bar</H3>
    <DL><p>
        <DT><A HREF="https://example.com/top" ADD_DATE="1600000100" ICON="data:image/png;base64,AAAA">Top &amp; bar</A>
        <DT><H3 ADD_DATE="1600000200">Dev</H3>
        <DL><p>
            <DT><A HREF="https://example.com/dev" ADD_DATE="1600000300">Dev page</A>
            <DT><H3>Go</H3>
            <DL><p>
                <DT><A HREF="https://example.com/go">Go page</A>
            </DL><p>
        </DL><p>
        <DT><A HREF="https://example.com/after">After folders</A>
    </DL><p>
    <DT><H3>Other bookmarks</H3>
    <DL><p>
        <DT><A HREF="https://example.com/other">Other</A>
    </DL><p>
</DL><p>
`

func TestParseChromeLayout(t *testing.T) {
	got, err := Parse(strings.NewReader(chromeFile), 100)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	want := []Bookmark{
		{URL: "https://example.com/top", Title: "Top & bar", AddedAt: time.Unix(1600000100, 0).UTC()},
		{URL: "https://example.com/dev", Title: "Dev page", Tags: []string{"Dev"}, AddedAt: time.Unix(1600000300, 0).UTC()},
		{URL: "https://example.com/go", Title: "Go page", Tags: []string{"Dev", "Go"}},
		{URL: "https://example.com/after", Title: "After folders"},
		{URL: "https://example.com/other", Title: "Other"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Parse =\n%+v\nwant\n%+v", got, want)
	}
}

func TestParseTagsAttributeAndDescription(t *testing.T) {
	// The shape bookmarkhtml.Write produces: flat, TAGS attribute, <DD>.
	in := `<!DOCTYPE NETSCAPE-Bookmark-file-1>
<TITLE>Bookmarks</TITLE>
<H1>Bookmarks</H1>
<DL><p>
    <DT><A HREF="https://example.com/a" ADD_DATE="1600000000" LAST_MODIFIED="1600000009" TAGS="go, web ,,db">A</A>
    <DD>about   A
with a break
    <DT><A HREF="https://example.com/b">https://example.com/b</A>
</DL><p>
`
	got, err := Parse(strings.NewReader(in), 100)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	want := []Bookmark{
		{URL: "https://example.com/a", Title: "A", Description: "about A with a break", Tags: []string{"go", "web", "db"}, AddedAt: time.Unix(1600000000, 0).UTC()},
		{URL: "https://example.com/b", Title: "https://example.com/b"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Parse =\n%+v\nwant\n%+v", got, want)
	}
}

func TestParseFolderTagsComeBeforeTagsAttribute(t *testing.T) {
	in := `<DL><p>
<DT><H3>Menu</H3>
<DL><p>
<DT><H3>Reading</H3>
<DL><p>
<DT><A HREF="https://example.com/x" TAGS="extra">X</A>
</DL><p>
</DL><p>
</DL><p>`
	got, err := Parse(strings.NewReader(in), 10)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(got) != 1 || !reflect.DeepEqual(got[0].Tags, []string{"Reading", "extra"}) {
		t.Errorf("Parse = %+v, want one bookmark tagged [Reading extra]", got)
	}
}

func TestParseFolderDescriptionIsNotABookmarkDescription(t *testing.T) {
	in := `<DL><p>
<DT><A HREF="https://example.com/a">A</A>
<DT><H3>F</H3>
<DD>folder note
<DL><p>
</DL><p>
</DL><p>`
	got, err := Parse(strings.NewReader(in), 10)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(got) != 1 || got[0].Description != "" {
		t.Errorf("Parse = %+v, want one bookmark without a description", got)
	}
}

func TestParseDDBeforeAnyBookmark(t *testing.T) {
	// Must not index into an empty result.
	got, err := Parse(strings.NewReader(`<DL><DD>orphan<DT><A HREF="https://example.com/a">A</A></DL>`), 10)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(got) != 1 || got[0].Description != "" {
		t.Errorf("Parse = %+v", got)
	}
}

func TestParseAddDate(t *testing.T) {
	for _, tc := range []struct {
		attr string
		want time.Time
	}{
		{`ADD_DATE="1600000000"`, time.Unix(1600000000, 0).UTC()},
		{`ADD_DATE=" 1600000000 "`, time.Unix(1600000000, 0).UTC()},
		{`ADD_DATE="0"`, time.Time{}},
		{`ADD_DATE="-5"`, time.Time{}},
		{`ADD_DATE="yesterday"`, time.Time{}},
		{`ADD_DATE="99999999999999999999"`, time.Time{}},
		{``, time.Time{}},
	} {
		in := `<DL><DT><A HREF="https://example.com/a" ` + tc.attr + `>A</A></DL>`
		got, err := Parse(strings.NewReader(in), 10)
		if err != nil || len(got) != 1 {
			t.Fatalf("%s: Parse = %+v, %v", tc.attr, got, err)
		}
		if !got[0].AddedAt.Equal(tc.want) {
			t.Errorf("%s: AddedAt = %v, want %v", tc.attr, got[0].AddedAt, tc.want)
		}
	}
}

func TestParseKeepsWhatItCannotJudge(t *testing.T) {
	in := `<DL>
<DT><A HREF="javascript:alert(1)">bookmarklet</A>
<DT><A>no href</A>
<DT><A HREF="https://example.com/ok"><B>Bold</B> <I>title</I></A>
</DL>`
	got, err := Parse(strings.NewReader(in), 10)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	urls := make([]string, len(got))
	for i, b := range got {
		urls[i] = b.URL
	}
	if want := []string{"javascript:alert(1)", "", "https://example.com/ok"}; !reflect.DeepEqual(urls, want) {
		t.Errorf("URLs = %q, want %q", urls, want)
	}
	if got[2].Title != "Bold title" {
		t.Errorf("Title = %q, want inline markup flattened", got[2].Title)
	}
}

func TestParseInvalidUTF8(t *testing.T) {
	in := "<DL><DT><A HREF=\"https://example.com/a\">bad \xff\xfe bytes</A></DL>"
	got, err := Parse(strings.NewReader(in), 10)
	if err != nil || len(got) != 1 {
		t.Fatalf("Parse = %+v, %v", got, err)
	}
	if !strings.Contains(got[0].Title, "�") || !utf8.ValidString(got[0].Title) {
		t.Errorf("Title = %q, want invalid bytes replaced", got[0].Title)
	}
}

func TestParseUnbalancedClosers(t *testing.T) {
	got, err := Parse(strings.NewReader(`</DL></DL><DL><DT><A HREF="https://example.com/a">A</A></DL></DL>`), 10)
	if err != nil || len(got) != 1 {
		t.Fatalf("Parse = %+v, %v", got, err)
	}
}

func TestParseNoBookmarks(t *testing.T) {
	for _, in := range []string{"", "plain text", "<html><body><p>hello</p></body></html>"} {
		got, err := Parse(strings.NewReader(in), 10)
		if err != nil || len(got) != 0 {
			t.Errorf("Parse(%q) = %+v, %v, want no bookmarks", in, got, err)
		}
	}
}

func TestParseMaxBookmarks(t *testing.T) {
	in := strings.Repeat(`<DT><A HREF="https://example.com/a">A</A>`, 3)

	if got, err := Parse(strings.NewReader(in), 3); err != nil || len(got) != 3 {
		t.Errorf("Parse at the limit = %d bookmarks, %v, want 3, nil", len(got), err)
	}
	if _, err := Parse(strings.NewReader(in), 2); !errors.Is(err, ErrTooManyBookmarks) {
		t.Errorf("Parse over the limit: err = %v, want ErrTooManyBookmarks", err)
	}
}

func TestParseTokenTooLarge(t *testing.T) {
	huge := strings.Repeat("x", 2*maxTokenBytes)

	for name, in := range map[string]string{
		"text":      "<DL><DT><A HREF=\"https://example.com/a\">" + huge + "</A></DL>",
		"attribute": "<DL><DT><A HREF=\"https://example.com/" + huge + "\">A</A></DL>",
		"no markup": huge,
	} {
		if _, err := Parse(strings.NewReader(in), 10); !errors.Is(err, ErrTokenTooLarge) {
			t.Errorf("%s: err = %v, want ErrTokenTooLarge", name, err)
		}
	}
}
