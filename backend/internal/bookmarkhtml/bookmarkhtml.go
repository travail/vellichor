// Package bookmarkhtml writes bookmarks in the Netscape Bookmark file format,
// the HTML dialect that browsers import and export. It depends on neither the
// database nor HTTP, so that a reader for the same format can live next to it.
package bookmarkhtml

import (
	"bufio"
	"fmt"
	"html"
	"io"
	"strings"
	"time"
)

// Entry is one bookmark to write.
type Entry struct {
	URL         string
	Title       string // empty means "no title"; the URL is shown instead
	Description string
	Tags        []string
	AddedAt     time.Time
	ModifiedAt  time.Time
}

// Write writes entries as a flat Netscape bookmark file, in the given order.
// Tags go to the TAGS attribute rather than to folders, so that a bookmark with
// several tags is not duplicated into several folders on import.
func Write(w io.Writer, entries []Entry) error {
	bw := bufio.NewWriter(w)

	bw.WriteString("<!DOCTYPE NETSCAPE-Bookmark-file-1>\n")
	bw.WriteString("<!-- This is an automatically generated file. It will be read and overwritten. DO NOT EDIT! -->\n")
	bw.WriteString("<META HTTP-EQUIV=\"Content-Type\" CONTENT=\"text/html; charset=UTF-8\">\n")
	bw.WriteString("<TITLE>Bookmarks</TITLE>\n")
	bw.WriteString("<H1>Bookmarks</H1>\n")
	bw.WriteString("<DL><p>\n")
	for _, e := range entries {
		writeEntry(bw, e)
	}
	bw.WriteString("</DL><p>\n")

	return bw.Flush()
}

func writeEntry(bw *bufio.Writer, e Entry) {
	title := e.Title
	if strings.TrimSpace(title) == "" {
		title = e.URL
	}

	fmt.Fprintf(bw, "    <DT><A HREF=\"%s\" ADD_DATE=\"%d\" LAST_MODIFIED=\"%d\"",
		html.EscapeString(e.URL), e.AddedAt.Unix(), e.ModifiedAt.Unix())
	if tags := exportTags(e.Tags); len(tags) > 0 {
		fmt.Fprintf(bw, " TAGS=\"%s\"", html.EscapeString(strings.Join(tags, ",")))
	}
	fmt.Fprintf(bw, ">%s</A>\n", html.EscapeString(title))

	if desc := strings.TrimSpace(e.Description); desc != "" {
		fmt.Fprintf(bw, "    <DD>%s\n", html.EscapeString(desc))
	}
}

// exportTags prepares tag names for the comma separated TAGS attribute. A comma
// inside a name would be read as a separator, so it becomes a space. The
// replacement can leave a name blank, padded, or equal to another one ("a,b"
// and "a b"), so names are trimmed, blanks dropped, and duplicates dropped,
// keeping the first occurrence in the given order.
func exportTags(names []string) []string {
	seen := make(map[string]struct{}, len(names))
	out := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.TrimSpace(strings.ReplaceAll(name, ",", " "))
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out
}
