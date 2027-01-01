package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

// bookmarksFixture creates users directly and removes everything a test
// created. Pages and tags are global (pages.url and tags.name are UNIQUE), so
// every URL and tag name a test uses carries prefix; the cleanup deletes by
// that prefix, which also covers rows the handler created.
type bookmarksFixture struct {
	h      *testHandler
	prefix string

	userIDs []uuid.UUID
}

func newBookmarksFixture(t *testing.T, h *testHandler) *bookmarksFixture {
	t.Helper()
	f := &bookmarksFixture{h: h, prefix: uuid.New().String()[:8]}

	// One cleanup, in this order: users first (their bookmarks and
	// bookmark_tags cascade), because bookmarks.page_id has no ON DELETE and
	// blocks deleting pages; then pages and tags.
	t.Cleanup(func() {
		ctx := context.Background()
		for _, stmt := range []struct {
			sql string
			arg any
		}{
			{"DELETE FROM users WHERE id = ANY($1)", f.userIDs},
			{"DELETE FROM pages WHERE url LIKE $1", "https://example.com/" + f.prefix + "/%"},
			{"DELETE FROM tags WHERE name LIKE $1", f.prefix + "%"},
		} {
			if _, err := h.pool.Exec(ctx, stmt.sql, stmt.arg); err != nil {
				t.Logf("cleanup %q: %v", stmt.sql, err)
			}
		}
	})
	return f
}

func (f *bookmarksFixture) newUser(t *testing.T) uuid.UUID {
	t.Helper()
	user, err := f.h.queries.CreateUser(context.Background(), db.CreateUserParams{
		ID:    uuid.New(),
		Name:  uniqueName(),
		Email: uniqueEmail(),
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	f.userIDs = append(f.userIDs, user.ID)
	return user.ID
}

// url returns a URL unique to this fixture.
func (f *bookmarksFixture) url(suffix string) string {
	return "https://example.com/" + f.prefix + "/" + suffix
}

func (f *bookmarksFixture) tag(suffix string) string { return f.prefix + suffix }

func (f *bookmarksFixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.h.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func bookmarksAuthedContext(t *testing.T, h *testHandler, userID uuid.UUID) context.Context {
	t.Helper()
	ctx, err := auth.NewSecurityHandler(h.tokens).HandleCookieAuth(
		context.Background(),
		api.CreateBookmarkOperation,
		api.CookieAuth{APIKey: tagsBearerToken(t, h, userID)},
	)
	if err != nil {
		t.Fatalf("HandleCookieAuth: %v", err)
	}
	return ctx
}

func bookmarkInput(t *testing.T, rawURL string, tags ...string) *api.BookmarkInput {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("url.Parse(%q): %v", rawURL, err)
	}
	return &api.BookmarkInput{URL: *u, Tags: tags}
}

func createAs(t *testing.T, h *testHandler, userID uuid.UUID, req *api.BookmarkInput) api.CreateBookmarkRes {
	t.Helper()
	res, err := h.CreateBookmark(bookmarksAuthedContext(t, h, userID), req)
	if err != nil {
		t.Fatalf("CreateBookmark: %v", err)
	}
	return res
}

func mustBookmark(t *testing.T, res api.CreateBookmarkRes) *api.Bookmark {
	t.Helper()
	b, ok := res.(*api.Bookmark)
	if !ok {
		t.Fatalf("CreateBookmark result = %#v, want *api.Bookmark", res)
	}
	return b
}

func bookmarkTagNames(b *api.Bookmark) []string {
	names := make([]string, 0, len(b.Tags))
	for _, tag := range b.Tags {
		names = append(names, tag.Name)
	}
	return names
}

func TestCreateBookmark(t *testing.T) {
	h := newTestHandler(t)

	t.Run("registers a bookmark with its page, tags, rate and isPublic", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		pageURL := f.url("a")

		req := bookmarkInput(t, pageURL, f.tag("go"), f.tag("api"))
		req.Rate = api.NewOptNilInt(4)
		req.IsPublic = api.NewOptBool(true)
		b := mustBookmark(t, createAs(t, h, user, req))

		if got := b.Page.URL.String(); got != pageURL {
			t.Errorf("page.url = %q, want %q", got, pageURL)
		}
		if !b.Page.Title.IsNull() || !b.Page.Description.IsNull() || !b.Page.FaviconUrl.IsNull() {
			t.Errorf("page metadata = %+v, want all null", b.Page)
		}
		if v, ok := b.Rate.Get(); !ok || v != 4 {
			t.Errorf("rate = %+v, want 4", b.Rate)
		}
		if !b.IsPublic {
			t.Errorf("isPublic = false, want true")
		}
		if got, want := bookmarkTagNames(b), []string{f.tag("api"), f.tag("go")}; !slices.Equal(got, want) {
			t.Errorf("tags = %v, want %v", got, want)
		}

		if n := f.count(t, "SELECT count(*) FROM bookmarks WHERE user_id = $1 AND page_id = $2", user, b.Page.ID); n != 1 {
			t.Errorf("bookmarks = %d, want 1", n)
		}
		if n := f.count(t, "SELECT count(*) FROM pages WHERE url = $1", pageURL); n != 1 {
			t.Errorf("pages = %d, want 1", n)
		}
		if n := f.count(t, "SELECT count(*) FROM bookmark_tags WHERE bookmark_id = $1", b.ID); n != 2 {
			t.Errorf("bookmark_tags = %d, want 2", n)
		}
		if n := f.count(t, "SELECT count(*) FROM tags WHERE name LIKE $1", f.prefix+"%"); n != 2 {
			t.Errorf("tags = %d, want 2", n)
		}
	})

	t.Run("rate omitted or null is stored as NULL and isPublic defaults to false", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)

		b := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("none"))))
		if !b.Rate.IsNull() {
			t.Errorf("rate = %+v, want null", b.Rate)
		}
		if b.IsPublic {
			t.Errorf("isPublic = true, want false")
		}

		req := bookmarkInput(t, f.url("null"))
		req.Rate.SetToNull()
		b = mustBookmark(t, createAs(t, h, user, req))
		if !b.Rate.IsNull() {
			t.Errorf("explicit null rate = %+v, want null", b.Rate)
		}
	})

	t.Run("another user can register the same page and its metadata survives", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		userA, userB := f.newUser(t), f.newUser(t)
		pageURL := f.url("shared")
		seedPageWithMeta(t, h.queries, pageURL, pgtype.Text{String: "Existing Title", Valid: true}, pgtype.Text{})

		a := mustBookmark(t, createAs(t, h, userA, bookmarkInput(t, pageURL)))
		b := mustBookmark(t, createAs(t, h, userB, bookmarkInput(t, pageURL)))

		if a.Page.ID != b.Page.ID {
			t.Errorf("page IDs differ: %s vs %s", a.Page.ID, b.Page.ID)
		}
		if v, ok := b.Page.Title.Get(); !ok || v != "Existing Title" {
			t.Errorf("page.title = %+v, want %q", b.Page.Title, "Existing Title")
		}
		if n := f.count(t, "SELECT count(*) FROM pages WHERE url = $1", pageURL); n != 1 {
			t.Errorf("pages = %d, want 1", n)
		}
		if n := f.count(t, "SELECT count(*) FROM pages WHERE url = $1 AND title = 'Existing Title'", pageURL); n != 1 {
			t.Errorf("page title was overwritten")
		}
	})

	t.Run("registering a URL twice responds 409 and writes nothing", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		pageURL := f.url("dup")

		mustBookmark(t, createAs(t, h, user, bookmarkInput(t, pageURL, f.tag("kept"))))

		res := createAs(t, h, user, bookmarkInput(t, pageURL, f.tag("kept"), f.tag("rolledback")))
		if _, ok := res.(*api.BookmarkConflictError); !ok {
			t.Fatalf("second registration = %#v, want *api.BookmarkConflictError", res)
		}
		if n := f.count(t, "SELECT count(*) FROM bookmarks WHERE user_id = $1", user); n != 1 {
			t.Errorf("bookmarks = %d, want 1", n)
		}
		if n := f.count(t, "SELECT count(*) FROM tags WHERE name = $1", f.tag("rolledback")); n != 0 {
			t.Errorf("tag created by the rejected request survived the rollback")
		}
		if n := f.count(t, "SELECT count(*) FROM bookmark_tags bt JOIN tags t ON t.id = bt.tag_id WHERE t.name = $1", f.tag("kept")); n != 1 {
			t.Errorf("bookmark_tags links of the shared tag = %d, want 1", n)
		}
	})

	t.Run("tag names are trimmed, deduplicated and reuse existing tags", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		userA, userB := f.newUser(t), f.newUser(t)

		mustBookmark(t, createAs(t, h, userA, bookmarkInput(t, f.url("t1"), f.tag("old"))))
		b := mustBookmark(t, createAs(t, h, userB, bookmarkInput(t, f.url("t2"),
			" "+f.tag("old")+" ", f.tag("old"), f.tag("new"), "   ", "")))

		if got, want := bookmarkTagNames(b), []string{f.tag("new"), f.tag("old")}; !slices.Equal(got, want) {
			t.Errorf("tags = %v, want %v", got, want)
		}
		if n := f.count(t, "SELECT count(*) FROM tags WHERE name LIKE $1", f.prefix+"%"); n != 2 {
			t.Errorf("tags = %d, want 2 (the existing tag is reused)", n)
		}
		if n := f.count(t, "SELECT count(*) FROM bookmark_tags bt JOIN tags t ON t.id = bt.tag_id WHERE t.name = $1", f.tag("old")); n != 2 {
			t.Errorf("bookmark_tags links of the reused tag = %d, want 2", n)
		}
		if n := f.count(t, "SELECT count(*) FROM bookmark_tags bt JOIN tags t ON t.id = bt.tag_id WHERE t.name = $1", f.tag("new")); n != 1 {
			t.Errorf("bookmark_tags links of the new tag = %d, want 1", n)
		}
	})

	t.Run("tags match GetTagsByBookmarkID", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)

		b := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("order"),
			f.tag("b"), f.tag("B"), f.tag("a"), f.tag("_"), f.tag("é"))))

		rows, err := h.queries.GetTagsByBookmarkID(context.Background(), b.ID)
		if err != nil {
			t.Fatalf("GetTagsByBookmarkID: %v", err)
		}
		want := make([]string, 0, len(rows))
		for _, row := range rows {
			want = append(want, row.Name)
		}
		if got := bookmarkTagNames(b); !slices.Equal(got, want) {
			t.Errorf("tags = %v, want %v", got, want)
		}
	})

	t.Run("invalid input responds 400 and writes nothing", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)

		for name, req := range map[string]*api.BookmarkInput{
			"tag longer than 100 characters": bookmarkInput(t, f.url("x"), f.prefix+strings.Repeat("a", 101)),
			"tag with NUL":                   bookmarkInput(t, f.url("x"), f.tag("a\x00b")),
			"tag with a control character":   bookmarkInput(t, f.url("x"), f.tag("a\tb")),
			"ftp URL":                        bookmarkInput(t, "ftp://example.com/"+f.prefix+"/x"),
			"javascript URL":                 bookmarkInput(t, "javascript:alert(1)"),
			"URL without host":               bookmarkInput(t, "https:///"+f.prefix),
		} {
			t.Run(name, func(t *testing.T) {
				res := createAs(t, h, user, req)
				if _, ok := res.(*api.CreateBookmarkBadRequest); !ok {
					t.Errorf("result = %#v, want *api.CreateBookmarkBadRequest", res)
				}
			})
		}
		if n := f.count(t, "SELECT count(*) FROM bookmarks WHERE user_id = $1", user); n != 0 {
			t.Errorf("bookmarks = %d, want 0", n)
		}
		if n := f.count(t, "SELECT count(*) FROM tags WHERE name LIKE $1", f.prefix+"%"); n != 0 {
			t.Errorf("tags = %d, want 0", n)
		}
	})

	t.Run("a tag of exactly 100 characters is accepted", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		name := f.prefix + strings.Repeat("あ", 100-len(f.prefix))
		b := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("max"), name)))
		if got := bookmarkTagNames(b); !slices.Equal(got, []string{name}) {
			t.Errorf("tags = %v, want [%q]", got, name)
		}
	})
}

func TestCreateBookmarkHTTP(t *testing.T) {
	h := newTestHandler(t)
	server, err := api.NewServer(h, auth.NewSecurityHandler(h.tokens))
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ts := httptest.NewServer(server)
	t.Cleanup(ts.Close)

	post := func(t *testing.T, token, body string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/bookmarks", bytes.NewBufferString(body))
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: token})
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST /bookmarks: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		out, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		return resp.StatusCode, out
	}

	t.Run("without Authorization responds 401", func(t *testing.T) {
		if status, _ := post(t, "", `{"url":"https://example.com/"}`); status != http.StatusUnauthorized {
			t.Errorf("status = %d, want %d", status, http.StatusUnauthorized)
		}
	})

	t.Run("omitted tags are returned as an empty array", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)

		status, body := post(t, tagsBearerToken(t, h, user), `{"url":"`+f.url("http")+`"}`)
		if status != http.StatusCreated {
			t.Fatalf("status = %d, want %d (body: %s)", status, http.StatusCreated, body)
		}
		var decoded struct {
			Tags *[]json.RawMessage `json:"tags"`
			Rate json.RawMessage    `json:"rate"`
		}
		if err := json.Unmarshal(body, &decoded); err != nil {
			t.Fatalf("unmarshal %s: %v", body, err)
		}
		if decoded.Tags == nil || len(*decoded.Tags) != 0 {
			t.Errorf("tags = %v, want an empty array (body: %s)", decoded.Tags, body)
		}
		if string(decoded.Rate) != "null" {
			t.Errorf("rate = %s, want null (body: %s)", decoded.Rate, body)
		}
	})

	t.Run("duplicate registration responds 409 with an Error body", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		token := tagsBearerToken(t, h, f.newUser(t))
		body := `{"url":"` + f.url("dup") + `"}`

		firstStatus, firstOut := post(t, token, body)
		if firstStatus != http.StatusCreated {
			t.Fatalf("first status = %d, want %d (body: %s)", firstStatus, http.StatusCreated, firstOut)
		}
		var created api.Bookmark
		if err := json.Unmarshal(firstOut, &created); err != nil {
			t.Fatalf("decode created bookmark: %v", err)
		}
		status, out := post(t, token, body)
		if status != http.StatusConflict {
			t.Fatalf("second status = %d, want %d (body: %s)", status, http.StatusConflict, out)
		}
		var e api.BookmarkConflictError
		if err := json.Unmarshal(out, &e); err != nil || e.Message == "" {
			t.Errorf("body = %s, want a BookmarkConflictError with a message (err: %v)", out, err)
		}
		if got, ok := e.ExistingBookmarkId.Get(); !ok || got != created.ID {
			t.Errorf("existingBookmarkId = (%v, %v), want (%v, true)", got, ok, created.ID)
		}
	})

	t.Run("tracking params and trailing slash variants collide with 409 and meaningful query params stay distinct", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		token := tagsBearerToken(t, h, f.newUser(t))
		baseURL := f.url("similar")

		firstStatus, firstOut := post(t, token, `{"url":"`+baseURL+`?id=1&utm_source=newsletter"}`)
		if firstStatus != http.StatusCreated {
			t.Fatalf("first status = %d, want %d (body: %s)", firstStatus, http.StatusCreated, firstOut)
		}
		var created api.Bookmark
		if err := json.Unmarshal(firstOut, &created); err != nil {
			t.Fatalf("decode created bookmark: %v", err)
		}
		if got, want := created.Page.URL.String(), baseURL+"?id=1"; got != want {
			t.Errorf("stored url = %q, want %q", got, want)
		}

		dupStatus, dupOut := post(t, token, `{"url":"`+baseURL+`/?id=1&fbclid=abc"}`)
		if dupStatus != http.StatusConflict {
			t.Fatalf("variant status = %d, want %d (body: %s)", dupStatus, http.StatusConflict, dupOut)
		}
		var e api.BookmarkConflictError
		if err := json.Unmarshal(dupOut, &e); err != nil {
			t.Fatalf("decode conflict: %v", err)
		}
		if got, ok := e.ExistingBookmarkId.Get(); !ok || got != created.ID {
			t.Errorf("existingBookmarkId = (%v, %v), want (%v, true)", got, ok, created.ID)
		}

		distinctStatus, distinctOut := post(t, token, `{"url":"`+baseURL+`?id=2"}`)
		if distinctStatus != http.StatusCreated {
			t.Fatalf("distinct query status = %d, want %d (body: %s)", distinctStatus, http.StatusCreated, distinctOut)
		}
	})

	t.Run("trailing slash differences with existing unmigrated rows return 409 in both directions", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		token := tagsBearerToken(t, h, user)

		insert := func(rawURL string) uuid.UUID {
			pageID := uuid.New()
			bookmarkID := uuid.New()
			if _, err := h.pool.Exec(context.Background(),
				"INSERT INTO pages (id, url, meta_status) VALUES ($1, $2, 'fetched')", pageID, rawURL); err != nil {
				t.Fatalf("insert page %q: %v", rawURL, err)
			}
			if _, err := h.pool.Exec(context.Background(),
				"INSERT INTO bookmarks (id, user_id, page_id) VALUES ($1, $2, $3)", bookmarkID, user, pageID); err != nil {
				t.Fatalf("insert bookmark %q: %v", rawURL, err)
			}
			return bookmarkID
		}
		assertConflict := func(submitURL string, wantID uuid.UUID) {
			t.Helper()
			status, out := post(t, token, `{"url":"`+submitURL+`"}`)
			if status != http.StatusConflict {
				t.Fatalf("POST %q status = %d, want %d (body: %s)", submitURL, status, http.StatusConflict, out)
			}
			var e api.BookmarkConflictError
			if err := json.Unmarshal(out, &e); err != nil {
				t.Fatalf("decode conflict: %v", err)
			}
			if got, ok := e.ExistingBookmarkId.Get(); !ok || got != wantID {
				t.Errorf("POST %q existingBookmarkId = (%v, %v), want (%v, true)", submitURL, got, ok, wantID)
			}
		}

		// Stored with trailing slash; both with and without slash collide.
		legacyWithSlash := f.url("legacy") + "/"
		legacyWithoutSlash := f.url("legacy")
		withSlashID := insert(legacyWithSlash)
		assertConflict(legacyWithSlash, withSlashID)
		assertConflict(legacyWithoutSlash, withSlashID)
		assertConflict(legacyWithoutSlash+"?utm_source=test", withSlashID)

		// Stored without trailing slash; submitting with slash collides.
		storedWithoutSlash := f.url("legacy-noslash")
		noSlashID := insert(storedWithoutSlash)
		assertConflict(storedWithoutSlash+"/", noSlashID)
	})

	t.Run("invalid requests respond 400", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		token := tagsBearerToken(t, h, f.newUser(t))
		u := f.url("bad")

		for name, body := range map[string]string{
			"rate 0":       `{"url":"` + u + `","rate":0}`,
			"rate 6":       `{"url":"` + u + `","rate":6}`,
			"no url":       `{"tags":["a"]}`,
			"NUL in tag":   `{"url":"` + u + `","tags":["a\u0000b"]}`,
			"ftp URL":      `{"url":"ftp://example.com/x"}`,
			"not a URL":    `{"url":"not a url"}`,
			"invalid JSON": `{`,
		} {
			t.Run(name, func(t *testing.T) {
				if status, out := post(t, token, body); status != http.StatusBadRequest {
					t.Errorf("status = %d, want %d (body: %s)", status, http.StatusBadRequest, out)
				}
			})
		}
	})
}

func TestCreateBookmarkConcurrent(t *testing.T) {
	h := newTestHandler(t)

	// run starts every func at the same time and returns their results.
	run := func(fns []func() api.CreateBookmarkRes) []api.CreateBookmarkRes {
		results := make([]api.CreateBookmarkRes, len(fns))
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i, fn := range fns {
			wg.Go(func() {
				<-start
				results[i] = fn()
			})
		}
		close(start)
		wg.Wait()
		return results
	}
	// call is like createAs but safe off the test goroutine (no t.Fatalf).
	call := func(userID uuid.UUID, req *api.BookmarkInput) api.CreateBookmarkRes {
		ctx, err := auth.NewSecurityHandler(h.tokens).HandleCookieAuth(
			context.Background(),
			api.CreateBookmarkOperation,
			api.CookieAuth{APIKey: mustToken(h, userID)},
		)
		if err != nil {
			t.Errorf("HandleCookieAuth: %v", err)
			return nil
		}
		res, err := h.CreateBookmark(ctx, req)
		if err != nil {
			t.Errorf("CreateBookmark: %v", err)
			return nil
		}
		return res
	}

	t.Run("the same user registering the same URL concurrently gets one 201 and the rest 409", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		const n = 8

		fns := make([]func() api.CreateBookmarkRes, n)
		for i := range fns {
			fns[i] = func() api.CreateBookmarkRes {
				return call(user, bookmarkInput(t, f.url("race"), f.tag("t")))
			}
		}
		created, conflicts := 0, 0
		for _, res := range run(fns) {
			switch res.(type) {
			case *api.Bookmark:
				created++
			case *api.BookmarkConflictError:
				conflicts++
			default:
				t.Errorf("unexpected result %#v", res)
			}
		}
		if created != 1 || conflicts != n-1 {
			t.Errorf("created = %d, conflicts = %d, want 1 and %d", created, conflicts, n-1)
		}
		if got := f.count(t, "SELECT count(*) FROM bookmarks WHERE user_id = $1", user); got != 1 {
			t.Errorf("bookmarks = %d, want 1", got)
		}
		if got := f.count(t, "SELECT count(*) FROM bookmark_tags bt JOIN tags t ON t.id = bt.tag_id WHERE t.name = $1", f.tag("t")); got != 1 {
			t.Errorf("bookmark_tags links = %d, want 1", got)
		}
	})

	t.Run("requests listing the same new tags in opposite orders do not deadlock", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		userA, userB := f.newUser(t), f.newUser(t)

		// Each round uses tag names that do not exist yet, and a different URL
		// per user: with a shared URL the second transaction would wait on the
		// page row lock and run after the first, hiding the deadlock.
		for round := range 30 {
			a := f.tag("r" + strconv.Itoa(round) + "-a")
			b := f.tag("r" + strconv.Itoa(round) + "-b")
			urlA := f.url("a" + uuid.NewString())
			urlB := f.url("b" + uuid.NewString())

			results := run([]func() api.CreateBookmarkRes{
				func() api.CreateBookmarkRes { return call(userA, bookmarkInput(t, urlA, a, b)) },
				func() api.CreateBookmarkRes { return call(userB, bookmarkInput(t, urlB, b, a)) },
			})
			for i, res := range results {
				if _, ok := res.(*api.Bookmark); !ok {
					t.Fatalf("round %d request %d = %#v, want *api.Bookmark", round, i, res)
				}
			}
		}
	})
}

// mustToken issues a JWT for userID; the concurrent tests call it off the test
// goroutine, so it panics instead of using t.Fatalf.
func mustToken(h *testHandler, userID uuid.UUID) string {
	token, err := h.tokens.Issue(userID, 1)
	if err != nil {
		panic(err)
	}
	return token
}
