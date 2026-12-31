package bookmarkhtml

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func render(t *testing.T, entries []Entry) string {
	t.Helper()
	var buf bytes.Buffer
	if err := Write(&buf, entries); err != nil {
		t.Fatalf("Write: %v", err)
	}
	return buf.String()
}

func TestWrite(t *testing.T) {
	added := time.Unix(1700000000, 0)
	modified := time.Unix(1700000100, 0)

	t.Run("writes the file skeleton for no entries", func(t *testing.T) {
		got := render(t, nil)
		for _, want := range []string{
			"<!DOCTYPE NETSCAPE-Bookmark-file-1>",
			`CONTENT="text/html; charset=UTF-8"`,
			"<TITLE>Bookmarks</TITLE>",
			"<H1>Bookmarks</H1>",
			"<DL><p>",
			"</DL><p>",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("output lacks %q:\n%s", want, got)
			}
		}
		if strings.Contains(got, "<DT>") {
			t.Errorf("output has an entry for an empty list:\n%s", got)
		}
	})

	t.Run("writes URL, dates, title, tags and description", func(t *testing.T) {
		got := render(t, []Entry{{
			URL:         "https://example.com/a",
			Title:       "Example",
			Description: "About it",
			Tags:        []string{"go", "web"},
			AddedAt:     added,
			ModifiedAt:  modified,
		}})
		want := `    <DT><A HREF="https://example.com/a" ADD_DATE="1700000000" LAST_MODIFIED="1700000100" TAGS="go,web">Example</A>` + "\n" +
			"    <DD>About it\n"
		if !strings.Contains(got, want) {
			t.Errorf("output lacks entry %q:\n%s", want, got)
		}
	})

	t.Run("omits TAGS and DD when there are none", func(t *testing.T) {
		got := render(t, []Entry{{URL: "https://example.com/", Title: "T", AddedAt: added, ModifiedAt: modified}})
		if strings.Contains(got, "TAGS=") {
			t.Errorf("output has TAGS for an entry without tags:\n%s", got)
		}
		if strings.Contains(got, "<DD>") {
			t.Errorf("output has DD for an entry without description:\n%s", got)
		}
	})

	t.Run("falls back to the URL for a missing or blank title", func(t *testing.T) {
		for _, title := range []string{"", "  \t"} {
			got := render(t, []Entry{{URL: "https://example.com/x", Title: title, AddedAt: added, ModifiedAt: modified}})
			if !strings.Contains(got, ">https://example.com/x</A>") {
				t.Errorf("title %q: link text is not the URL:\n%s", title, got)
			}
		}
	})

	t.Run("escapes HTML in every field", func(t *testing.T) {
		got := render(t, []Entry{{
			URL:         `https://example.com/?a=1&b="2"`,
			Title:       `<script>alert(1)</script> & "q"`,
			Description: "<b>bold</b>",
			Tags:        []string{`<t>"`},
			AddedAt:     added,
			ModifiedAt:  modified,
		}})
		for _, bad := range []string{"<script>", "<b>bold", `"2"`, "<t>"} {
			if strings.Contains(got, bad) {
				t.Errorf("output contains unescaped %q:\n%s", bad, got)
			}
		}
		for _, want := range []string{
			`HREF="https://example.com/?a=1&amp;b=&#34;2&#34;"`,
			"&lt;script&gt;alert(1)&lt;/script&gt; &amp; &#34;q&#34;",
			"&lt;b&gt;bold&lt;/b&gt;",
			`TAGS="&lt;t&gt;&#34;"`,
		} {
			if !strings.Contains(got, want) {
				t.Errorf("output lacks %q:\n%s", want, got)
			}
		}
	})

	t.Run("keeps the given order", func(t *testing.T) {
		got := render(t, []Entry{
			{URL: "https://example.com/1", AddedAt: added, ModifiedAt: modified},
			{URL: "https://example.com/2", AddedAt: added, ModifiedAt: modified},
		})
		if strings.Index(got, "example.com/1") > strings.Index(got, "example.com/2") {
			t.Errorf("entries are out of order:\n%s", got)
		}
	})
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestWriteReturnsWriteError(t *testing.T) {
	// More entries than the internal buffer holds, so the error also surfaces
	// before the final flush.
	entries := make([]Entry, 200)
	for i := range entries {
		entries[i] = Entry{URL: "https://example.com/" + strings.Repeat("x", 50)}
	}
	for _, n := range []int{0, len(entries)} {
		if err := Write(failingWriter{}, entries[:n]); err == nil {
			t.Errorf("Write with %d entries to a failing writer returned nil", n)
		}
	}
}

func TestExportTags(t *testing.T) {
	tests := []struct {
		name string
		in   []string
		want []string
	}{
		{"plain names stay", []string{"a", "b"}, []string{"a", "b"}},
		{"a lone comma is dropped", []string{","}, []string{}},
		{"a leading comma is trimmed", []string{",foo"}, []string{"foo"}},
		{"a comma inside becomes a space", []string{"a,b"}, []string{"a b"}},
		{"names equal after replacement collapse", []string{"a b", "a,b"}, []string{"a b"}},
		{"order of first occurrences is kept", []string{"b", "a,", "b ", "a"}, []string{"b", "a"}},
		{"nil gives no tags", nil, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := exportTags(tt.in); !slices.Equal(got, tt.want) {
				t.Errorf("exportTags(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestWriteOmitsTAGSWhenEveryTagVanishes(t *testing.T) {
	got := render(t, []Entry{{URL: "https://example.com/", Tags: []string{",", " , "}}})
	if strings.Contains(got, "TAGS=") {
		t.Errorf("output has TAGS although every tag name is blank after replacement:\n%s", got)
	}
}

func TestWriterStreaming(t *testing.T) {
	added := time.Unix(1700000000, 0)
	modified := time.Unix(1700000100, 0)
	entries := []Entry{
		{URL: "https://example.com/1", Title: "One", Tags: []string{"a"}, AddedAt: added, ModifiedAt: modified},
		{URL: "https://example.com/2", Title: "Two", Description: "Desc", AddedAt: added, ModifiedAt: modified},
	}

	var streamBuf bytes.Buffer
	hw := NewWriter(&streamBuf)
	for _, e := range entries {
		if err := hw.WriteEntry(e); err != nil {
			t.Fatalf("WriteEntry: %v", err)
		}
	}
	if err := hw.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	want := render(t, entries)
	if streamBuf.String() != want {
		t.Errorf("stream output mismatch:\ngot:\n%s\nwant:\n%s", streamBuf.String(), want)
	}

	t.Run("stops writing after first error and surfaces it on Close", func(t *testing.T) {
		fw := failingWriter{}
		w := NewWriter(fw)
		var firstErr error
		for range 200 {
			err := w.WriteEntry(Entry{URL: "https://example.com/" + strings.Repeat("x", 50)})
			if err != nil {
				firstErr = err
				break
			}
		}
		if firstErr == nil {
			t.Fatal("expected WriteEntry to return error once buffer flushes to failing writer")
		}
		if err := w.WriteEntry(Entry{URL: "https://example.com/after"}); !errors.Is(err, firstErr) {
			t.Errorf("subsequent WriteEntry err = %v, want %v", err, firstErr)
		}
		if err := w.Close(); !errors.Is(err, firstErr) {
			t.Errorf("Close err = %v, want %v", err, firstErr)
		}
	})
}
