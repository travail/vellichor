package handler

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
)

const (
	maxTagNameLength   = 100
	maxURLLength       = 2048
	maxTagsPerBookmark = 50
)

func updateAs(t *testing.T, h *testHandler, userID, id uuid.UUID, req *api.BookmarkInput) api.UpdateBookmarkRes {
	t.Helper()
	res, err := h.UpdateBookmark(bookmarksAuthedContext(t, h, userID), req, api.UpdateBookmarkParams{ID: id})
	if err != nil {
		t.Fatalf("UpdateBookmark: %v", err)
	}
	return res
}

func mustUpdated(t *testing.T, res api.UpdateBookmarkRes) *api.Bookmark {
	t.Helper()
	b, ok := res.(*api.Bookmark)
	if !ok {
		t.Fatalf("UpdateBookmark result = %#v, want *api.Bookmark", res)
	}
	return b
}

func deleteAs(t *testing.T, h *testHandler, userID, id uuid.UUID) api.DeleteBookmarkRes {
	t.Helper()
	res, err := h.DeleteBookmark(bookmarksAuthedContext(t, h, userID), api.DeleteBookmarkParams{ID: id})
	if err != nil {
		t.Fatalf("DeleteBookmark: %v", err)
	}
	return res
}

func getAs(t *testing.T, h *testHandler, userID, id uuid.UUID) api.GetBookmarkRes {
	t.Helper()
	res, err := h.GetBookmark(bookmarksAuthedContext(t, h, userID), api.GetBookmarkParams{ID: id})
	if err != nil {
		t.Fatalf("GetBookmark: %v", err)
	}
	return res
}

// tagExists reports whether the named tag row exists in tags.
func (f *bookmarksFixture) tagExists(t *testing.T, name string) bool {
	t.Helper()
	return f.count(t, "SELECT count(*) FROM tags WHERE name = $1", name) > 0
}

// linkCount returns how many bookmark_tags rows reference the named tag.
func (f *bookmarksFixture) linkCount(t *testing.T, name string) int {
	t.Helper()
	return f.count(t, "SELECT count(*) FROM bookmark_tags bt JOIN tags t ON t.id = bt.tag_id WHERE t.name = $1", name)
}

func TestUpdateBookmark(t *testing.T) {
	h := newTestHandler(t)

	t.Run("replaces rate, visibility and tags and keeps the page and created_at", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		created := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("a"), f.tag("old"), f.tag("kept"))))

		req := bookmarkInput(t, f.url("a"), f.tag("new"), f.tag("kept"))
		req.Rate = api.NewOptNilInt(4)
		req.IsPublic = api.NewOptBool(true)
		got := mustUpdated(t, updateAs(t, h, user, created.ID, req))

		if got.ID != created.ID {
			t.Errorf("id = %v, want %v", got.ID, created.ID)
		}
		if v, ok := got.Rate.Get(); !ok || v != 4 {
			t.Errorf("rate = %v (set %v), want 4", v, ok)
		}
		if !got.IsPublic {
			t.Errorf("isPublic = false, want true")
		}
		if want := []string{f.tag("kept"), f.tag("new")}; !slices.Equal(bookmarkTagNames(got), want) {
			t.Errorf("tags = %v, want %v", bookmarkTagNames(got), want)
		}
		if got.Page.ID != created.Page.ID || got.Page.URL.String() != f.url("a") {
			t.Errorf("page = %+v, want the page of the created bookmark", got.Page)
		}
		if !got.CreatedAt.Equal(created.CreatedAt) {
			t.Errorf("created_at = %v, want %v", got.CreatedAt, created.CreatedAt)
		}
		if !got.UpdatedAt.After(created.UpdatedAt) {
			t.Errorf("updated_at = %v, want after %v", got.UpdatedAt, created.UpdatedAt)
		}

		// The response is what GET returns afterwards.
		read, ok := getAs(t, h, user, created.ID).(*api.Bookmark)
		if !ok {
			t.Fatal("GetBookmark after update did not return a bookmark")
		}
		if read.IsPublic != got.IsPublic || !slices.Equal(bookmarkTagNames(read), bookmarkTagNames(got)) || !read.UpdatedAt.Equal(got.UpdatedAt) {
			t.Errorf("GET = %+v, want it to match the PUT response %+v", read, got)
		}
	})

	t.Run("an omitted or null rate clears it, omitted tags clear the tags, omitted isPublic is false", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)

		seed := func(suffix string) *api.Bookmark {
			req := bookmarkInput(t, f.url(suffix), f.tag("t"))
			req.Rate = api.NewOptNilInt(5)
			req.IsPublic = api.NewOptBool(true)
			return mustBookmark(t, createAs(t, h, user, req))
		}

		omitted := seed("omitted")
		got := mustUpdated(t, updateAs(t, h, user, omitted.ID, bookmarkInput(t, f.url("omitted"))))
		if !got.Rate.IsNull() {
			t.Errorf("omitted rate: rate = %+v, want null", got.Rate)
		}
		if got.IsPublic {
			t.Errorf("omitted isPublic: isPublic = true, want false")
		}
		if got.Tags == nil || len(got.Tags) != 0 {
			t.Errorf("omitted tags: Tags = %#v, want an empty non-nil slice", got.Tags)
		}

		explicit := seed("null")
		req := bookmarkInput(t, f.url("null"), f.tag("t"))
		req.Rate.SetToNull()
		got = mustUpdated(t, updateAs(t, h, user, explicit.ID, req))
		if !got.Rate.IsNull() {
			t.Errorf("null rate: rate = %+v, want null", got.Rate)
		}
		if len(got.Tags) != 1 {
			t.Errorf("null rate: tags = %v, want the one tag kept", bookmarkTagNames(got))
		}
	})

	t.Run("only the difference changes bookmark_tags; shared tags and unused tag rows stay", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		a, b := f.newUser(t), f.newUser(t)
		first := mustBookmark(t, createAs(t, h, a, bookmarkInput(t, f.url("1"), f.tag("x"), f.tag("y"))))
		mustBookmark(t, createAs(t, h, b, bookmarkInput(t, f.url("2"), f.tag("y"), f.tag("z"))))

		mustUpdated(t, updateAs(t, h, a, first.ID, bookmarkInput(t, f.url("1"), f.tag("y"), f.tag("w"))))

		for name, want := range map[string]int{
			f.tag("x"): 0, // removed: no links left, though the tag row stays
			f.tag("y"): 2, // kept, and shared with the other user
			f.tag("w"): 1, // added
			f.tag("z"): 1, // other user's tag, untouched
		} {
			if got := f.linkCount(t, name); got != want {
				t.Errorf("linkCount of %q = %d, want %d", name, got, want)
			}
		}
		if !f.tagExists(t, f.tag("x")) {
			t.Errorf("unused tag row %q was deleted", f.tag("x"))
		}
	})

	t.Run("tag names are normalized like on registration", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		created := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("n"))))

		got := mustUpdated(t, updateAs(t, h, user, created.ID,
			bookmarkInput(t, f.url("n"), "  "+f.tag("b")+"  ", f.tag("a"), f.tag("b"), "")))
		if want := []string{f.tag("a"), f.tag("b")}; !slices.Equal(bookmarkTagNames(got), want) {
			t.Errorf("tags = %v, want %v", bookmarkTagNames(got), want)
		}
		for _, name := range []string{f.tag("a"), f.tag("b")} {
			if got := f.linkCount(t, name); got != 1 {
				t.Errorf("linkCount of %q = %d, want 1", name, got)
			}
		}
	})

	t.Run("a different url responds 400 and changes nothing", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		created := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("a"), f.tag("t"))))

		res := updateAs(t, h, user, created.ID, bookmarkInput(t, f.url("other"), f.tag("changed")))
		if _, ok := res.(*api.UpdateBookmarkBadRequest); !ok {
			t.Fatalf("result = %#v, want *api.UpdateBookmarkBadRequest", res)
		}
		read := getAs(t, h, user, created.ID).(*api.Bookmark)
		if want := []string{f.tag("t")}; !slices.Equal(bookmarkTagNames(read), want) {
			t.Errorf("tags after the rejected update = %v, want %v", bookmarkTagNames(read), want)
		}
		if f.tagExists(t, f.tag("changed")) {
			t.Errorf("tag of the rejected update was created")
		}
	})

	t.Run("invalid tag names respond 400", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		created := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("a"))))

		for name, tag := range map[string]string{
			"too long":          strings.Repeat("a", maxTagNameLength+1),
			"control character": "a\x00b",
		} {
			res := updateAs(t, h, user, created.ID, bookmarkInput(t, f.url("a"), tag))
			if _, ok := res.(*api.UpdateBookmarkBadRequest); !ok {
				t.Errorf("%s: result = %#v, want *api.UpdateBookmarkBadRequest", name, res)
			}
		}
	})

	t.Run("another user's bookmark and a missing ID respond 404, whatever the url", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		owner, other := f.newUser(t), f.newUser(t)
		created := mustBookmark(t, createAs(t, h, owner, bookmarkInput(t, f.url("a"), f.tag("t"))))

		for name, req := range map[string]*api.BookmarkInput{
			"same url":      bookmarkInput(t, f.url("a"), f.tag("hijack")),
			"different url": bookmarkInput(t, f.url("other"), f.tag("hijack")),
		} {
			if _, ok := updateAs(t, h, other, created.ID, req).(*api.UpdateBookmarkNotFound); !ok {
				t.Errorf("%s: other user's update did not respond 404", name)
			}
		}
		if _, ok := updateAs(t, h, owner, uuid.New(), bookmarkInput(t, f.url("a"))).(*api.UpdateBookmarkNotFound); !ok {
			t.Error("missing ID did not respond 404")
		}

		read := getAs(t, h, owner, created.ID).(*api.Bookmark)
		if want := []string{f.tag("t")}; !slices.Equal(bookmarkTagNames(read), want) {
			t.Errorf("owner's tags = %v, want %v", bookmarkTagNames(read), want)
		}
		if f.tagExists(t, f.tag("hijack")) {
			t.Errorf("tag of the rejected update was created")
		}
	})

	t.Run("the page.url returned by GET is accepted back unchanged", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		for name, raw := range map[string]string{
			"query":           f.url("q") + "?a=1&b=two%20words",
			"fragment":        f.url("f") + "#section-2",
			"percent-encoded": f.url("caf%C3%A9/%E6%97%A5%E6%9C%AC"),
			"all of them":     f.url("all%2Fslash") + "?x=%E2%9C%93&y=#frag%20ment",
		} {
			created := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, raw)))
			read := getAs(t, h, user, created.ID).(*api.Bookmark)

			req := &api.BookmarkInput{URL: read.Page.URL, Tags: []string{f.tag("rt")}}
			res := updateAs(t, h, user, created.ID, req)
			if _, ok := res.(*api.Bookmark); !ok {
				t.Errorf("%s: PUT of page.url %q = %#v, want 200", name, read.Page.URL.String(), res)
			}
		}
	})
}

func TestDeleteBookmark(t *testing.T) {
	h := newTestHandler(t)

	t.Run("removes the bookmark and its tag links and keeps the page", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		a, b := f.newUser(t), f.newUser(t)
		first := mustBookmark(t, createAs(t, h, a, bookmarkInput(t, f.url("shared"), f.tag("x"), f.tag("y"))))
		second := mustBookmark(t, createAs(t, h, b, bookmarkInput(t, f.url("shared"), f.tag("y"))))

		if _, ok := deleteAs(t, h, a, first.ID).(*api.DeleteBookmarkNoContent); !ok {
			t.Fatal("DeleteBookmark did not respond 204")
		}

		if _, ok := getAs(t, h, a, first.ID).(*api.GetBookmarkNotFound); !ok {
			t.Error("GetBookmark after delete did not respond 404")
		}
		if got := f.count(t, "SELECT count(*) FROM bookmark_tags WHERE bookmark_id = $1", first.ID); got != 0 {
			t.Errorf("bookmark_tags rows of the deleted bookmark = %d, want 0", got)
		}
		if got := f.count(t, "SELECT count(*) FROM pages WHERE url = $1", f.url("shared")); got != 1 {
			t.Errorf("page rows = %d, want the shared page kept", got)
		}
		if got := f.linkCount(t, f.tag("x")); got != 0 {
			t.Errorf("linkCount of x = %d, want 0", got)
		}
		if !f.tagExists(t, f.tag("x")) {
			t.Errorf("unused tag row x was deleted")
		}
		if got := f.linkCount(t, f.tag("y")); got != 1 {
			t.Errorf("linkCount of y = %d, want 1 (the other user still has it)", got)
		}

		// The other user's bookmark of the same page is untouched.
		if _, ok := getAs(t, h, b, second.ID).(*api.Bookmark); !ok {
			t.Error("the other user's bookmark is gone")
		}
	})

	t.Run("another user's bookmark and a missing ID respond 404 and change nothing", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		owner, other := f.newUser(t), f.newUser(t)
		created := mustBookmark(t, createAs(t, h, owner, bookmarkInput(t, f.url("a"), f.tag("t"))))

		if _, ok := deleteAs(t, h, other, created.ID).(*api.DeleteBookmarkNotFound); !ok {
			t.Error("other user's delete did not respond 404")
		}
		if _, ok := deleteAs(t, h, owner, uuid.New()).(*api.DeleteBookmarkNotFound); !ok {
			t.Error("missing ID did not respond 404")
		}
		if _, ok := getAs(t, h, owner, created.ID).(*api.Bookmark); !ok {
			t.Error("the bookmark was deleted by the other user")
		}
		if got := f.linkCount(t, f.tag("t")); got != 1 {
			t.Errorf("linkCount = %d, want 1", got)
		}
	})
}

func TestUpdateDeleteBookmarkHTTP(t *testing.T) {
	h := newTestHandler(t)
	server, err := api.NewServer(h, auth.NewSecurityHandler(h.tokens))
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ts := httptest.NewServer(server)
	t.Cleanup(ts.Close)

	do := func(t *testing.T, method, path, token, body string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+path, bytes.NewBufferString(body))
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: token})
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer func() { _ = resp.Body.Close() }()
		out, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		return resp.StatusCode, out
	}

	t.Run("without Authorization both respond 401", func(t *testing.T) {
		path := "/bookmarks/" + uuid.NewString()
		if status, _ := do(t, http.MethodPut, path, "", `{"url":"https://example.com/"}`); status != http.StatusUnauthorized {
			t.Errorf("PUT status = %d, want %d", status, http.StatusUnauthorized)
		}
		if status, _ := do(t, http.MethodDelete, path, "", ""); status != http.StatusUnauthorized {
			t.Errorf("DELETE status = %d, want %d", status, http.StatusUnauthorized)
		}
	})

	t.Run("PUT updates the bookmark and DELETE responds 204 without a body", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		token := tagsBearerToken(t, h, user)
		created := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("a"))))
		path := "/bookmarks/" + created.ID.String()

		status, out := do(t, http.MethodPut, path, token, `{"url":"`+f.url("a")+`","rate":2,"isPublic":true,"tags":["`+f.tag("t")+`"]}`)
		if status != http.StatusOK {
			t.Fatalf("PUT status = %d, want %d (body: %s)", status, http.StatusOK, out)
		}
		status, out = do(t, http.MethodDelete, path, token, "")
		if status != http.StatusNoContent {
			t.Fatalf("DELETE status = %d, want %d (body: %s)", status, http.StatusNoContent, out)
		}
		if len(out) != 0 {
			t.Errorf("DELETE body = %q, want empty", out)
		}
		if status, _ := do(t, http.MethodDelete, path, token, ""); status != http.StatusNotFound {
			t.Errorf("second DELETE status = %d, want %d", status, http.StatusNotFound)
		}
	})

	t.Run("PUT with an out-of-range rate responds 400, not 500", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		token := tagsBearerToken(t, h, user)
		created := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("a"))))
		path := "/bookmarks/" + created.ID.String()

		for _, rate := range []string{"0", "6"} {
			status, out := do(t, http.MethodPut, path, token, `{"url":"`+f.url("a")+`","rate":`+rate+`}`)
			if status != http.StatusBadRequest {
				t.Errorf("rate %s: status = %d, want %d (body: %s)", rate, status, http.StatusBadRequest, out)
			}
		}
	})

	t.Run("a path that is not a UUID responds 400", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		token := tagsBearerToken(t, h, f.newUser(t))
		if status, _ := do(t, http.MethodDelete, "/bookmarks/not-a-uuid", token, ""); status != http.StatusBadRequest {
			t.Errorf("status = %d, want %d", status, http.StatusBadRequest)
		}
	})
}

func TestUpdateBookmarkConcurrent(t *testing.T) {
	h := newTestHandler(t)

	// run starts every func at the same time.
	run := func(fns ...func()) {
		start := make(chan struct{})
		var wg sync.WaitGroup
		for _, fn := range fns {
			wg.Go(func() {
				<-start
				fn()
			})
		}
		close(start)
		wg.Wait()
	}
	// update is like updateAs but safe off the test goroutine: it returns the
	// failure instead of reporting it, so that each subtest can check it with
	// its own t.
	update := func(userID, id uuid.UUID, req *api.BookmarkInput) error {
		ctx, err := auth.NewSecurityHandler(h.tokens).HandleCookieAuth(
			context.Background(),
			api.UpdateBookmarkOperation,
			api.CookieAuth{APIKey: mustToken(h, userID)},
		)
		if err != nil {
			return fmt.Errorf("HandleCookieAuth: %w", err)
		}
		res, err := h.UpdateBookmark(ctx, req, api.UpdateBookmarkParams{ID: id})
		if err != nil {
			return fmt.Errorf("UpdateBookmark: %w", err)
		}
		if _, ok := res.(*api.Bookmark); !ok {
			return fmt.Errorf("UpdateBookmark result = %#v, want *api.Bookmark", res)
		}
		return nil
	}

	t.Run("updates that swap tags in opposite directions do not deadlock", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)

		// Two bookmarks of one user on different pages (a user cannot bookmark
		// a page twice). A holds X and B holds Y; A is updated to Y only and B
		// to X only. Both requests then remove one tag and add the other, and
		// would lock the two tag rows in opposite orders without the sorted
		// single pass. The race is timing dependent, so it repeats.
		for round := range 50 {
			x := f.tag("r" + strconv.Itoa(round) + "-x")
			y := f.tag("r" + strconv.Itoa(round) + "-y")
			urlA := f.url("a" + uuid.NewString())
			urlB := f.url("b" + uuid.NewString())
			a := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, urlA, x)))
			b := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, urlB, y)))

			reqA, reqB := bookmarkInput(t, urlA, y), bookmarkInput(t, urlB, x)
			var errA, errB error
			run(
				func() { errA = update(user, a.ID, reqA) },
				func() { errB = update(user, b.ID, reqB) },
			)
			if errA != nil || errB != nil {
				t.Fatalf("round %d: update A: %v; update B: %v", round, errA, errB)
			}
			if got, want := f.linkCount(t, x), 1; got != want {
				t.Fatalf("round %d: linkCount of x = %d, want %d", round, got, want)
			}
			if got, want := f.linkCount(t, y), 1; got != want {
				t.Fatalf("round %d: linkCount of y = %d, want %d", round, got, want)
			}
		}
	})

	t.Run("concurrent updates of the same bookmark leave consistent tag links", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		created := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("same"), f.tag("a"), f.tag("b"))))

		sets := [][]string{
			{f.tag("a")},
			{f.tag("b"), f.tag("c")},
			{f.tag("a"), f.tag("b"), f.tag("c")},
			{},
			{f.tag("c")},
			{f.tag("a"), f.tag("c")},
		}
		fns := make([]func(), len(sets))
		errs := make([]error, len(sets))
		for i, set := range sets {
			req := bookmarkInput(t, f.url("same"), set...)
			fns[i] = func() { errs[i] = update(user, created.ID, req) }
		}
		run(fns...)
		for i, err := range errs {
			if err != nil {
				t.Errorf("update %d: %v", i, err)
			}
		}

		read := getAs(t, h, user, created.ID).(*api.Bookmark)
		gotTags := bookmarkTagNames(read)
		matched := slices.ContainsFunc(sets, func(set []string) bool {
			return slices.Equal(gotTags, set)
		})
		if !matched {
			t.Errorf("final tags = %v, want one of %v", gotTags, sets)
		}
		if got := f.count(t, "SELECT count(*) FROM bookmark_tags WHERE bookmark_id = $1", created.ID); got != len(gotTags) {
			t.Errorf("bookmark_tags rows = %d, want %d", got, len(gotTags))
		}
	})
}

func TestBookmarkInputValidation(t *testing.T) {
	h := newTestHandler(t)

	t.Run("rejects URL exceeding maxURLLength bytes", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)

		prefix := "https://example.com/" + f.prefix + "/"
		longASCII := prefix + strings.Repeat("a", maxURLLength-len(prefix)+1)
		res := createAs(t, h, user, bookmarkInput(t, longASCII))
		if _, ok := res.(*api.CreateBookmarkBadRequest); !ok {
			t.Errorf("long ASCII URL = %#v, want *api.CreateBookmarkBadRequest", res)
		}

		// Multibyte characters (< 2048 runes) exceeding 2048 bytes must also be rejected.
		longMultibyte := prefix + strings.Repeat("あ", 700)
		res = createAs(t, h, user, bookmarkInput(t, longMultibyte))
		if _, ok := res.(*api.CreateBookmarkBadRequest); !ok {
			t.Errorf("long multibyte URL = %#v, want *api.CreateBookmarkBadRequest", res)
		}
	})

	t.Run("enforces maxTagsPerBookmark on CreateBookmark and UpdateBookmark", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)

		atLimit := make([]string, maxTagsPerBookmark)
		for i := range atLimit {
			atLimit[i] = f.tag("t" + strconv.Itoa(i))
		}
		created := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("at-limit"), atLimit...)))

		overLimit := append(slices.Clone(atLimit), f.tag("extra"))
		if res := createAs(t, h, user, bookmarkInput(t, f.url("over-limit"), overLimit...)); !isCreateBadRequest(res) {
			t.Errorf("create with %d tags = %#v, want *api.CreateBookmarkBadRequest", len(overLimit), res)
		}
		if res := updateAs(t, h, user, created.ID, bookmarkInput(t, f.url("at-limit"), overLimit...)); !isUpdateBadRequest(res) {
			t.Errorf("update with %d tags = %#v, want *api.UpdateBookmarkBadRequest", len(overLimit), res)
		}
	})

	t.Run("normalizes URL on Create and rejects userinfo", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)

		for _, raw := range []string{
			"https://user:pass@example.com/" + f.prefix,
			"https://@example.com/" + f.prefix,
		} {
			if res := createAs(t, h, user, bookmarkInput(t, raw)); !isCreateBadRequest(res) {
				t.Errorf("create(%q) = %#v, want *api.CreateBookmarkBadRequest", raw, res)
			}
		}

		unnorm := "HTTPS://EXAMPLE.COM:443/" + f.prefix + "/norm?a=1#frag"
		want := "https://example.com/" + f.prefix + "/norm?a=1"
		created := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, unnorm)))
		if created.Page.URL.String() != want {
			t.Errorf("stored url = %q, want %q", created.Page.URL.String(), want)
		}

		// Update accepts the unnormalized equivalent of the stored URL.
		if _, ok := updateAs(t, h, user, created.ID, bookmarkInput(t, unnorm, f.tag("norm"))).(*api.Bookmark); !ok {
			t.Errorf("update with unnormalized equivalent URL failed")
		}

		// Update rejects userinfo URL with 400 (ErrURLImmutable).
		if res := updateAs(t, h, user, created.ID, bookmarkInput(t, "https://user:pass@example.com/"+f.prefix+"/norm?a=1")); !isUpdateBadRequest(res) {
			t.Errorf("update with userinfo URL = %#v, want *api.UpdateBookmarkBadRequest", res)
		}
	})
}

func isCreateBadRequest(res api.CreateBookmarkRes) bool {
	_, ok := res.(*api.CreateBookmarkBadRequest)
	return ok
}

func isUpdateBadRequest(res api.UpdateBookmarkRes) bool {
	_, ok := res.(*api.UpdateBookmarkBadRequest)
	return ok
}
