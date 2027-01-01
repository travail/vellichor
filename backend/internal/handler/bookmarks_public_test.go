package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
)

// createVisible registers a bookmark for userID with the given visibility.
func createVisible(t *testing.T, h *testHandler, userID uuid.UUID, rawURL string, public bool, tags ...string) *api.Bookmark {
	t.Helper()
	req := bookmarkInput(t, rawURL, tags...)
	req.IsPublic = api.NewOptBool(public)
	return mustBookmark(t, createAs(t, h, userID, req))
}

func usernameOf(t *testing.T, h *testHandler, userID uuid.UUID) string {
	t.Helper()
	user, err := h.queries.GetUserByID(context.Background(), userID)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	return user.Name
}

func listPublic(t *testing.T, h *testHandler, params api.ListUserBookmarksParams) *api.BookmarkList {
	t.Helper()
	res, err := h.ListUserBookmarks(context.Background(), params)
	if err != nil {
		t.Fatalf("ListUserBookmarks: %v", err)
	}
	list, ok := res.(*api.BookmarkList)
	if !ok {
		t.Fatalf("ListUserBookmarks result = %#v, want *api.BookmarkList", res)
	}
	return list
}

func TestListUserBookmarks(t *testing.T) {
	h := newTestHandler(t)

	t.Run("returns only public bookmarks and counts only them", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		owner, other := f.newUser(t), f.newUser(t)

		pub1 := createVisible(t, h, owner, f.url("pub1"), true, f.tag("shown"))
		createVisible(t, h, owner, f.url("secret1"), false, f.tag("hidden"))
		pub2 := createVisible(t, h, owner, f.url("pub2"), true)
		createVisible(t, h, owner, f.url("secret2"), false)
		createVisible(t, h, other, f.url("others"), true)

		list := listPublic(t, h, api.ListUserBookmarksParams{Username: usernameOf(t, h, owner)})

		if got, want := bookmarkIDs(list.Items), []uuid.UUID{pub2.ID, pub1.ID}; !slices.Equal(got, want) {
			t.Errorf("items = %v, want %v (newest first, public only)", got, want)
		}
		if list.Total != 2 {
			t.Errorf("total = %d, want 2 (private bookmarks must not be counted)", list.Total)
		}
		for _, item := range list.Items {
			if !item.IsPublic {
				t.Errorf("item %s has isPublic = false", item.ID)
			}
		}
		if got := bookmarkTagNames(&list.Items[1]); !slices.Equal(got, []string{f.tag("shown")}) {
			t.Errorf("tags of the first public bookmark = %v, want [%s]", got, f.tag("shown"))
		}
	})

	t.Run("a user with only private bookmarks gets an empty list and total 0", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		owner := f.newUser(t)
		createVisible(t, h, owner, f.url("secret"), false)

		list := listPublic(t, h, api.ListUserBookmarksParams{Username: usernameOf(t, h, owner)})
		if len(list.Items) != 0 || list.Total != 0 {
			t.Errorf("list = %+v, want no items and total 0", list)
		}
	})

	t.Run("an unknown username responds 404", func(t *testing.T) {
		res, err := h.ListUserBookmarks(context.Background(), api.ListUserBookmarksParams{Username: "no-such-" + uuid.NewString()})
		if err != nil {
			t.Fatalf("ListUserBookmarks: %v", err)
		}
		if _, ok := res.(*api.ListUserBookmarksNotFound); !ok {
			t.Errorf("result = %#v, want *api.ListUserBookmarksNotFound", res)
		}
	})

	t.Run("NUL or invalid UTF-8 in username responds 400", func(t *testing.T) {
		for _, username := range []string{"user\x00", "\xff"} {
			res, err := h.ListUserBookmarks(context.Background(), api.ListUserBookmarksParams{Username: username})
			if err != nil {
				t.Fatalf("ListUserBookmarks(%q): %v", username, err)
			}
			if _, ok := res.(*api.ListUserBookmarksBadRequest); !ok {
				t.Errorf("ListUserBookmarks(%q) = %#v, want *api.ListUserBookmarksBadRequest", username, res)
			}
		}
	})

	t.Run("pages the public bookmarks", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		owner := f.newUser(t)
		var public []uuid.UUID
		for _, suffix := range []string{"a", "b", "c"} {
			// Interleave private bookmarks: they must not shift the pages.
			createVisible(t, h, owner, f.url("secret-"+suffix), false)
			public = append(public, createVisible(t, h, owner, f.url(suffix), true).ID)
		}
		name := usernameOf(t, h, owner)

		p1 := listPublic(t, h, api.ListUserBookmarksParams{Username: name, Limit: api.NewOptInt(2)})
		p2 := listPublic(t, h, api.ListUserBookmarksParams{Username: name, Limit: api.NewOptInt(2), Page: api.NewOptInt(2)})
		p3 := listPublic(t, h, api.ListUserBookmarksParams{Username: name, Limit: api.NewOptInt(2), Page: api.NewOptInt(3)})

		if got, want := bookmarkIDs(p1.Items), []uuid.UUID{public[2], public[1]}; !slices.Equal(got, want) {
			t.Errorf("page 1 = %v, want %v", got, want)
		}
		if got, want := bookmarkIDs(p2.Items), []uuid.UUID{public[0]}; !slices.Equal(got, want) {
			t.Errorf("page 2 = %v, want %v", got, want)
		}
		if len(p3.Items) != 0 {
			t.Errorf("page 3 = %v, want empty", bookmarkIDs(p3.Items))
		}
		for i, l := range []*api.BookmarkList{p1, p2, p3} {
			if l.Total != 3 {
				t.Errorf("page %d total = %d, want 3", i+1, l.Total)
			}
		}
	})

	t.Run("an absurd page number answers an empty page", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		owner := f.newUser(t)
		createVisible(t, h, owner, f.url("one"), true)

		list := listPublic(t, h, api.ListUserBookmarksParams{
			Username: usernameOf(t, h, owner),
			Page:     api.NewOptInt(1 << 40),
		})
		if len(list.Items) != 0 || list.Total != 1 {
			t.Errorf("list = %+v, want no items and total 1", list)
		}
	})
}

func TestListUserBookmarksHTTP(t *testing.T) {
	h := newTestHandler(t)
	server, err := api.NewServer(h, auth.NewSecurityHandler(h.tokens))
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ts := httptest.NewServer(server)
	t.Cleanup(ts.Close)

	get := func(t *testing.T, path string) (int, []byte) {
		t.Helper()
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		return resp.StatusCode, body
	}

	t.Run("is reachable without authentication and hides private bookmarks", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		owner := f.newUser(t)
		pub := createVisible(t, h, owner, f.url("pub"), true)
		createVisible(t, h, owner, f.url("secret"), false)

		status, body := get(t, "/bookmarks/@"+url.PathEscape(usernameOf(t, h, owner)))
		if status != http.StatusOK {
			t.Fatalf("status = %d, want %d (body: %s)", status, http.StatusOK, body)
		}
		var list api.BookmarkList
		if err := json.Unmarshal(body, &list); err != nil {
			t.Fatalf("unmarshal %s: %v", body, err)
		}
		if got, want := bookmarkIDs(list.Items), []uuid.UUID{pub.ID}; !slices.Equal(got, want) || list.Total != 1 {
			t.Errorf("items = %v, total = %d, want %v and 1 (body: %s)", got, list.Total, want, body)
		}
		if strings.Contains(string(body), f.url("secret")) {
			t.Errorf("response leaks the private bookmark: %s", body)
		}
		for _, privateKey := range []string{`"note"`, `"readAt"`, `"archivedAt"`, `"isPinned"`} {
			if strings.Contains(string(body), privateKey) {
				t.Errorf("public response leaks private field %s: %s", privateKey, body)
			}
		}
	})

	t.Run("an unknown username responds 404 with an Error body", func(t *testing.T) {
		status, body := get(t, "/bookmarks/@no-such-"+uuid.NewString())
		if status != http.StatusNotFound {
			t.Fatalf("status = %d, want %d (body: %s)", status, http.StatusNotFound, body)
		}
		var e api.Error
		if err := json.Unmarshal(body, &e); err != nil || e.Message == "" {
			t.Errorf("body = %s, want an Error with a message (err: %v)", body, err)
		}
	})

	t.Run("does not shadow /bookmarks/{id}", func(t *testing.T) {
		// GetBookmark needs authentication, so an unauthenticated request for a
		// bookmark ID must still be rejected rather than treated as a username.
		if status, body := get(t, "/bookmarks/"+uuid.NewString()); status != http.StatusUnauthorized {
			t.Errorf("GET /bookmarks/{id} status = %d, want %d (body: %s)", status, http.StatusUnauthorized, body)
		}
	})

	t.Run("out-of-range paging is rejected", func(t *testing.T) {
		for _, q := range []string{"?page=0", "?limit=0", "?limit=101"} {
			if status, body := get(t, "/bookmarks/@someone"+q); status != http.StatusBadRequest {
				t.Errorf("%s status = %d, want %d (body: %s)", q, status, http.StatusBadRequest, body)
			}
		}
	})
}
