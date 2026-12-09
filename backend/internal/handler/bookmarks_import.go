package handler

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/bookmarkhtml"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

const (
	// importMaxFileBytes is the largest bookmark file ImportBookmarks accepts.
	importMaxFileBytes = 5 << 20
	// ImportMaxRequestBytes is the largest request body: the file plus the
	// multipart framing around it. A file of exactly importMaxFileBytes must
	// fit in it. The server also keeps a body this large in memory, instead of
	// spilling it to temporary files (api.WithMaxMultipartMemory).
	ImportMaxRequestBytes = importMaxFileBytes + 64<<10
	// importMaxBookmarks is the most links one import accepts. The whole import
	// is one transaction, so this bounds how long it holds its page and tag row
	// locks.
	importMaxBookmarks = 5000
	// importMaxURLLength is the longest URL (as written in the file) that is
	// registered.
	importMaxURLLength = 2048
	// importPath is the route LimitImportBody guards.
	importPath = "/bookmarks/import"
	// maxPageTitleLength is the length limit of pages.title (VARCHAR(255)),
	// counted in runes.
	maxPageTitleLength = 255
)

// LimitImportBody wraps the API server so that the body of an import request
// is read in full, up to ImportMaxRequestBytes, before the request is decoded.
// A larger body is answered with 413 and a JSON error. The generated decoder
// cannot do this itself: it reports a body that fails to parse as 400 and does
// not bound how much of it it reads. Other requests pass through untouched.
//
// The body is only read for a request that carries a valid token, so that an
// anonymous client cannot make the server buffer megabytes. A request without
// one is passed on unread, and the security layer answers it 401 before it
// decodes anything.
func LimitImportBody(next http.Handler, tokens *auth.TokenService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != importPath || !hasValidToken(r, tokens) {
			next.ServeHTTP(w, r)
			return
		}
		if r.ContentLength > ImportMaxRequestBytes {
			writeImportError(w, http.StatusRequestEntityTooLarge, "file is too large")
			return
		}
		// One byte past the limit tells a body of exactly the limit from a
		// longer one, whatever Content-Length said (or did not, when chunked).
		body, err := io.ReadAll(io.LimitReader(r.Body, ImportMaxRequestBytes+1))
		if err != nil {
			writeImportError(w, http.StatusBadRequest, "failed to read the request body")
			return
		}
		if len(body) > ImportMaxRequestBytes {
			writeImportError(w, http.StatusRequestEntityTooLarge, "file is too large")
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		next.ServeHTTP(w, r)
	})
}

// hasValidToken reports whether the request carries a bearer token that the
// security layer will accept. It finds the token the way the generated
// security code does (the first Authorization value of the Bearer scheme).
func hasValidToken(r *http.Request, tokens *auth.TokenService) bool {
	for _, v := range r.Header.Values("Authorization") {
		scheme, token, ok := strings.Cut(v, " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") {
			continue
		}
		_, err := tokens.Parse(token)
		return err == nil
	}
	return false
}

// writeImportError writes the API's JSON error body (the Error schema).
func writeImportError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, `{"message":"`+message+`"}`)
}

// ImportBookmarks registers the links of a Netscape bookmark file as private
// bookmarks of the authenticated user. Everything is written in one
// transaction, so an import that fails leaves nothing behind. The links are
// not fetched: titles and descriptions come from the file, and only fill in a
// page that has none yet. The 401 response for an unauthenticated request is
// produced by the security layer before this handler runs.
func (h *Handler) ImportBookmarks(ctx context.Context, req *api.ImportBookmarksReq) (api.ImportBookmarksRes, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, errors.New("handler: authenticated user ID missing from context")
	}

	if req.File.Size > importMaxFileBytes {
		return &api.ImportBookmarksRequestEntityTooLarge{Message: "file is too large"}, nil
	}
	entries, err := bookmarkhtml.Parse(req.File.File, importMaxBookmarks)
	switch {
	case errors.Is(err, bookmarkhtml.ErrTooManyBookmarks):
		return &api.ImportBookmarksRequestEntityTooLarge{Message: "file has too many links"}, nil
	case errors.Is(err, bookmarkhtml.ErrTokenTooLarge):
		return &api.ImportBookmarksBadRequest{Message: "file is not a bookmark file"}, nil
	case err != nil:
		return nil, err
	}
	if len(entries) == 0 {
		return &api.ImportBookmarksBadRequest{Message: "file has no links"}, nil
	}

	plan := planImport(entries, time.Now())

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	// After a successful Commit, Rollback is a no-op that returns ErrTxClosed.
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(h.pool).WithTx(tx)

	res := &api.ImportResult{Skipped: plan.skipped, Invalid: plan.invalid}

	// Pages first, then tags: the order CreateBookmark takes its row locks in.
	// plan.items is sorted by URL, so concurrent imports lock pages in one
	// order too.
	type created struct {
		bookmarkID uuid.UUID
		tags       []string
	}
	var made []created
	for _, it := range plan.items {
		page, err := q.GetOrCreatePage(ctx, db.GetOrCreatePageParams{ID: uuid.New(), Url: it.url})
		if err != nil {
			return nil, err
		}
		bookmark, err := q.CreateBookmarkIfAbsent(ctx, db.CreateBookmarkIfAbsentParams{
			ID:        uuid.New(),
			UserID:    userID,
			PageID:    page.ID,
			CreatedAt: pgtype.Timestamptz{Time: it.createdAt, Valid: true},
		})
		if errors.Is(err, pgx.ErrNoRows) {
			res.Skipped++
			continue
		}
		if err != nil {
			return nil, err
		}
		res.Imported++

		if it.title != "" || it.description != "" {
			// Pass NULL, not "", for what the file lacks: see UpdatePageMetaIfEmpty.
			if _, err := q.UpdatePageMetaIfEmpty(ctx, db.UpdatePageMetaIfEmptyParams{
				ID:          page.ID,
				Title:       textOrNull(it.title),
				Description: textOrNull(it.description),
			}); err != nil {
				return nil, err
			}
		}
		if len(it.tags) > 0 {
			made = append(made, created{bookmarkID: bookmark.ID, tags: it.tags})
		}
	}

	// Only the bookmarks that were created contribute tags, so a file whose
	// links are all registered already creates no tag rows.
	counts := map[string]int32{}
	for _, m := range made {
		for _, name := range m.tags {
			counts[name]++
		}
	}
	names := make([]string, 0, len(counts))
	for name := range counts {
		names = append(names, name)
	}
	sort.Strings(names)

	tagIDs := make(map[string]uuid.UUID, len(names))
	for _, name := range names {
		tag, err := q.GetOrCreateTag(ctx, db.GetOrCreateTagParams{ID: uuid.New(), Name: name})
		if err != nil {
			return nil, err
		}
		tagIDs[name] = tag.ID
	}
	for _, m := range made {
		for _, name := range m.tags {
			if err := q.CreateBookmarkTag(ctx, db.CreateBookmarkTagParams{BookmarkID: m.bookmarkID, TagID: tagIDs[name]}); err != nil {
				return nil, err
			}
		}
	}
	for _, name := range names {
		if err := q.IncrementTagBookmarkCountBy(ctx, db.IncrementTagBookmarkCountByParams{ID: tagIDs[name], N: counts[name]}); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return res, nil
}

// importItem is a link of the file that is ready to be registered.
type importItem struct {
	url         string
	title       string
	description string
	tags        []string // sorted, deduplicated, all storable
	createdAt   time.Time
}

// importPlan is what a parsed file comes to before anything is written.
type importPlan struct {
	items   []importItem // sorted by url, no url twice
	skipped int          // links whose URL an earlier link of the file has
	invalid int          // links that cannot be registered
}

// planImport validates and normalizes the links of a file. now stands in for
// the time of links that have no usable ADD_DATE.
func planImport(entries []bookmarkhtml.Bookmark, now time.Time) importPlan {
	var plan importPlan
	seen := make(map[string]struct{}, len(entries))
	for _, e := range entries {
		u, ok := importURL(e.URL)
		if !ok {
			plan.invalid++
			continue
		}
		if _, dup := seen[u]; dup {
			plan.skipped++
			continue
		}
		seen[u] = struct{}{}

		createdAt := e.AddedAt
		if createdAt.IsZero() || createdAt.After(now) {
			createdAt = now
		}
		title := truncateRunes(cleanText(e.Title), maxPageTitleLength)
		// The export of this application writes the URL for a bookmark without
		// a title, which is not a title.
		if title == e.URL || title == u {
			title = ""
		}
		plan.items = append(plan.items, importItem{
			url:         u,
			title:       title,
			description: cleanText(e.Description),
			tags:        importTags(e.Tags),
			createdAt:   createdAt,
		})
	}
	sort.Slice(plan.items, func(i, j int) bool { return plan.items[i].url < plan.items[j].url })
	return plan
}

// importURL returns the form of raw that is stored, and whether raw can be
// registered: an absolute http or https URL, the way CreateBookmark requires.
func importURL(raw string) (string, bool) {
	if raw == "" || len(raw) > importMaxURLLength {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", false
	}
	return u.String(), true
}

// importTags keeps the names tags.name can store and drops the others, which
// normalizeTagNames would otherwise reject the whole list for.
func importTags(names []string) []string {
	ok := make([]string, 0, len(names))
	for _, name := range names {
		if _, err := normalizeTagNames([]string{name}); err == nil {
			ok = append(ok, name)
		}
	}
	// Every name is storable now, so this cannot fail; it trims, deduplicates
	// and sorts.
	out, err := normalizeTagNames(ok)
	if err != nil {
		return nil
	}
	return out
}

// cleanText removes control characters (Postgres rejects NUL in text) and the
// whitespace around s.
func cleanText(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
}
