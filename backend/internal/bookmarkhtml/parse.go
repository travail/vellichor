package bookmarkhtml

// This file is the reader for the Netscape Bookmark file format. It works on
// untrusted input (an uploaded file), so it never builds a document tree: it
// walks the token stream with a bounded buffer and keeps only the bookmarks.

import (
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// maxTokenBytes bounds one token (a tag with its attributes, or a run of
// text), so that a file without any markup cannot make the tokenizer buffer
// the whole body as one token.
const maxTokenBytes = 256 << 10

var (
	// ErrTooManyBookmarks is returned by Parse when the input holds more
	// bookmarks than the caller allows.
	ErrTooManyBookmarks = errors.New("bookmarkhtml: too many bookmarks")
	// ErrTokenTooLarge is returned by Parse when a single tag or text run is
	// larger than maxTokenBytes.
	ErrTokenTooLarge = errors.New("bookmarkhtml: token too large")
)

// Bookmark is one <A> element of a bookmark file, as written in the file.
// Nothing is validated: URL may be empty or not a web URL, and Tags may hold
// names the caller cannot store. The caller decides what to do with them.
type Bookmark struct {
	URL         string
	Title       string
	Description string
	// Tags are the names of the folders the bookmark is in (outermost first,
	// without the top-level containers browsers add, such as "Bookmarks bar"),
	// followed by the comma separated values of the TAGS attribute. Names are
	// trimmed; empty ones are dropped.
	Tags []string
	// AddedAt is ADD_DATE. It is the zero time when the attribute is absent or
	// is not a positive number of seconds.
	AddedAt time.Time
}

// Parse reads the bookmarks of a Netscape bookmark file in document order. It
// returns ErrTooManyBookmarks as soon as the file holds more than max of them.
// Invalid UTF-8 is replaced with U+FFFD.
//
// Folders are <H3> headings followed by a <DL>. The outermost <DL> is the whole
// file and the folders directly inside it are the containers a browser puts
// its own sections in, so neither is a tag; every deeper folder is.
func Parse(r io.Reader, max int) ([]Bookmark, error) {
	p := &parser{max: max, descFor: -1}
	z := html.NewTokenizer(r)
	z.SetMaxBuf(maxTokenBytes)

	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			err := z.Err()
			if errors.Is(err, io.EOF) {
				if err := p.flush(); err != nil {
					return nil, err
				}
				return p.out, nil
			}
			if errors.Is(err, html.ErrBufferExceeded) {
				return nil, ErrTokenTooLarge
			}
			return nil, err
		case html.TextToken:
			if p.mode != modeNone {
				p.text.Write(z.Text())
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			if err := p.startTag(string(name), hasAttr, z); err != nil {
				return nil, err
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			if err := p.endTag(string(name)); err != nil {
				return nil, err
			}
		}
	}
}

type mode int

const (
	modeNone   mode = iota
	modeTitle       // inside <A>
	modeFolder      // inside <H3>
	modeDesc        // inside <DD> that follows a bookmark
)

type parser struct {
	max int
	out []Bookmark

	// folders has one name per open <DL>; the outermost <DL> has "".
	folders []string
	// pendingFolder is the name of the last <H3>, which the next <DL> opens.
	pendingFolder string

	mode mode
	text strings.Builder
	cur  Bookmark // the bookmark being read in modeTitle
	// descFor is the index in out that a <DD> describes, or -1 when the last
	// element was not a bookmark (a folder's <DD> is ignored).
	descFor int
}

func (p *parser) startTag(name string, hasAttr bool, z *html.Tokenizer) error {
	// A structural element ends the text being collected: the format leaves
	// <A>, <H3> and <DD> open more often than not. Inline markup inside a title
	// (<B>, <I>) does not.
	switch name {
	case "dl", "dt", "dd", "h3", "a":
		if err := p.flush(); err != nil {
			return err
		}
	}
	switch name {
	case "dl":
		p.folders = append(p.folders, p.pendingFolder)
		p.pendingFolder = ""
	case "h3":
		p.mode = modeFolder
		p.descFor = -1
	case "a":
		p.mode = modeTitle
		p.cur = Bookmark{Tags: p.folderTags()}
		var tagsAttr string
		for hasAttr {
			var key, val []byte
			key, val, hasAttr = z.TagAttr()
			switch string(key) {
			case "href":
				p.cur.URL = clean(string(val))
			case "add_date":
				if sec, err := strconv.ParseInt(strings.TrimSpace(string(val)), 10, 64); err == nil && sec > 0 {
					p.cur.AddedAt = time.Unix(sec, 0).UTC()
				}
			case "tags":
				tagsAttr = string(val)
			}
		}
		p.cur.Tags = appendNames(p.cur.Tags, strings.Split(tagsAttr, ","))
	case "dd":
		if p.descFor >= 0 {
			p.mode = modeDesc
		}
	case "br":
		if p.mode != modeNone {
			p.text.WriteByte(' ')
		}
	}
	return nil
}

func (p *parser) endTag(name string) error {
	switch name {
	case "a", "h3", "dd":
		return p.flush()
	case "dl":
		if err := p.flush(); err != nil {
			return err
		}
		if len(p.folders) > 0 {
			p.folders = p.folders[:len(p.folders)-1]
		}
	}
	return nil
}

// flush finishes the element being collected, if any.
func (p *parser) flush() error {
	text := collapse(p.text.String())
	p.text.Reset()
	m := p.mode
	p.mode = modeNone

	switch m {
	case modeTitle:
		if len(p.out) >= p.max {
			return ErrTooManyBookmarks
		}
		p.cur.Title = text
		p.out = append(p.out, p.cur)
		p.descFor = len(p.out) - 1
		p.cur = Bookmark{}
	case modeFolder:
		p.pendingFolder = text
	case modeDesc:
		if p.descFor >= 0 && text != "" {
			p.out[p.descFor].Description = text
		}
	}
	return nil
}

// folderTags returns the folders the next bookmark is in that count as tags:
// every open folder except the file's own <DL> and the containers directly
// inside it.
func (p *parser) folderTags() []string {
	if len(p.folders) <= 2 {
		return nil
	}
	return appendNames(nil, p.folders[2:])
}

// appendNames appends the trimmed, non-empty names to dst.
func appendNames(dst, names []string) []string {
	for _, n := range names {
		if n = collapse(n); n != "" {
			dst = append(dst, n)
		}
	}
	return dst
}

// clean makes s valid UTF-8 and trims it.
func clean(s string) string {
	return strings.TrimSpace(strings.ToValidUTF8(s, "�"))
}

// collapse makes s valid UTF-8 and folds every run of whitespace, line breaks
// included, into one space.
func collapse(s string) string {
	return strings.Join(strings.Fields(strings.ToValidUTF8(s, "�")), " ")
}
