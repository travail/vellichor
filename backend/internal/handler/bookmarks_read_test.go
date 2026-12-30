package handler

import (
	"context"
	"math"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/travail/vellichor/backend/internal/api"
)

func listBookmarks(t *testing.T, h *testHandler, ctx context.Context, params api.ListBookmarksParams) *api.BookmarkList {
	t.Helper()
	res, err := h.ListBookmarks(ctx, params)
	if err != nil {
		t.Fatalf("ListBookmarks: %v", err)
	}
	list, ok := res.(*api.BookmarkList)
	if !ok {
		t.Fatalf("ListBookmarks result = %#v, want *api.BookmarkList", res)
	}
	return list
}

func bookmarkIDs(items []api.Bookmark) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(items))
	for _, b := range items {
		ids = append(ids, b.ID)
	}
	return ids
}

func TestListBookmarks(t *testing.T) {
	h := newTestHandler(t)

	t.Run("returns only the caller's bookmarks, newest first, with page and tags", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user, other := f.newUser(t), f.newUser(t)

		first := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("1"), f.tag("b"), f.tag("a"))))
		second := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("2"))))
		createAs(t, h, other, bookmarkInput(t, f.url("other")))

		list := listBookmarks(t, h, bookmarksAuthedContext(t, h, user), api.ListBookmarksParams{})

		if list.Total != 2 {
			t.Errorf("total = %d, want 2", list.Total)
		}
		if got, want := bookmarkIDs(list.Items), []uuid.UUID{second.ID, first.ID}; !slices.Equal(got, want) {
			t.Fatalf("ids = %v, want %v (newest first)", got, want)
		}
		if got := list.Items[1].Page.URL.String(); got != f.url("1") {
			t.Errorf("page.url = %q, want %q", got, f.url("1"))
		}
		if got, want := bookmarkTagNames(&list.Items[1]), []string{f.tag("a"), f.tag("b")}; !slices.Equal(got, want) {
			t.Errorf("tags = %v, want %v", got, want)
		}
		if list.Items[0].Tags == nil || len(list.Items[0].Tags) != 0 {
			t.Errorf("bookmark without tags: Tags = %#v, want empty non-nil slice", list.Items[0].Tags)
		}
	})

	t.Run("tags are attached to the right bookmark when several have tags", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		a := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("a"), f.tag("x"), f.tag("y"))))
		b := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("b"), f.tag("y"), f.tag("z"))))
		c := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("c"), f.tag("z"))))

		list := listBookmarks(t, h, bookmarksAuthedContext(t, h, user), api.ListBookmarksParams{})

		want := map[uuid.UUID][]string{
			a.ID: {f.tag("x"), f.tag("y")},
			b.ID: {f.tag("y"), f.tag("z")},
			c.ID: {f.tag("z")},
		}
		if len(list.Items) != len(want) {
			t.Fatalf("items = %d, want %d", len(list.Items), len(want))
		}
		for i := range list.Items {
			item := &list.Items[i]
			if got := bookmarkTagNames(item); !slices.Equal(got, want[item.ID]) {
				t.Errorf("bookmark %s: tags = %v, want %v", item.ID, got, want[item.ID])
			}
		}
	})

	t.Run("pages with page and limit while total counts everything", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		var created []uuid.UUID // oldest first
		for _, s := range []string{"1", "2", "3", "4", "5"} {
			created = append(created, mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url(s)))).ID)
		}
		newestFirst := slices.Clone(created)
		slices.Reverse(newestFirst)
		ctx := bookmarksAuthedContext(t, h, user)

		for _, tc := range []struct {
			name        string
			page, limit int
			want        []uuid.UUID
		}{
			{"first page", 1, 2, newestFirst[0:2]},
			{"second page", 2, 2, newestFirst[2:4]},
			{"last partial page", 3, 2, newestFirst[4:5]},
			{"beyond the last page", 4, 2, nil},
			{"offset beyond int32", math.MaxInt32, 100, nil},
			{"page so large that page*limit overflows int64", math.MaxInt, 2, nil},
		} {
			params := api.ListBookmarksParams{Page: api.NewOptInt(tc.page), Limit: api.NewOptInt(tc.limit)}
			list := listBookmarks(t, h, ctx, params)
			if list.Total != 5 {
				t.Errorf("%s: total = %d, want 5", tc.name, list.Total)
			}
			if got := bookmarkIDs(list.Items); !slices.Equal(got, tc.want) {
				t.Errorf("%s: ids = %v, want %v", tc.name, got, tc.want)
			}
			if list.Items == nil {
				t.Errorf("%s: Items is nil, want empty non-nil slice", tc.name)
			}
		}
	})

	t.Run("a user without bookmarks gets an empty list", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)

		list := listBookmarks(t, h, bookmarksAuthedContext(t, h, user), api.ListBookmarksParams{})
		if list.Total != 0 || list.Items == nil || len(list.Items) != 0 {
			t.Errorf("list = %+v, want total 0 and empty non-nil items", list)
		}
	})
}

func TestGetBookmark(t *testing.T) {
	h := newTestHandler(t)

	t.Run("returns the caller's bookmark with page, tags and rate", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		req := bookmarkInput(t, f.url("a"), f.tag("go"), f.tag("api"))
		req.Rate = api.NewOptNilInt(3)
		req.IsPublic = api.NewOptBool(true)
		created := mustBookmark(t, createAs(t, h, user, req))

		res, err := h.GetBookmark(bookmarksAuthedContext(t, h, user), api.GetBookmarkParams{ID: created.ID})
		if err != nil {
			t.Fatalf("GetBookmark: %v", err)
		}
		b, ok := res.(*api.Bookmark)
		if !ok {
			t.Fatalf("GetBookmark result = %#v, want *api.Bookmark", res)
		}
		if b.ID != created.ID || b.Page.ID != created.Page.ID || b.Page.URL.String() != f.url("a") {
			t.Errorf("bookmark = %+v, want the created one (%+v)", b, created)
		}
		if got, want := bookmarkTagNames(b), []string{f.tag("api"), f.tag("go")}; !slices.Equal(got, want) {
			t.Errorf("tags = %v, want %v", got, want)
		}
		if v, ok := b.Rate.Get(); !ok || v != 3 || !b.IsPublic {
			t.Errorf("rate = %+v, isPublic = %v, want 3 and true", b.Rate, b.IsPublic)
		}
	})

	t.Run("responds 404 for another user's bookmark and for an unknown ID", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		owner, other := f.newUser(t), f.newUser(t)
		created := mustBookmark(t, createAs(t, h, owner, bookmarkInput(t, f.url("private"))))
		ctx := bookmarksAuthedContext(t, h, other)

		for name, id := range map[string]uuid.UUID{"other user's": created.ID, "unknown": uuid.New()} {
			res, err := h.GetBookmark(ctx, api.GetBookmarkParams{ID: id})
			if err != nil {
				t.Fatalf("%s: GetBookmark: %v", name, err)
			}
			if _, ok := res.(*api.GetBookmarkNotFound); !ok {
				t.Errorf("%s: result = %#v, want *api.GetBookmarkNotFound", name, res)
			}
		}
	})
}
