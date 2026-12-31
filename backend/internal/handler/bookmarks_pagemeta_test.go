package handler

import (
	"context"
	"errors"
	"io"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/travail/vellichor/backend/internal/api"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/pagemeta"
)

// stubFetcher is a pagemeta.Fetcher that returns a canned answer and records
// the URLs it was asked for.
type stubFetcher struct {
	mu    sync.Mutex
	meta  pagemeta.Meta
	err   error
	calls []string
}

func (s *stubFetcher) Fetch(_ context.Context, u *url.URL) (pagemeta.Meta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, u.String())
	return s.meta, s.err
}

func (s *stubFetcher) set(meta pagemeta.Meta, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.meta, s.err = meta, err
}

func (s *stubFetcher) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.calls)
}

var fullMeta = pagemeta.Meta{
	Title:       "Fetched title",
	Description: "Fetched description",
	FaviconURL:  "https://example.com/favicon.png",
}

func storedPage(t *testing.T, h *testHandler, pageURL string) db.Page {
	t.Helper()
	page, err := h.queries.GetPageByURL(context.Background(), pageURL)
	if err != nil {
		t.Fatalf("GetPageByURL(%q): %v", pageURL, err)
	}
	return page
}

func assertAPIPageMeta(t *testing.T, p api.Page, want pagemeta.Meta) {
	t.Helper()
	check := func(name string, got api.OptNilString, want string) {
		t.Helper()
		if want == "" {
			if !got.IsNull() {
				t.Errorf("api page.%s = %+v, want null", name, got)
			}
			return
		}
		if v, ok := got.Get(); !ok || v != want {
			t.Errorf("api page.%s = %+v, want %q", name, got, want)
		}
	}
	check("title", p.Title, want.Title)
	check("description", p.Description, want.Description)
	if want.FaviconURL == "" {
		if !p.FaviconUrl.IsNull() {
			t.Errorf("api page.faviconUrl = %+v, want null", p.FaviconUrl)
		}
	} else if v, ok := p.FaviconUrl.Get(); !ok || v.String() != want.FaviconURL {
		t.Errorf("api page.faviconUrl = %+v, want %q", p.FaviconUrl, want.FaviconURL)
	}
}

func assertStoredPageMeta(t *testing.T, page db.Page, want pagemeta.Meta) {
	t.Helper()
	for _, c := range []struct {
		name  string
		valid bool
		value string
		want  string
	}{
		{"title", page.Title.Valid, page.Title.String, want.Title},
		{"description", page.Description.Valid, page.Description.String, want.Description},
		{"favicon_url", page.FaviconUrl.Valid, page.FaviconUrl.String, want.FaviconURL},
	} {
		// "Not found" is stored as NULL, never as an empty string.
		if c.want == "" {
			if c.valid {
				t.Errorf("stored %s = %q, want NULL", c.name, c.value)
			}
			continue
		}
		if !c.valid || c.value != c.want {
			t.Errorf("stored %s = (%v, %q), want %q", c.name, c.valid, c.value, c.want)
		}
	}
}

func newPageMetaHandler(t *testing.T) (*testHandler, *stubFetcher, *pagemeta.Worker) {
	t.Helper()
	h := newTestHandler(t)
	stub := &stubFetcher{}
	w := h.setPageMetaFetcher(stub)
	return h, stub, w
}

func TestCreateBookmarkPageMetaAsync(t *testing.T) {
	t.Run("creates bookmark immediately as pending and worker fills metadata", func(t *testing.T) {
		h, stub, w := newPageMetaHandler(t)
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		stub.set(fullMeta, nil)
		pageURL := f.url("async-full")

		b := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, pageURL)))

		if got, ok := b.Page.MetaStatus.Get(); !ok || got != api.PageMetaStatusPending {
			t.Errorf("api page.metaStatus = %+v, want pending", b.Page.MetaStatus)
		}
		if n := stub.callCount(); n != 0 {
			t.Errorf("fetch calls immediately after CreateBookmark = %d, want 0", n)
		}
		assertAPIPageMeta(t, b.Page, pagemeta.Meta{})

		w.ProcessOnce(context.Background())

		page := storedPage(t, h, pageURL)
		if page.MetaStatus != "fetched" {
			t.Errorf("stored meta_status = %q, want fetched", page.MetaStatus)
		}
		assertStoredPageMeta(t, page, fullMeta)
	})

	t.Run("a failed fetch keeps bookmark and leaves NULLs while backing off", func(t *testing.T) {
		h, stub, w := newPageMetaHandler(t)
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		stub.set(pagemeta.Meta{}, errors.New("unreachable"))
		pageURL := f.url("async-failed")

		createAs(t, h, user, bookmarkInput(t, pageURL))
		w.ProcessOnce(context.Background())

		page := storedPage(t, h, pageURL)
		if page.MetaStatus != "pending" {
			t.Errorf("stored meta_status = %q, want pending", page.MetaStatus)
		}
		if page.MetaAttempts != 1 {
			t.Errorf("stored meta_attempts = %d, want 1", page.MetaAttempts)
		}
		if !page.MetaFetchedAt.Valid {
			t.Errorf("expected meta_fetched_at to be set after failed attempt")
		}
		assertStoredPageMeta(t, page, pagemeta.Meta{})
		if n := f.count(t, "SELECT count(*) FROM bookmarks WHERE user_id = $1", user); n != 1 {
			t.Errorf("bookmarks = %d, want 1", n)
		}
	})

	t.Run("transient failures follow SQL backoff and permanent failure marks failed immediately", func(t *testing.T) {
		h, stub, w := newPageMetaHandler(t)
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)

		// Transient failure transitions: 1st (1m), 2nd (10m), 3rd (failed).
		stub.set(pagemeta.Meta{}, errors.New("unreachable"))
		transientURL := f.url("async-backoff")
		createAs(t, h, user, bookmarkInput(t, transientURL))

		w.ProcessOnce(context.Background())
		page := storedPage(t, h, transientURL)
		if page.MetaStatus != "pending" || page.MetaAttempts != 1 {
			t.Fatalf("after 1st failure: status=%q attempts=%d, want pending / 1", page.MetaStatus, page.MetaAttempts)
		}
		if got := page.MetaNextRetryAt.Time.Sub(page.MetaFetchedAt.Time); got != time.Minute {
			t.Errorf("after 1st failure: retry delay = %v, want %v", got, time.Minute)
		}

		// Expire backoff so the worker claims the page again.
		if _, err := h.pool.Exec(context.Background(), "UPDATE pages SET meta_next_retry_at = NULL WHERE id = $1", page.ID); err != nil {
			t.Fatal(err)
		}
		w.ProcessOnce(context.Background())
		page = storedPage(t, h, transientURL)
		if page.MetaStatus != "pending" || page.MetaAttempts != 2 {
			t.Fatalf("after 2nd failure: status=%q attempts=%d, want pending / 2", page.MetaStatus, page.MetaAttempts)
		}
		if got := page.MetaNextRetryAt.Time.Sub(page.MetaFetchedAt.Time); got != 10*time.Minute {
			t.Errorf("after 2nd failure: retry delay = %v, want %v", got, 10*time.Minute)
		}

		if _, err := h.pool.Exec(context.Background(), "UPDATE pages SET meta_next_retry_at = NULL WHERE id = $1", page.ID); err != nil {
			t.Fatal(err)
		}
		w.ProcessOnce(context.Background())
		page = storedPage(t, h, transientURL)
		if page.MetaStatus != "failed" || page.MetaAttempts != 3 || page.MetaNextRetryAt.Valid {
			t.Errorf("after 3rd failure: status=%q attempts=%d next_retry_at_valid=%v, want failed / 3 / false",
				page.MetaStatus, page.MetaAttempts, page.MetaNextRetryAt.Valid)
		}

		// Permanent failure transitions straight to failed on the 1st attempt.
		stub.set(pagemeta.Meta{}, pagemeta.ErrPermanent)
		permURL := f.url("async-permanent")
		createAs(t, h, user, bookmarkInput(t, permURL))

		w.ProcessOnce(context.Background())
		page = storedPage(t, h, permURL)
		if page.MetaStatus != "failed" || page.MetaAttempts != 1 || page.MetaNextRetryAt.Valid {
			t.Errorf("after permanent failure: status=%q attempts=%d next_retry_at_valid=%v, want failed / 1 / false",
				page.MetaStatus, page.MetaAttempts, page.MetaNextRetryAt.Valid)
		}
	})

	t.Run("an empty result marks the page fetched", func(t *testing.T) {
		h, stub, w := newPageMetaHandler(t)
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		stub.set(pagemeta.Meta{}, nil)
		pageURL := f.url("async-empty")

		createAs(t, h, user, bookmarkInput(t, pageURL))
		w.ProcessOnce(context.Background())

		page := storedPage(t, h, pageURL)
		if page.MetaStatus != "fetched" {
			t.Errorf("stored meta_status = %q, want fetched", page.MetaStatus)
		}
		assertStoredPageMeta(t, page, pagemeta.Meta{})
	})

	t.Run("UpdatePageMetaSucceeded overwrites with non-NULL values and keeps existing when NULL", func(t *testing.T) {
		h, _, _ := newPageMetaHandler(t)
		f := newBookmarksFixture(t, h)
		pageURL := f.url("coalesce")
		page, err := h.queries.GetOrCreatePage(context.Background(), db.GetOrCreatePageParams{ID: uuid.New(), Url: pageURL})
		if err != nil {
			t.Fatal(err)
		}
		textOrNull := func(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }
		if _, err := h.queries.UpdatePageMetaSucceeded(context.Background(), db.UpdatePageMetaSucceededParams{
			ID: page.ID, Title: textOrNull("Old"), Description: textOrNull("OldDesc"),
		}); err != nil {
			t.Fatal(err)
		}

		got, err := h.queries.UpdatePageMetaSucceeded(context.Background(), db.UpdatePageMetaSucceededParams{
			ID: page.ID, Title: textOrNull("New"), Description: textOrNull(""), FaviconUrl: textOrNull("https://example.com/fav.ico"),
		})
		if err != nil {
			t.Fatal(err)
		}
		assertStoredPageMeta(t, got, pagemeta.Meta{
			Title:       "New",
			Description: "OldDesc",
			FaviconURL:  "https://example.com/fav.ico",
		})
	})

	t.Run("an invalid URL is rejected without creating a page", func(t *testing.T) {
		h, _, _ := newPageMetaHandler(t)
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)

		res := createAs(t, h, user, bookmarkInput(t, "ftp://example.com/"+f.prefix))
		if _, ok := res.(*api.CreateBookmarkBadRequest); !ok {
			t.Fatalf("result = %#v, want *api.CreateBookmarkBadRequest", res)
		}
	})
}

func TestRefreshBookmarkMeta(t *testing.T) {
	h, stub, w := newPageMetaHandler(t)
	f := newBookmarksFixture(t, h)
	owner := f.newUser(t)
	other := f.newUser(t)
	stub.set(fullMeta, nil)
	pageURL := f.url("refresh")

	b := mustBookmark(t, createAs(t, h, owner, bookmarkInput(t, pageURL)))
	w.ProcessOnce(context.Background())

	// Another user gets 404.
	otherCtx := bookmarksAuthedContext(t, h, other)
	res, err := h.RefreshBookmarkMeta(otherCtx, api.RefreshBookmarkMetaParams{ID: b.ID})
	if err != nil {
		t.Fatalf("RefreshBookmarkMeta(other): %v", err)
	}
	if _, ok := res.(*api.RefreshBookmarkMetaNotFound); !ok {
		t.Fatalf("result = %#v, want *api.RefreshBookmarkMetaNotFound", res)
	}

	// Within the 1-minute cooldown, returns 202 with actual status 'fetched'.
	ownerCtx := bookmarksAuthedContext(t, h, owner)
	res, err = h.RefreshBookmarkMeta(ownerCtx, api.RefreshBookmarkMetaParams{ID: b.ID})
	if err != nil {
		t.Fatalf("RefreshBookmarkMeta(cooldown): %v", err)
	}
	got, ok := res.(*api.Bookmark)
	if !ok {
		t.Fatalf("result = %#v, want *api.Bookmark", res)
	}
	if s, _ := got.Page.MetaStatus.Get(); s != api.PageMetaStatusFetched {
		t.Errorf("cooldown metaStatus = %q, want fetched", s)
	}

	// After cooldown expires, transitions back to 'pending' and worker refreshes.
	if _, err := h.pool.Exec(context.Background(),
		"UPDATE pages SET meta_fetched_at = NOW() - INTERVAL '2 minutes' WHERE id = $1",
		b.Page.ID,
	); err != nil {
		t.Fatal(err)
	}
	res, err = h.RefreshBookmarkMeta(ownerCtx, api.RefreshBookmarkMetaParams{ID: b.ID})
	if err != nil {
		t.Fatalf("RefreshBookmarkMeta(after cooldown): %v", err)
	}
	got, ok = res.(*api.Bookmark)
	if !ok {
		t.Fatalf("result = %#v, want *api.Bookmark", res)
	}
	if s, _ := got.Page.MetaStatus.Get(); s != api.PageMetaStatusPending {
		t.Errorf("after cooldown metaStatus = %q, want pending", s)
	}

	stub.set(pagemeta.Meta{Title: "Refreshed title"}, nil)
	w.ProcessOnce(context.Background())

	page := storedPage(t, h, pageURL)
	if page.MetaStatus != "fetched" || page.Title.String != "Refreshed title" {
		t.Errorf("after refresh worker: status=%q title=%q, want fetched / Refreshed title", page.MetaStatus, page.Title.String)
	}

	// Edge cases for pending pages:
	// (a) Initial pending wait (meta_attempts=0, meta_next_retry_at=NULL) is skipped.
	if _, err := h.pool.Exec(context.Background(),
		"UPDATE pages SET meta_status = 'pending', meta_attempts = 0, meta_next_retry_at = NULL, meta_fetched_at = NULL WHERE id = $1",
		b.Page.ID,
	); err != nil {
		t.Fatal(err)
	}
	res, err = h.RefreshBookmarkMeta(ownerCtx, api.RefreshBookmarkMetaParams{ID: b.ID})
	if err != nil {
		t.Fatalf("RefreshBookmarkMeta(initial pending): %v", err)
	}
	if got := res.(*api.Bookmark); got.Page.MetaStatus.Value != api.PageMetaStatusPending {
		t.Errorf("initial pending metaStatus = %q, want pending", got.Page.MetaStatus.Value)
	}

	// (b) 3rd attempt active lease right after 10m backoff expires must NOT be reset.
	if _, err := h.pool.Exec(context.Background(),
		"UPDATE pages SET meta_status = 'pending', meta_attempts = 2, meta_next_retry_at = NOW() + INTERVAL '55 seconds', meta_fetched_at = NOW() - INTERVAL '10 minutes' WHERE id = $1",
		b.Page.ID,
	); err != nil {
		t.Fatal(err)
	}
	res, err = h.RefreshBookmarkMeta(ownerCtx, api.RefreshBookmarkMetaParams{ID: b.ID})
	if err != nil {
		t.Fatalf("RefreshBookmarkMeta(active lease): %v", err)
	}
	_ = res
	page = storedPage(t, h, pageURL)
	if page.MetaAttempts != 2 || !page.MetaNextRetryAt.Valid {
		t.Errorf("active lease page was unexpectedly reset: attempts=%d next_retry_at_valid=%v", page.MetaAttempts, page.MetaNextRetryAt.Valid)
	}

	// (c) Backoff wait beyond lease window after cooldown IS reset to immediate retry.
	if _, err := h.pool.Exec(context.Background(),
		"UPDATE pages SET meta_status = 'pending', meta_attempts = 2, meta_next_retry_at = NOW() + INTERVAL '10 minutes', meta_fetched_at = NOW() - INTERVAL '2 minutes' WHERE id = $1",
		b.Page.ID,
	); err != nil {
		t.Fatal(err)
	}
	res, err = h.RefreshBookmarkMeta(ownerCtx, api.RefreshBookmarkMetaParams{ID: b.ID})
	if err != nil {
		t.Fatalf("RefreshBookmarkMeta(backoff wait): %v", err)
	}
	if got := res.(*api.Bookmark); got.Page.MetaStatus.Value != api.PageMetaStatusPending {
		t.Errorf("backoff wait metaStatus = %q, want pending", got.Page.MetaStatus.Value)
	}
	page = storedPage(t, h, pageURL)
	if page.MetaAttempts != 0 || page.MetaNextRetryAt.Valid {
		t.Errorf("backoff wait page was not reset: attempts=%d next_retry_at_valid=%v", page.MetaAttempts, page.MetaNextRetryAt.Valid)
	}
}

func TestBookmarkCustomTitleAndDescription(t *testing.T) {
	h, _, _ := newPageMetaHandler(t)
	f := newBookmarksFixture(t, h)
	alice := f.newUser(t)
	bob := f.newUser(t)
	pageURL := f.url("custom-meta")

	seedPageWithMeta(t, h.queries, pageURL,
		pgtype.Text{String: "Original Title", Valid: true},
		pgtype.Text{String: "Original Desc", Valid: true},
	)

	aliceB := mustBookmark(t, createAs(t, h, alice, bookmarkInput(t, pageURL)))
	bobB := mustBookmark(t, createAs(t, h, bob, bookmarkInput(t, pageURL)))

	in := bookmarkInput(t, pageURL)
	in.CustomTitle = api.NewOptNilString("Alice Custom Title")
	in.CustomDescription = api.NewOptNilString("Alice\nCustom Desc")
	in.IsPublic = api.NewOptBool(true)

	ctx := bookmarksAuthedContext(t, h, alice)
	res, err := h.UpdateBookmark(ctx, in, api.UpdateBookmarkParams{ID: aliceB.ID})
	if err != nil {
		t.Fatalf("UpdateBookmark: %v", err)
	}
	updated, ok := res.(*api.Bookmark)
	if !ok {
		t.Fatalf("result = %#v, want *api.Bookmark", res)
	}
	if v, _ := updated.CustomTitle.Get(); v != "Alice Custom Title" {
		t.Errorf("customTitle = %q, want Alice Custom Title", v)
	}
	if v, _ := updated.CustomDescription.Get(); v != "Alice\nCustom Desc" {
		t.Errorf("customDescription = %q, want Alice\\nCustom Desc", v)
	}

	// Bob's bookmark and shared page remain unchanged.
	bobCtx := bookmarksAuthedContext(t, h, bob)
	bobRes, err := h.GetBookmark(bobCtx, api.GetBookmarkParams{ID: bobB.ID})
	if err != nil {
		t.Fatal(err)
	}
	bobGot := bobRes.(*api.Bookmark)
	if !bobGot.CustomTitle.IsNull() || !bobGot.CustomDescription.IsNull() {
		t.Errorf("bob overrides modified unexpectedly: title=%+v desc=%+v", bobGot.CustomTitle, bobGot.CustomDescription)
	}
	if v, _ := bobGot.Page.Title.Get(); v != "Original Title" {
		t.Errorf("shared page.title = %q, want Original Title", v)
	}

	// Search hits customTitle and customDescription.
	for _, query := range []string{"Alice Custom", "Custom Desc"} {
		listRes, err := h.ListBookmarks(ctx, api.ListBookmarksParams{Q: api.NewOptString(query)})
		if err != nil {
			t.Fatal(err)
		}
		list := listRes.(*api.BookmarkList)
		if list.Total != 1 || list.Items[0].ID != aliceB.ID {
			t.Errorf("search by %q got total=%d items=%v, want 1 (%s)", query, list.Total, list.Items, aliceB.ID)
		}
	}

	// Export uses customTitle / customDescription overrides.
	expRes, err := h.ExportBookmarks(ctx, api.ExportBookmarksParams{})
	if err != nil {
		t.Fatalf("ExportBookmarks: %v", err)
	}
	expData := expRes.(*api.ExportBookmarksOKTextHTMLHeaders).Response.Data
	if closer, canClose := expData.(io.Closer); canClose {
		defer func() { _ = closer.Close() }()
	}
	expBody, err := io.ReadAll(expData)
	if err != nil {
		t.Fatalf("ReadAll export: %v", err)
	}
	expHTML := string(expBody)
	if !strings.Contains(expHTML, "Alice Custom Title") || !strings.Contains(expHTML, "Alice") {
		t.Errorf("export HTML missing overrides: %s", expHTML)
	}

	// Public list exposes customTitle / customDescription while omitting note.
	aliceUser, err := h.queries.GetUserByID(context.Background(), alice)
	if err != nil {
		t.Fatal(err)
	}
	pubRes, err := h.ListUserBookmarks(context.Background(), api.ListUserBookmarksParams{Username: aliceUser.Name})
	if err != nil {
		t.Fatalf("ListUserBookmarks: %v", err)
	}
	pubList := pubRes.(*api.BookmarkList)
	if pubList.Total != 1 || pubList.Items[0].CustomTitle.Value != "Alice Custom Title" {
		t.Errorf("public list missing customTitle: %+v", pubList.Items)
	}
	if pubList.Items[0].CustomDescription.Value != "Alice\nCustom Desc" {
		t.Errorf("public list missing customDescription: %+v", pubList.Items)
	}
	if pubList.Items[0].Note.IsSet() && !pubList.Items[0].Note.IsNull() {
		t.Errorf("public list must omit note, got %+v", pubList.Items[0].Note)
	}

	// Clearing with blank strings stores NULL.
	in.CustomTitle = api.NewOptNilString("   ")
	in.CustomDescription = api.NewOptNilString("")
	clearedRes, err := h.UpdateBookmark(ctx, in, api.UpdateBookmarkParams{ID: aliceB.ID})
	if err != nil {
		t.Fatal(err)
	}
	cleared := clearedRes.(*api.Bookmark)
	if !cleared.CustomTitle.IsNull() || !cleared.CustomDescription.IsNull() {
		t.Errorf("expected cleared overrides to be null, got title=%+v desc=%+v", cleared.CustomTitle, cleared.CustomDescription)
	}
}

// TestCreateBookmarkLive runs CreateBookmark and Worker.ProcessOnce against the
// real network when PAGEMETA_LIVE=1 (and TEST_DATABASE_URL is set).
func TestCreateBookmarkLive(t *testing.T) {
	if os.Getenv("PAGEMETA_LIVE") != "1" {
		t.Skip("set PAGEMETA_LIVE=1 to fetch a real site")
	}
	h := newTestHandler(t)
	w := h.setPageMetaFetcher(pagemeta.NewHTTPFetcher())
	const pageURL = "https://go.dev/"
	t.Cleanup(func() {
		if _, err := h.pool.Exec(context.Background(), "DELETE FROM pages WHERE url = $1", pageURL); err != nil {
			t.Logf("cleanup page: %v", err)
		}
	})
	f := newBookmarksFixture(t, h)
	user := f.newUser(t)

	b := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, pageURL)))
	if s, ok := b.Page.MetaStatus.Get(); !ok || s != api.PageMetaStatusPending {
		t.Fatalf("api page.metaStatus = %+v, want pending", b.Page.MetaStatus)
	}

	w.ProcessOnce(context.Background())

	page := storedPage(t, h, pageURL)
	t.Logf("stored page: status=%s title=%+v description=%+v favicon=%+v", page.MetaStatus, page.Title, page.Description, page.FaviconUrl)
	if page.MetaStatus != "fetched" {
		t.Errorf("stored meta_status = %q, want fetched", page.MetaStatus)
	}
	if !page.Title.Valid && !page.Description.Valid && !page.FaviconUrl.Valid {
		t.Error("no metadata was stored for a real page")
	}
}

func TestCreateBookmarkWithoutWorkerStaysPending(t *testing.T) {
	h := newTestHandler(t)
	f := newBookmarksFixture(t, h)
	user := f.newUser(t)

	b := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("nofetch"))))

	if s, ok := b.Page.MetaStatus.Get(); !ok || s != api.PageMetaStatusPending {
		t.Errorf("api page.metaStatus = %+v, want pending", b.Page.MetaStatus)
	}
	assertAPIPageMeta(t, b.Page, pagemeta.Meta{})
}
