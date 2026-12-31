package bookmarkhtml

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	t.Run("parses nested folders, TAGS, dates, and descriptions", func(t *testing.T) {
		input := `<!DOCTYPE NETSCAPE-Bookmark-file-1>
<META HTTP-EQUIV="Content-Type" CONTENT="text/html; charset=UTF-8">
<TITLE>Bookmarks</TITLE>
<H1>Bookmarks</H1>
<DL><p>
    <DT><A HREF="https://example.com/root" ADD_DATE="1700000000" LAST_MODIFIED="1700000100" TAGS="go, web, go">Root &amp; Co</A>
    <DD>Root description
    <DT><H3 ADD_DATE="1690000000">Dev</H3>
    <DD>Folder description should be ignored
    <DL><p>
        <DT><A HREF="https://example.com/dev" ADD_DATE="1700000200" TAGS="backend,Dev">Dev Link</A>
        <DD>Dev description
        <DT><H3>Go</H3>
        <DL><p>
            <DT><A HREF="https://go.dev/">The Go Programming Language</A>
        </DL><p>
    </DL><p>
    <DT><A HREF="https://example.com/after">After Folder</A>
</DL><p>`

		got, err := Parse(strings.NewReader(input))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if len(got) != 4 {
			t.Fatalf("len(got) = %d, want 4: %+v", len(got), got)
		}

		if got[0].URL != "https://example.com/root" ||
			got[0].Title != "Root & Co" ||
			got[0].Description != "Root description" ||
			!slices.Equal(got[0].Tags, []string{"go", "web"}) ||
			!got[0].AddedAt.Equal(time.Unix(1700000000, 0).UTC()) ||
			!got[0].ModifiedAt.Equal(time.Unix(1700000100, 0).UTC()) {
			t.Errorf("got[0] = %+v", got[0])
		}

		if got[1].URL != "https://example.com/dev" ||
			got[1].Description != "Dev description" ||
			!slices.Equal(got[1].Tags, []string{"Dev", "backend"}) {
			t.Errorf("got[1] = %+v", got[1])
		}

		if got[2].URL != "https://go.dev/" ||
			!slices.Equal(got[2].Tags, []string{"Dev", "Go"}) ||
			!got[2].AddedAt.IsZero() ||
			!got[2].ModifiedAt.IsZero() {
			t.Errorf("got[2] = %+v", got[2])
		}

		if got[3].URL != "https://example.com/after" || len(got[3].Tags) != 0 {
			t.Errorf("got[3] = %+v", got[3])
		}
	})

	t.Run("handles sibling DL without double-pushing pendingFolder and extra closing DL", func(t *testing.T) {
		input := `<DL><p>
  <DT><H3>OnlyOnce</H3>
  <DL><p>
    <DT><A HREF="https://example.com/1">One</A>
  </DL><p>
  <DL><p>
    <DT><A HREF="https://example.com/2">Two</A>
  </DL><p>
</DL></DL></DL>`

		got, err := Parse(strings.NewReader(input))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if len(got) != 2 {
			t.Fatalf("len(got) = %d, want 2", len(got))
		}
		if !slices.Equal(got[0].Tags, []string{"OnlyOnce"}) {
			t.Errorf("got[0].Tags = %v, want [OnlyOnce]", got[0].Tags)
		}
		if len(got[1].Tags) != 0 {
			t.Errorf("got[1].Tags = %v, want empty", got[1].Tags)
		}
	})

	t.Run("folder DD does not overwrite preceding bookmark description", func(t *testing.T) {
		input := `<DL><p>
  <DT><A HREF="https://example.com/1">One</A>
  <DD>Bookmark desc
  <DT><H3>Folder</H3>
  <DD>Folder desc
  <DL><p></DL><p>
</DL><p>`
		got, err := Parse(strings.NewReader(input))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if len(got) != 1 || got[0].Description != "Bookmark desc" {
			t.Fatalf("got = %+v, want single entry with 'Bookmark desc'", got)
		}
	})

	t.Run("ignores anchors without HREF and invalid dates", func(t *testing.T) {
		input := `<DL><DT><A>NoHref</A><DT><A HREF="https://example.com/ok" ADD_DATE="notanumber" LAST_MODIFIED="-5">OK</A></DL>`
		got, err := Parse(strings.NewReader(input))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if len(got) != 1 {
			t.Fatalf("len(got) = %d, want 1", len(got))
		}
		if !got[0].AddedAt.IsZero() || !got[0].ModifiedAt.IsZero() {
			t.Errorf("dates should be zero: %+v", got[0])
		}
	})

	t.Run("keeps parent folder tag across nested DL without H3 and resets pendingFolder on A", func(t *testing.T) {
		input := `<DL><p>
  <DT><H3>Work</H3>
  <DL><p>
    <DL><p><DT><A HREF="https://example.com/inner">Inner</A></DL><p>
    <DT><A HREF="https://example.com/sibling">Sibling</A>
  </DL><p>
  <DT><H3>Orphan</H3>
  <DT><A HREF="https://example.com/after-orphan">AfterOrphan</A>
  <DL><p><DT><A HREF="https://example.com/later">Later</A></DL><p>
</DL><p>`
		got, err := Parse(strings.NewReader(input))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if len(got) != 4 {
			t.Fatalf("len(got) = %d, want 4: %+v", len(got), got)
		}
		if !slices.Equal(got[0].Tags, []string{"Work"}) {
			t.Errorf("got[0].Tags = %v, want [Work]", got[0].Tags)
		}
		if !slices.Equal(got[1].Tags, []string{"Work"}) {
			t.Errorf("got[1].Tags = %v, want [Work]", got[1].Tags)
		}
		if len(got[2].Tags) != 0 {
			t.Errorf("got[2].Tags = %v, want empty", got[2].Tags)
		}
		if len(got[3].Tags) != 0 {
			t.Errorf("got[3].Tags = %v, want empty (Orphan must not leak)", got[3].Tags)
		}
	})

	t.Run("round-trips Write output", func(t *testing.T) {
		in := []Entry{
			{
				URL:         "https://example.com/a?x=1&y=2",
				Title:       "Title <1>",
				Description: "Line one & two",
				Tags:        []string{"go", "web"},
				AddedAt:     time.Unix(1700000000, 0).UTC(),
				ModifiedAt:  time.Unix(1700000100, 0).UTC(),
			},
			{
				URL:        "https://example.com/b",
				Title:      "B",
				Tags:       []string{"a,b"},
				AddedAt:    time.Unix(1700000200, 0).UTC(),
				ModifiedAt: time.Unix(1700000300, 0).UTC(),
			},
		}
		var buf bytes.Buffer
		if err := Write(&buf, in); err != nil {
			t.Fatalf("Write: %v", err)
		}
		got, err := Parse(&buf)
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if len(got) != 2 {
			t.Fatalf("len(got) = %d, want 2", len(got))
		}
		if got[0].URL != in[0].URL || got[0].Title != in[0].Title || got[0].Description != in[0].Description || !slices.Equal(got[0].Tags, in[0].Tags) {
			t.Errorf("got[0] = %+v, want %+v", got[0], in[0])
		}
		if got[1].URL != in[1].URL || !slices.Equal(got[1].Tags, []string{"a b"}) {
			t.Errorf("got[1] = %+v", got[1])
		}
	})
}
