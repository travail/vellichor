package handler

import (
	"context"
	"errors"
	"net/url"
	"os"
	"sync"
	"testing"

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

func newPageMetaHandler(t *testing.T) (*testHandler, *stubFetcher) {
	t.Helper()
	h := newTestHandler(t)
	stub := &stubFetcher{}
	h.setPageMetaFetcher(stub)
	return h, stub
}

func TestCreateBookmarkPageMeta(t *testing.T) {
	t.Run("stores the fetched metadata and returns it", func(t *testing.T) {
		h, stub := newPageMetaHandler(t)
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		stub.set(fullMeta, nil)
		pageURL := f.url("full")

		b := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, pageURL)))

		assertAPIPageMeta(t, b.Page, fullMeta)
		assertStoredPageMeta(t, storedPage(t, h, pageURL), fullMeta)
		if n := stub.callCount(); n != 1 {
			t.Errorf("fetch calls = %d, want 1", n)
		}
		if got := stub.calls[0]; got != pageURL {
			t.Errorf("fetched %q, want %q", got, pageURL)
		}
	})

	t.Run("a failed fetch still registers the bookmark and leaves NULLs", func(t *testing.T) {
		h, stub := newPageMetaHandler(t)
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		stub.set(pagemeta.Meta{}, errors.New("unreachable"))
		pageURL := f.url("failed")

		b := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, pageURL)))

		assertAPIPageMeta(t, b.Page, pagemeta.Meta{})
		assertStoredPageMeta(t, storedPage(t, h, pageURL), pagemeta.Meta{})
		if n := f.count(t, "SELECT count(*) FROM bookmarks WHERE user_id = $1", user); n != 1 {
			t.Errorf("bookmarks = %d, want 1", n)
		}
	})

	t.Run("a partial result leaves the other columns NULL, not empty", func(t *testing.T) {
		h, stub := newPageMetaHandler(t)
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		want := pagemeta.Meta{Title: "Only a title"}
		stub.set(want, nil)
		pageURL := f.url("partial")

		b := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, pageURL)))

		assertAPIPageMeta(t, b.Page, want)
		assertStoredPageMeta(t, storedPage(t, h, pageURL), want)
	})

	t.Run("an empty result stores nothing", func(t *testing.T) {
		h, stub := newPageMetaHandler(t)
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		stub.set(pagemeta.Meta{}, nil)
		pageURL := f.url("empty")

		createAs(t, h, user, bookmarkInput(t, pageURL))

		page := storedPage(t, h, pageURL)
		assertStoredPageMeta(t, page, pagemeta.Meta{})
		// UpdatePageMetaIfEmpty was not called, so the row was not touched.
		if !page.UpdatedAt.Time.Equal(page.CreatedAt.Time) {
			t.Errorf("updated_at = %v, want it unchanged from created_at %v", page.UpdatedAt.Time, page.CreatedAt.Time)
		}
	})

	t.Run("a page that already has metadata is neither fetched nor changed", func(t *testing.T) {
		h, stub := newPageMetaHandler(t)
		f := newBookmarksFixture(t, h)
		first, second := f.newUser(t), f.newUser(t)
		stub.set(fullMeta, nil)
		pageURL := f.url("known")
		createAs(t, h, first, bookmarkInput(t, pageURL))

		stub.set(pagemeta.Meta{Title: "Another", Description: "Another", FaviconURL: "https://example.com/other.png"}, nil)
		b := mustBookmark(t, createAs(t, h, second, bookmarkInput(t, pageURL)))

		if n := stub.callCount(); n != 1 {
			t.Errorf("fetch calls = %d, want 1 (only for the first registration)", n)
		}
		assertAPIPageMeta(t, b.Page, fullMeta)
		assertStoredPageMeta(t, storedPage(t, h, pageURL), fullMeta)
	})

	t.Run("a page with some metadata is not fetched again", func(t *testing.T) {
		h, stub := newPageMetaHandler(t)
		f := newBookmarksFixture(t, h)
		first, second := f.newUser(t), f.newUser(t)
		stub.set(pagemeta.Meta{Title: "Title only"}, nil)
		pageURL := f.url("somemeta")
		createAs(t, h, first, bookmarkInput(t, pageURL))

		stub.set(fullMeta, nil)
		createAs(t, h, second, bookmarkInput(t, pageURL))

		if n := stub.callCount(); n != 1 {
			t.Errorf("fetch calls = %d, want 1", n)
		}
		assertStoredPageMeta(t, storedPage(t, h, pageURL), pagemeta.Meta{Title: "Title only"})
	})

	t.Run("a page whose columns are all NULL is fetched again and filled", func(t *testing.T) {
		h, stub := newPageMetaHandler(t)
		f := newBookmarksFixture(t, h)
		first, second := f.newUser(t), f.newUser(t)
		stub.set(pagemeta.Meta{}, errors.New("unreachable"))
		pageURL := f.url("retry")
		createAs(t, h, first, bookmarkInput(t, pageURL))

		stub.set(fullMeta, nil)
		b := mustBookmark(t, createAs(t, h, second, bookmarkInput(t, pageURL)))

		if n := stub.callCount(); n != 2 {
			t.Errorf("fetch calls = %d, want 2", n)
		}
		assertAPIPageMeta(t, b.Page, fullMeta)
		assertStoredPageMeta(t, storedPage(t, h, pageURL), fullMeta)
	})

	t.Run("only the empty columns of a page are filled", func(t *testing.T) {
		// Reaches UpdatePageMetaIfEmpty with a row that gained a value between the
		// check and the update, as a concurrent registration would cause.
		h, _ := newPageMetaHandler(t)
		f := newBookmarksFixture(t, h)
		pageURL := f.url("coalesce")
		page, err := h.queries.GetOrCreatePage(context.Background(), db.GetOrCreatePageParams{ID: uuid.New(), Url: pageURL})
		if err != nil {
			t.Fatal(err)
		}
		textOrNull := func(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }
		if _, err := h.queries.UpdatePageMetaIfEmpty(context.Background(), db.UpdatePageMetaIfEmptyParams{
			ID: page.ID, Title: textOrNull("Winner"),
		}); err != nil {
			t.Fatal(err)
		}

		got, err := h.queries.UpdatePageMetaIfEmpty(context.Background(), db.UpdatePageMetaIfEmptyParams{
			ID: page.ID, Title: textOrNull("Loser"), Description: textOrNull("Filled"), FaviconUrl: textOrNull(""),
		})
		if err != nil {
			t.Fatal(err)
		}
		assertStoredPageMeta(t, got, pagemeta.Meta{Title: "Winner", Description: "Filled"})
	})

	t.Run("a duplicate registration answers 409 and leaves the page alone", func(t *testing.T) {
		h, stub := newPageMetaHandler(t)
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		stub.set(pagemeta.Meta{}, errors.New("unreachable"))
		pageURL := f.url("conflict")
		createAs(t, h, user, bookmarkInput(t, pageURL))

		// The page has no metadata, so the fetch runs before the conflict is
		// found; its result must not be stored.
		stub.set(fullMeta, nil)
		res := createAs(t, h, user, bookmarkInput(t, pageURL))

		if _, ok := res.(*api.CreateBookmarkConflict); !ok {
			t.Fatalf("result = %#v, want *api.CreateBookmarkConflict", res)
		}
		assertStoredPageMeta(t, storedPage(t, h, pageURL), pagemeta.Meta{})
	})

	t.Run("an invalid URL is rejected without a fetch", func(t *testing.T) {
		h, stub := newPageMetaHandler(t)
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)

		res := createAs(t, h, user, bookmarkInput(t, "ftp://example.com/"+f.prefix))

		if _, ok := res.(*api.CreateBookmarkBadRequest); !ok {
			t.Fatalf("result = %#v, want *api.CreateBookmarkBadRequest", res)
		}
		if n := stub.callCount(); n != 0 {
			t.Errorf("fetch calls = %d, want 0", n)
		}
	})
}

// TestCreateBookmarkLive runs CreateBookmark with the production fetcher
// against the real network. It only runs when PAGEMETA_LIVE=1 (and TEST_DATABASE_URL
// is set). The page must be a real one, so it is outside the fixture's URL
// prefix and removed separately; that cleanup is registered first so it runs
// after the fixture deleted the user's bookmark.
func TestCreateBookmarkLive(t *testing.T) {
	if os.Getenv("PAGEMETA_LIVE") != "1" {
		t.Skip("set PAGEMETA_LIVE=1 to fetch a real site")
	}
	h := newTestHandler(t)
	h.setPageMetaFetcher(pagemeta.NewHTTPFetcher())
	const pageURL = "https://go.dev/"
	t.Cleanup(func() {
		if _, err := h.pool.Exec(context.Background(), "DELETE FROM pages WHERE url = $1", pageURL); err != nil {
			t.Logf("cleanup page: %v", err)
		}
	})
	f := newBookmarksFixture(t, h)
	user := f.newUser(t)

	b := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, pageURL)))

	t.Logf("api page: title=%+v description=%+v favicon=%+v", b.Page.Title, b.Page.Description, b.Page.FaviconUrl)
	page := storedPage(t, h, pageURL)
	t.Logf("stored page: title=%+v description=%+v favicon=%+v", page.Title, page.Description, page.FaviconUrl)

	// The content of the site changes, so it is not compared; but a fetch that
	// silently stored nothing must fail the test.
	if !page.Title.Valid && !page.Description.Valid && !page.FaviconUrl.Valid {
		t.Error("no metadata was stored for a real page")
	}
	if b.Page.Title.IsNull() && b.Page.Description.IsNull() && b.Page.FaviconUrl.IsNull() {
		t.Error("the response carries no metadata for a real page")
	}
}

func TestCreateBookmarkWithoutFetcherDoesNotFetch(t *testing.T) {
	h := newTestHandler(t)
	if h.meta != nil {
		t.Fatal("newTestHandler configured a fetcher; New must not fetch unless asked to")
	}
	f := newBookmarksFixture(t, h)
	user := f.newUser(t)

	b := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("nofetch"))))

	assertAPIPageMeta(t, b.Page, pagemeta.Meta{})
}
