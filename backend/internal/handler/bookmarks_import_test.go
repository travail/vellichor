package handler

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	ht "github.com/ogen-go/ogen/http"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/bookmarkhtml"
)

// --- tests that need no database ---

func TestPlanImport(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	past := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)

	plan := planImport([]bookmarkhtml.Bookmark{
		{URL: "https://example.com/b", Title: "B", AddedAt: past, Tags: []string{"z", "a", "a", strings.Repeat("x", 101), "bad\x00name"}},
		{URL: "javascript:alert(1)"},
		{URL: ""},
		{URL: "ftp://example.com/file"},
		{URL: "https:///no-host"},
		{URL: "https://example.com/" + strings.Repeat("p", importMaxURLLength)},
		{URL: "https://example.com/a", Title: "https://example.com/a", Description: "d\x00esc"},
		{URL: "https://example.com/b", Title: "again"},
		{URL: "https://example.com/future", AddedAt: now.Add(time.Hour)},
		{URL: "https://example.com/long", Title: strings.Repeat("あ", 300)},
	}, now)

	if plan.invalid != 5 {
		t.Errorf("invalid = %d, want 5", plan.invalid)
	}
	if plan.skipped != 1 {
		t.Errorf("skipped = %d, want 1 (the repeated URL)", plan.skipped)
	}
	var urls []string
	for _, it := range plan.items {
		urls = append(urls, it.url)
	}
	wantURLs := []string{"https://example.com/a", "https://example.com/b", "https://example.com/future", "https://example.com/long"}
	if !reflect.DeepEqual(urls, wantURLs) {
		t.Fatalf("items = %v, want %v sorted by URL", urls, wantURLs)
	}

	a, b, future, long := plan.items[0], plan.items[1], plan.items[2], plan.items[3]
	if a.title != "" {
		t.Errorf("title equal to the URL = %q, want it dropped", a.title)
	}
	if a.description != "desc" {
		t.Errorf("description = %q, want control characters removed", a.description)
	}
	if !a.createdAt.Equal(now) {
		t.Errorf("createdAt without ADD_DATE = %v, want now", a.createdAt)
	}
	if b.title != "B" || !b.createdAt.Equal(past) {
		t.Errorf("b = %+v, want the first occurrence with its ADD_DATE", b)
	}
	if want := []string{"a", "z"}; !reflect.DeepEqual(b.tags, want) {
		t.Errorf("tags = %v, want %v (unstorable names dropped, the rest sorted and unique)", b.tags, want)
	}
	if !future.createdAt.Equal(now) {
		t.Errorf("createdAt in the future = %v, want now", future.createdAt)
	}
	if n := len([]rune(long.title)); n != maxPageTitleLength {
		t.Errorf("long title has %d runes, want %d", n, maxPageTitleLength)
	}
}

func TestLimitImportBody(t *testing.T) {
	tokens := auth.NewTokenService([]byte("test-secret-test-secret-test-secret"), time.Hour)
	valid, err := tokens.Issue(uuid.New())
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	other, err := auth.NewTokenService([]byte("another-secret-another-secret-12"), time.Hour).Issue(uuid.New())
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}

	var gotBody []byte
	called := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusNoContent)
	})
	h := LimitImportBody(next, tokens)

	// do sends one request through the wrapper and records what the API saw.
	do := func(method, path, authorization string, body io.Reader, contentLength int64) *httptest.ResponseRecorder {
		called, gotBody = false, nil
		r := httptest.NewRequest(method, path, body)
		r.ContentLength = contentLength
		if authorization != "" {
			r.Header.Set("Authorization", authorization)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	bearer := "Bearer " + valid
	exact := bytes.Repeat([]byte("x"), ImportMaxRequestBytes)
	over := bytes.Repeat([]byte("x"), ImportMaxRequestBytes+1)

	t.Run("a body of exactly the limit passes unchanged", func(t *testing.T) {
		w := do(http.MethodPost, "/bookmarks/import", bearer, bytes.NewReader(exact), int64(len(exact)))
		if w.Code != http.StatusNoContent || !bytes.Equal(gotBody, exact) {
			t.Errorf("status = %d, body intact = %v", w.Code, bytes.Equal(gotBody, exact))
		}
	})
	t.Run("the Bearer scheme is matched case-insensitively, like the security layer does", func(t *testing.T) {
		w := do(http.MethodPost, "/bookmarks/import", "bearer "+valid, bytes.NewReader(over), -1)
		assertImportTooLarge(t, w, called)
	})
	t.Run("a declared length over the limit is 413 without reading", func(t *testing.T) {
		body := &countingReader{r: strings.NewReader("x")}
		w := do(http.MethodPost, "/bookmarks/import", bearer, body, ImportMaxRequestBytes+1)
		assertImportTooLarge(t, w, called)
		if body.n != 0 {
			t.Errorf("read %d bytes, want none", body.n)
		}
	})
	t.Run("a body over the limit behind a small Content-Length is 413", func(t *testing.T) {
		w := do(http.MethodPost, "/bookmarks/import", bearer, bytes.NewReader(over), 10)
		assertImportTooLarge(t, w, called)
	})
	t.Run("a chunked body over the limit is 413", func(t *testing.T) {
		w := do(http.MethodPost, "/bookmarks/import", bearer, bytes.NewReader(over), -1)
		assertImportTooLarge(t, w, called)
	})
	t.Run("a body that fails to read is a JSON 400", func(t *testing.T) {
		w := do(http.MethodPost, "/bookmarks/import", bearer, io.MultiReader(strings.NewReader("x"), errReader{}), -1)
		if w.Code != http.StatusBadRequest || w.Header().Get("Content-Type") != "application/json" || !strings.Contains(w.Body.String(), `"message"`) {
			t.Errorf("status = %d, Content-Type = %q, body = %q, want a JSON 400", w.Code, w.Header().Get("Content-Type"), w.Body.String())
		}
	})
	t.Run("a request without a valid token is passed on without reading its body", func(t *testing.T) {
		// The API stand-in ignores the body, so any byte read is the wrapper's.
		passThrough := LimitImportBody(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}), tokens)

		for name, authorization := range map[string]string{
			"no header":       "",
			"another scheme":  "Basic " + valid,
			"no token":        "Bearer",
			"empty token":     "Bearer ",
			"malformed token": "Bearer not-a-jwt",
			"another secret":  "Bearer " + other,
		} {
			body := &countingReader{r: bytes.NewReader(over)}
			r := httptest.NewRequest(http.MethodPost, "/bookmarks/import", body)
			r.ContentLength = int64(len(over))
			if authorization != "" {
				r.Header.Set("Authorization", authorization)
			}
			w := httptest.NewRecorder()
			passThrough.ServeHTTP(w, r)
			if w.Code != http.StatusNoContent {
				t.Errorf("%s: status = %d, want the request passed on (the security layer answers 401)", name, w.Code)
			}
			if body.n != 0 {
				t.Errorf("%s: read %d bytes of the body, want none", name, body.n)
			}
		}
	})
	t.Run("other routes and methods are not touched", func(t *testing.T) {
		for _, tc := range []struct{ method, path string }{
			{http.MethodPost, "/bookmarks"},
			{http.MethodGet, "/bookmarks/import"},
			{http.MethodPost, "/bookmarks/import/x"},
		} {
			w := do(tc.method, tc.path, bearer, bytes.NewReader(over), int64(len(over)))
			if w.Code != http.StatusNoContent || len(gotBody) != len(over) {
				t.Errorf("%s %s: status = %d, read %d bytes, want it passed through", tc.method, tc.path, w.Code, len(gotBody))
			}
		}
	})
}

// countingReader counts the bytes read from it.
type countingReader struct {
	r io.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func assertImportTooLarge(t *testing.T, w *httptest.ResponseRecorder, nextCalled bool) {
	t.Helper()
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d, want 413", w.Code)
	}
	if nextCalled {
		t.Errorf("the request reached the API")
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
}

// --- tests that need the database ---

func importAs(t *testing.T, h *Handler, userID uuid.UUID, content string) api.ImportBookmarksRes {
	t.Helper()
	res, err := h.ImportBookmarks(bookmarksAuthedContext(t, h, userID), &api.ImportBookmarksReq{
		File: ht.MultipartFile{Name: "bookmarks.html", File: strings.NewReader(content), Size: int64(len(content))},
	})
	if err != nil {
		t.Fatalf("ImportBookmarks: %v", err)
	}
	return res
}

func mustImported(t *testing.T, res api.ImportBookmarksRes) api.ImportResult {
	t.Helper()
	r, ok := res.(*api.ImportResult)
	if !ok {
		t.Fatalf("ImportBookmarks result = %#v, want *api.ImportResult", res)
	}
	return *r
}

// importFile builds a Netscape bookmark file from the <DT> lines.
func importFile(lines ...string) string {
	return "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<TITLE>Bookmarks</TITLE>\n<H1>Bookmarks</H1>\n<DL><p>\n" +
		strings.Join(lines, "\n") + "\n</DL><p>\n"
}

func TestImportBookmarks(t *testing.T) {
	h := newTestHandler(t)

	t.Run("registers links as private bookmarks with folder tags, TAGS, dates and page metadata", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		file := importFile(
			`<DT><H3>Bookmarks bar</H3>`,
			`<DL><p>`,
			`<DT><A HREF="`+f.url("top")+`" ADD_DATE="1600000000">Top</A>`,
			`<DT><H3>`+f.tag("dev")+`</H3>`,
			`<DL><p>`,
			`<DT><A HREF="`+f.url("dev")+`" TAGS="`+f.tag("web")+`, `+f.tag("go")+`">Dev &amp; page</A>`,
			`<DD>a description`,
			`</DL><p>`,
			`</DL><p>`,
		)

		res := mustImported(t, importAs(t, h, user, file))
		if want := (api.ImportResult{Imported: 2}); res != want {
			t.Fatalf("result = %+v, want %+v", res, want)
		}

		var isPublic bool
		var createdAt, updatedAt time.Time
		var legacyTags *string
		if err := h.pool.QueryRow(context.Background(),
			`SELECT b.is_public, b.created_at, b.updated_at, b.tags FROM bookmarks b JOIN pages p ON p.id = b.page_id
			 WHERE b.user_id = $1 AND p.url = $2`, user, f.url("top")).Scan(&isPublic, &createdAt, &updatedAt, &legacyTags); err != nil {
			t.Fatalf("select bookmark: %v", err)
		}
		if isPublic {
			t.Errorf("imported bookmark is public")
		}
		if want := time.Unix(1600000000, 0); !createdAt.Equal(want) || !updatedAt.Equal(want) {
			t.Errorf("created_at, updated_at = %v, %v, want both %v", createdAt, updatedAt, want)
		}
		if legacyTags != nil {
			t.Errorf("bookmarks.tags = %q, want NULL", *legacyTags)
		}
		if n := f.count(t, `SELECT count(*) FROM bookmarks WHERE user_id = $1 AND created_at > now() - interval '1 hour'`, user); n != 1 {
			t.Errorf("bookmarks without ADD_DATE created just now = %d, want 1", n)
		}

		var title, desc *string
		if err := h.pool.QueryRow(context.Background(), `SELECT title, description FROM pages WHERE url = $1`, f.url("dev")).Scan(&title, &desc); err != nil {
			t.Fatalf("select page: %v", err)
		}
		if title == nil || *title != "Dev & page" || desc == nil || *desc != "a description" {
			t.Errorf("page title, description = %v, %v, want %q, %q", title, desc, "Dev & page", "a description")
		}

		// "Bookmarks bar" is a container, not a tag: nothing is tagged with it.
		devTags := f.tagNamesOf(t, user, f.url("dev"))
		if want := []string{f.tag("dev"), f.tag("go"), f.tag("web")}; !reflect.DeepEqual(devTags, want) {
			t.Errorf("tags of the dev link = %v, want %v", devTags, want)
		}
		if got := f.tagNamesOf(t, user, f.url("top")); len(got) != 0 {
			t.Errorf("tags of the top link = %v, want none", got)
		}
		for _, name := range []string{"dev", "go", "web"} {
			if n := f.tagCount(t, f.tag(name)); n != 1 {
				t.Errorf("bookmark_count of %s = %d, want 1", name, n)
			}
		}
	})

	t.Run("skips a URL the user has, and creates nothing for it", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		existing := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("a"), f.tag("keep"))))

		file := importFile(
			`<DT><A HREF="`+f.url("a")+`" TAGS="`+f.tag("fromfile")+`">A</A>`,
			`<DT><A HREF="`+f.url("a")+`">A again</A>`,
		)
		res := mustImported(t, importAs(t, h, user, file))
		if want := (api.ImportResult{Skipped: 2}); res != want {
			t.Fatalf("result = %+v, want %+v", res, want)
		}

		if got := f.tagNamesOf(t, user, f.url("a")); !reflect.DeepEqual(got, []string{f.tag("keep")}) {
			t.Errorf("tags of the existing bookmark = %v, want it unchanged", got)
		}
		if n := f.tagCount(t, f.tag("fromfile")); n != -1 {
			t.Errorf("a tag only a skipped link had exists (bookmark_count %d); want no row", n)
		}
		if n := f.count(t, `SELECT count(*) FROM bookmarks WHERE id = $1`, existing.ID); n != 1 {
			t.Errorf("the existing bookmark is gone")
		}
		if n := f.count(t, `SELECT count(*) FROM bookmarks WHERE user_id = $1`, user); n != 1 {
			t.Errorf("bookmarks = %d, want 1", n)
		}
	})

	t.Run("a repeated URL in the file is imported once", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		file := importFile(
			`<DT><A HREF="`+f.url("a")+`" TAGS="`+f.tag("first")+`">First</A>`,
			`<DT><A HREF="`+f.url("a")+`" TAGS="`+f.tag("second")+`">Second</A>`,
		)
		res := mustImported(t, importAs(t, h, user, file))
		if want := (api.ImportResult{Imported: 1, Skipped: 1}); res != want {
			t.Fatalf("result = %+v, want %+v", res, want)
		}
		if got := f.tagNamesOf(t, user, f.url("a")); !reflect.DeepEqual(got, []string{f.tag("first")}) {
			t.Errorf("tags = %v, want those of the first occurrence", got)
		}
	})

	t.Run("counts links that cannot be registered, and a file of only those is a 200", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		file := importFile(
			`<DT><A HREF="javascript:alert(1)">bookmarklet</A>`,
			`<DT><A HREF="place:sort=8">smart folder</A>`,
			`<DT><A>no href</A>`,
		)
		res := mustImported(t, importAs(t, h, user, file))
		if want := (api.ImportResult{Invalid: 3}); res != want {
			t.Errorf("result = %+v, want %+v", res, want)
		}
		if n := f.count(t, `SELECT count(*) FROM bookmarks WHERE user_id = $1`, user); n != 0 {
			t.Errorf("bookmarks = %d, want 0", n)
		}
	})

	t.Run("fills only the page metadata that is empty", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		owner, importer := f.newUser(t), f.newUser(t)
		mustBookmark(t, createAs(t, h, owner, bookmarkInput(t, f.url("known"))))
		if _, err := h.pool.Exec(context.Background(), `UPDATE pages SET title = 'Stored title' WHERE url = $1`, f.url("known")); err != nil {
			t.Fatalf("set title: %v", err)
		}

		file := importFile(
			`<DT><A HREF="`+f.url("known")+`">File title</A>`+"\n<DD>file description",
			`<DT><A HREF="`+f.url("untitled")+`">`+f.url("untitled")+`</A>`,
		)
		res := mustImported(t, importAs(t, h, importer, file))
		if want := (api.ImportResult{Imported: 2}); res != want {
			t.Fatalf("result = %+v, want %+v", res, want)
		}

		var title, desc *string
		if err := h.pool.QueryRow(context.Background(), `SELECT title, description FROM pages WHERE url = $1`, f.url("known")).Scan(&title, &desc); err != nil {
			t.Fatalf("select page: %v", err)
		}
		if title == nil || *title != "Stored title" {
			t.Errorf("title = %v, want the stored one kept", title)
		}
		if desc == nil || *desc != "file description" {
			t.Errorf("description = %v, want the empty one filled", desc)
		}
		if err := h.pool.QueryRow(context.Background(), `SELECT title, description FROM pages WHERE url = $1`, f.url("untitled")).Scan(&title, &desc); err != nil {
			t.Fatalf("select page: %v", err)
		}
		if title != nil || desc != nil {
			t.Errorf("title, description of the untitled link = %v, %v, want NULL, NULL", title, desc)
		}
	})

	t.Run("each user gets their own bookmark of the same URL", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		a, b := f.newUser(t), f.newUser(t)
		file := importFile(`<DT><A HREF="` + f.url("shared") + `" TAGS="` + f.tag("t") + `">S</A>`)
		for _, u := range []uuid.UUID{a, b} {
			if res := mustImported(t, importAs(t, h, u, file)); res.Imported != 1 {
				t.Errorf("result = %+v, want 1 imported", res)
			}
		}
		if n := f.tagCount(t, f.tag("t")); n != 2 {
			t.Errorf("bookmark_count = %d, want 2", n)
		}
	})

	t.Run("rejects a file with no links, a file with too many, and a file that is too large", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)

		if res := importAs(t, h, user, "<html><body>not bookmarks</body></html>"); !isImportBadRequest(res) {
			t.Errorf("no links: result = %#v, want 400", res)
		}

		lines := make([]string, importMaxBookmarks+1)
		for i := range lines {
			lines[i] = fmt.Sprintf(`<DT><A HREF="%s">n</A>`, f.url(fmt.Sprint(i)))
		}
		if res := importAs(t, h, user, importFile(lines...)); !isImportTooLarge(res) {
			t.Errorf("too many links: result = %#v, want 413", res)
		}
		if n := f.count(t, `SELECT count(*) FROM bookmarks WHERE user_id = $1`, user); n != 0 {
			t.Errorf("bookmarks after the rejected files = %d, want 0", n)
		}

		// importMaxBookmarks links are fine.
		if res := mustImported(t, importAs(t, h, user, importFile(lines[:importMaxBookmarks]...))); res.Imported != importMaxBookmarks {
			t.Errorf("at the limit: result = %+v, want %d imported", res, importMaxBookmarks)
		}

		big, err := h.ImportBookmarks(bookmarksAuthedContext(t, h, user), &api.ImportBookmarksReq{
			File: ht.MultipartFile{Name: "big.html", File: strings.NewReader(importFile()), Size: importMaxFileBytes + 1},
		})
		if err != nil || !isImportTooLarge(big) {
			t.Errorf("large file: result = %#v, %v, want 413", big, err)
		}
	})

	t.Run("a failure leaves nothing behind", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		fn := "import_fail_" + f.prefix
		for _, stmt := range []string{
			fmt.Sprintf(`CREATE FUNCTION %s() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'forced failure'; END $$`, fn),
			fmt.Sprintf(`CREATE TRIGGER %s BEFORE INSERT ON tags FOR EACH ROW WHEN (NEW.name = '%s') EXECUTE FUNCTION %s()`, fn, f.tag("zboom"), fn),
		} {
			if _, err := h.pool.Exec(context.Background(), stmt); err != nil {
				t.Fatalf("%s: %v", stmt, err)
			}
		}
		t.Cleanup(func() {
			_, _ = h.pool.Exec(context.Background(), fmt.Sprintf(`DROP TRIGGER IF EXISTS %s ON tags`, fn))
			_, _ = h.pool.Exec(context.Background(), fmt.Sprintf(`DROP FUNCTION IF EXISTS %s()`, fn))
		})

		// The tag that fails is written last, after the bookmarks and the
		// other tag.
		file := importFile(
			`<DT><A HREF="`+f.url("a")+`" TAGS="`+f.tag("ok")+`">A</A>`,
			`<DT><A HREF="`+f.url("b")+`" TAGS="`+f.tag("zboom")+`">B</A>`,
		)
		_, err := h.ImportBookmarks(bookmarksAuthedContext(t, h, user), &api.ImportBookmarksReq{
			File: ht.MultipartFile{Name: "f.html", File: strings.NewReader(file), Size: int64(len(file))},
		})
		if err == nil {
			t.Fatalf("ImportBookmarks succeeded, want the forced failure")
		}
		if n := f.count(t, `SELECT count(*) FROM bookmarks WHERE user_id = $1`, user); n != 0 {
			t.Errorf("bookmarks = %d, want 0", n)
		}
		if n := f.count(t, `SELECT count(*) FROM tags WHERE name LIKE $1`, f.prefix+"%"); n != 0 {
			t.Errorf("tags = %d, want 0", n)
		}
	})

	t.Run("concurrent imports and bookmark creations with the same pages and tags do not deadlock", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		const links = 12
		var imports, creates []string
		for i := range links {
			tags := f.tag("t1") + "," + f.tag("t2") + "," + f.tag("t3")
			imports = append(imports, fmt.Sprintf(`<DT><A HREF="%s" TAGS="%s">n</A>`, f.url(fmt.Sprint(i)), tags))
			creates = append(creates, f.url(fmt.Sprint(i)))
		}
		file := importFile(imports...)

		importers := []uuid.UUID{f.newUser(t), f.newUser(t), f.newUser(t)}
		creator := f.newUser(t)

		var wg sync.WaitGroup
		results := make([]api.ImportResult, len(importers))
		errs := make(chan error, 64)
		for i, u := range importers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				res, err := h.ImportBookmarks(bookmarksAuthedContext(t, h, u), &api.ImportBookmarksReq{
					File: ht.MultipartFile{Name: "f.html", File: strings.NewReader(file), Size: int64(len(file))},
				})
				if err != nil {
					errs <- err
					return
				}
				results[i] = *res.(*api.ImportResult)
			}()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			// The tags in the reverse of the importers' order.
			for i := len(creates) - 1; i >= 0; i-- {
				if _, err := h.CreateBookmark(bookmarksAuthedContext(t, h, creator), bookmarkInput(t, creates[i], f.tag("t3"), f.tag("t2"), f.tag("t1"))); err != nil {
					errs <- err
					return
				}
			}
		}()
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Errorf("concurrent request failed: %v", err)
		}
		for i, res := range results {
			if res.Imported != links {
				t.Errorf("importer %d: %+v, want %d imported", i, res, links)
			}
		}
		if want := links * (len(importers) + 1); f.tagCount(t, f.tag("t1")) != want {
			t.Errorf("bookmark_count of t1 = %d, want %d", f.tagCount(t, f.tag("t1")), want)
		}
	})

	t.Run("the same user importing the same file twice at once imports every link once", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		var lines []string
		for i := range 20 {
			lines = append(lines, fmt.Sprintf(`<DT><A HREF="%s" TAGS="%s">n</A>`, f.url(fmt.Sprint(i)), f.tag("t")))
		}
		file := importFile(lines...)

		var wg sync.WaitGroup
		results := make([]api.ImportResult, 2)
		for i := range results {
			wg.Add(1)
			go func() {
				defer wg.Done()
				res, err := h.ImportBookmarks(bookmarksAuthedContext(t, h, user), &api.ImportBookmarksReq{
					File: ht.MultipartFile{Name: "f.html", File: strings.NewReader(file), Size: int64(len(file))},
				})
				if err != nil {
					t.Errorf("ImportBookmarks: %v", err)
					return
				}
				results[i] = *res.(*api.ImportResult)
			}()
		}
		wg.Wait()
		if got := results[0].Imported + results[1].Imported; got != 20 {
			t.Errorf("imported = %d + %d, want 20 in all", results[0].Imported, results[1].Imported)
		}
		if got := results[0].Skipped + results[1].Skipped; got != 20 {
			t.Errorf("skipped = %d + %d, want 20 in all", results[0].Skipped, results[1].Skipped)
		}
		if n := f.tagCount(t, f.tag("t")); n != 20 {
			t.Errorf("bookmark_count = %d, want 20", n)
		}
	})
}

func isImportBadRequest(res api.ImportBookmarksRes) bool {
	_, ok := res.(*api.ImportBookmarksBadRequest)
	return ok
}

func isImportTooLarge(res api.ImportBookmarksRes) bool {
	_, ok := res.(*api.ImportBookmarksRequestEntityTooLarge)
	return ok
}

// tagNamesOf returns the sorted names of the tags of the user's bookmark of
// pageURL.
func (f *bookmarksFixture) tagNamesOf(t *testing.T, userID uuid.UUID, pageURL string) []string {
	t.Helper()
	rows, err := f.h.pool.Query(context.Background(), `
		SELECT t.name FROM tags t
		JOIN bookmark_tags bt ON bt.tag_id = t.id
		JOIN bookmarks b ON b.id = bt.bookmark_id
		JOIN pages p ON p.id = b.page_id
		WHERE b.user_id = $1 AND p.url = $2
		ORDER BY t.name`, userID, pageURL)
	if err != nil {
		t.Fatalf("select tags: %v", err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan: %v", err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	return names
}

// The import over real HTTP: routing, multipart decoding, authentication and
// the body limit.
func TestImportBookmarksHTTP(t *testing.T) {
	h := newTestHandler(t)
	f := newBookmarksFixture(t, h)
	user := f.newUser(t)

	server, err := api.NewServer(h, auth.NewSecurityHandler(h.tokens), api.WithMaxMultipartMemory(ImportMaxRequestBytes))
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ts := httptest.NewServer(LimitImportBody(server, h.tokens))
	t.Cleanup(ts.Close)

	post := func(token, field, content string) *http.Response {
		t.Helper()
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		w, err := mw.CreateFormFile(field, "bookmarks.html")
		if err != nil {
			t.Fatalf("CreateFormFile: %v", err)
		}
		_, _ = io.WriteString(w, content)
		_ = mw.Close()

		req, err := http.NewRequest(http.MethodPost, ts.URL+"/bookmarks/import", &body)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		req.Header.Set("Content-Type", mw.FormDataContentType())
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("Do: %v", err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		return resp
	}
	token := tagsBearerToken(t, h, user)

	t.Run("imports a file", func(t *testing.T) {
		resp := post(token, "file", importFile(`<DT><A HREF="`+f.url("http")+`" TAGS="`+f.tag("t")+`">Over HTTP</A>`))
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"imported":1`) {
			t.Errorf("status = %d, body = %s, want 200 with imported 1", resp.StatusCode, body)
		}
		if n := f.count(t, `SELECT count(*) FROM bookmarks WHERE user_id = $1`, user); n != 1 {
			t.Errorf("bookmarks = %d, want 1", n)
		}
	})
	t.Run("a file of exactly the size limit is accepted", func(t *testing.T) {
		// One link, then padding (comments, so no token is large) up to
		// importMaxFileBytes in all.
		file := importFile(`<DT><A HREF="` + f.url("exact") + `">E</A>`)
		filler := "<!--" + strings.Repeat("x", 1000) + "-->\n"
		for len(file)+len(filler) <= importMaxFileBytes {
			file += filler
		}
		file += strings.Repeat("\n", importMaxFileBytes-len(file))
		if len(file) != importMaxFileBytes {
			t.Fatalf("test file is %d bytes, want %d", len(file), importMaxFileBytes)
		}
		resp := post(token, "file", file)
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("status = %d, body = %.200s, want 200", resp.StatusCode, body)
		}
	})
	t.Run("a file over the size limit is 413 for an authenticated user", func(t *testing.T) {
		// post sets the Authorization header whenever it is given a token.
		resp := post(token, "file", strings.Repeat("x", ImportMaxRequestBytes))
		if resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Errorf("status = %d, want 413", resp.StatusCode)
		}
	})
	t.Run("an oversized file without a token is 401, not 413", func(t *testing.T) {
		if resp := post("", "file", strings.Repeat("x", ImportMaxRequestBytes)); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", resp.StatusCode)
		}
	})
	t.Run("an oversized file with an invalid token is 401, not 413", func(t *testing.T) {
		if resp := post("not-a-jwt", "file", strings.Repeat("x", ImportMaxRequestBytes)); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", resp.StatusCode)
		}
	})
	t.Run("no token is 401", func(t *testing.T) {
		if resp := post("", "file", importFile()); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", resp.StatusCode)
		}
	})
	t.Run("a request without the file field is 400", func(t *testing.T) {
		if resp := post(token, "other", importFile()); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("status = %d, want 400", resp.StatusCode)
		}
	})
}
