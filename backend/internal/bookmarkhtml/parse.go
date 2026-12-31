package bookmarkhtml

import (
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// Parse reads a Netscape bookmark HTML document from r and returns its entries
// in document order. It tolerates omitted closing tags (such as <DT> and <DD>),
// maps enclosing <H3> folder names and TAGS attributes to Entry.Tags, and
// attaches <DD> descriptions to the preceding <A> bookmark (but not across <H3>
// folder headings).
func Parse(r io.Reader) ([]Entry, error) {
	z := html.NewTokenizer(r)

	var (
		entries       []Entry
		folderStack   []string
		pendingFolder string

		inH3    bool
		h3Buf   strings.Builder
		inA     bool
		aBuf    strings.Builder
		curA    Entry
		inDD    bool
		ddBuf   strings.Builder
		lastIdx = -1
	)

	finishDD := func() {
		if !inDD {
			return
		}
		if lastIdx >= 0 && lastIdx < len(entries) {
			if desc := strings.TrimSpace(ddBuf.String()); desc != "" {
				entries[lastIdx].Description = desc
			}
		}
		inDD = false
		ddBuf.Reset()
	}

	finishA := func() {
		if !inA {
			return
		}
		curA.Title = strings.TrimSpace(aBuf.String())
		if curA.URL != "" {
			entries = append(entries, curA)
			lastIdx = len(entries) - 1
		}
		inA = false
		aBuf.Reset()
		curA = Entry{}
	}

	finishH3 := func() {
		if !inH3 {
			return
		}
		pendingFolder = strings.TrimSpace(h3Buf.String())
		inH3 = false
		h3Buf.Reset()
	}

	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			finishDD()
			finishA()
			finishH3()
			if err := z.Err(); err != nil && !errors.Is(err, io.EOF) {
				return nil, err
			}
			return entries, nil

		case html.TextToken:
			text := string(z.Text())
			switch {
			case inH3:
				h3Buf.WriteString(text)
			case inA:
				aBuf.WriteString(text)
			case inDD:
				ddBuf.WriteString(text)
			}

		case html.StartTagToken, html.SelfClosingTagToken:
			nameBytes, hasAttr := z.TagName()
			tag := strings.ToLower(string(nameBytes))

			switch tag {
			case "dl":
				finishDD()
				finishA()
				finishH3()
				if pendingFolder != "" {
					folderStack = append(folderStack, pendingFolder)
					pendingFolder = ""
				}
			case "dt":
				finishDD()
				finishA()
				finishH3()
			case "h3":
				finishDD()
				finishA()
				finishH3()
				lastIdx = -1
				inH3 = true
				h3Buf.Reset()
			case "a":
				finishDD()
				finishA()
				finishH3()
				if !hasAttr {
					continue
				}
				var href, tagsAttr, addDate, lastModified string
				for {
					k, v, more := z.TagAttr()
					switch strings.ToLower(string(k)) {
					case "href":
						href = string(v)
					case "tags":
						tagsAttr = string(v)
					case "add_date":
						addDate = string(v)
					case "last_modified":
						lastModified = string(v)
					}
					if !more {
						break
					}
				}
				if strings.TrimSpace(href) == "" {
					continue
				}
				var rawTags []string
				if len(folderStack) > 0 {
					rawTags = append(rawTags, folderStack...)
				}
				if tagsAttr != "" {
					rawTags = append(rawTags, strings.Split(tagsAttr, ",")...)
				}
				curA = Entry{
					URL:        strings.TrimSpace(href),
					Tags:       dedupeTags(rawTags),
					AddedAt:    parseUnixTime(addDate),
					ModifiedAt: parseUnixTime(lastModified),
				}
				inA = true
				aBuf.Reset()
			case "dd":
				finishA()
				finishH3()
				finishDD()
				if lastIdx >= 0 {
					inDD = true
					ddBuf.Reset()
				}
			case "br":
				if inDD {
					ddBuf.WriteByte('\n')
				}
			}

		case html.EndTagToken:
			nameBytes, _ := z.TagName()
			tag := strings.ToLower(string(nameBytes))

			switch tag {
			case "dl":
				finishDD()
				finishA()
				finishH3()
				if len(folderStack) > 0 {
					folderStack = folderStack[:len(folderStack)-1]
				}
			case "h3":
				finishH3()
			case "a":
				finishA()
			case "dd":
				finishDD()
			}
		}
	}
}

func parseUnixTime(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	sec, err := strconv.ParseInt(s, 10, 64)
	if err != nil || sec <= 0 {
		return time.Time{}
	}
	return time.Unix(sec, 0).UTC()
}
