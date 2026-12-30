package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

// tagsFixture seeds users, pages, bookmarks and tags directly through the sqlc
// queries (the bookmark creation API is not implemented yet) and removes
// everything it created when the test finishes.
type tagsFixture struct {
	h *Handler
	// prefix is prepended to every tag name so that tests sharing one
	// database (tags.name is globally UNIQUE) never collide.
	prefix string

	userIDs []uuid.UUID
	pageIDs []uuid.UUID
	tagIDs  []uuid.UUID
}

func newTagsFixture(t *testing.T, h *Handler) *tagsFixture {
	t.Helper()
	f := &tagsFixture{h: h, prefix: uuid.New().String()[:8]}

	// A single cleanup deletes users first, then pages, then tags.
	// bookmarks.page_id references pages(id) without ON DELETE, so pages can
	// only be removed after the users' bookmarks are gone (users cascade to
	// bookmarks and bookmark_tags). t.Cleanup runs in LIFO order, so separate
	// cleanups could not guarantee this order.
	t.Cleanup(func() {
		ctx := context.Background()
		for _, stmt := range []struct {
			sql string
			ids []uuid.UUID
		}{
			{"DELETE FROM users WHERE id = ANY($1)", f.userIDs},
			{"DELETE FROM pages WHERE id = ANY($1)", f.pageIDs},
			{"DELETE FROM tags WHERE id = ANY($1)", f.tagIDs},
		} {
			if _, err := h.pool.Exec(ctx, stmt.sql, stmt.ids); err != nil {
				t.Logf("cleanup %q: %v", stmt.sql, err)
			}
		}
	})
	return f
}

func (f *tagsFixture) newUser(t *testing.T) uuid.UUID {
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

// tag returns the tag named f.prefix+suffix, creating it if needed.
func (f *tagsFixture) tag(t *testing.T, suffix string) uuid.UUID {
	t.Helper()
	tag, err := f.h.queries.GetOrCreateTag(context.Background(), db.GetOrCreateTagParams{
		ID:   uuid.New(),
		Name: f.prefix + suffix,
	})
	if err != nil {
		t.Fatalf("GetOrCreateTag: %v", err)
	}
	f.tagIDs = append(f.tagIDs, tag.ID)
	return tag.ID
}

// bookmark creates a bookmark of userID on a new page and attaches tagIDs.
func (f *tagsFixture) bookmark(t *testing.T, userID uuid.UUID, tagIDs ...uuid.UUID) {
	t.Helper()
	ctx := context.Background()

	page, err := f.h.queries.UpsertPage(ctx, db.UpsertPageParams{
		ID:    uuid.New(),
		Url:   "https://example.com/" + uuid.New().String(),
		Title: pgtype.Text{String: "test page", Valid: true},
	})
	if err != nil {
		t.Fatalf("UpsertPage: %v", err)
	}
	f.pageIDs = append(f.pageIDs, page.ID)

	bookmark, err := f.h.queries.CreateBookmark(ctx, db.CreateBookmarkParams{
		ID:     uuid.New(),
		UserID: userID,
		PageID: page.ID,
	})
	if err != nil {
		t.Fatalf("CreateBookmark: %v", err)
	}
	for _, tagID := range tagIDs {
		if err := f.h.queries.CreateBookmarkTag(ctx, db.CreateBookmarkTagParams{
			BookmarkID: bookmark.ID,
			TagID:      tagID,
		}); err != nil {
			t.Fatalf("CreateBookmarkTag: %v", err)
		}
	}
}

// tagsBearerToken issues a JWT for userID.
func tagsBearerToken(t *testing.T, h *Handler, userID uuid.UUID) string {
	t.Helper()
	token, err := h.tokens.Issue(userID)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	return token
}

// tagsAuthedContext returns a context as the security layer would build it
// for a request authenticated as userID.
func tagsAuthedContext(t *testing.T, h *Handler, userID uuid.UUID) context.Context {
	t.Helper()
	ctx, err := auth.NewSecurityHandler(h.tokens).HandleCookieAuth(
		context.Background(),
		api.ListTagsOperation,
		api.CookieAuth{APIKey: tagsBearerToken(t, h, userID)},
	)
	if err != nil {
		t.Fatalf("HandleCookieAuth: %v", err)
	}
	return ctx
}

// tagsListAs calls ListTags as userID. An empty q means the parameter is
// omitted.
func tagsListAs(t *testing.T, h *Handler, userID uuid.UUID, q string) *api.TagList {
	t.Helper()
	var params api.ListTagsParams
	if q != "" {
		params.Q = api.NewOptString(q)
	}
	res, err := h.ListTags(tagsAuthedContext(t, h, userID), params)
	if err != nil {
		t.Fatalf("ListTags: %v", err)
	}
	list, ok := res.(*api.TagList)
	if !ok {
		t.Fatalf("ListTags result = %#v, want *api.TagList", res)
	}
	if list.Total != len(list.Items) {
		t.Errorf("Total = %d, want len(Items) = %d", list.Total, len(list.Items))
	}
	return list
}

func tagsNames(list *api.TagList) []string {
	names := make([]string, 0, len(list.Items))
	for _, tag := range list.Items {
		names = append(names, tag.Name)
	}
	return names
}

func TestListTags(t *testing.T) {
	h := newTestHandler(t)

	t.Run("returns only tags used by the caller's bookmarks, sorted by name", func(t *testing.T) {
		f := newTagsFixture(t, h)
		userA, userB := f.newUser(t), f.newUser(t)
		a1, a2, shared, b1 := f.tag(t, "a1"), f.tag(t, "a2"), f.tag(t, "s"), f.tag(t, "b1")

		f.bookmark(t, userA, a2, shared)
		f.bookmark(t, userA, a1)
		f.bookmark(t, userB, b1, shared)

		got := tagsNames(tagsListAs(t, h, userA, ""))
		want := []string{f.prefix + "a1", f.prefix + "a2", f.prefix + "s"}
		if !slices.Equal(got, want) {
			t.Errorf("tags for A = %v, want %v", got, want)
		}

		got = tagsNames(tagsListAs(t, h, userB, ""))
		want = []string{f.prefix + "b1", f.prefix + "s"}
		if !slices.Equal(got, want) {
			t.Errorf("tags for B = %v, want %v", got, want)
		}
	})

	t.Run("a tag used by several bookmarks appears once", func(t *testing.T) {
		f := newTagsFixture(t, h)
		user := f.newUser(t)
		tag := f.tag(t, "dup")

		f.bookmark(t, user, tag)
		f.bookmark(t, user, tag)

		got := tagsNames(tagsListAs(t, h, user, ""))
		want := []string{f.prefix + "dup"}
		if !slices.Equal(got, want) {
			t.Errorf("tags = %v, want %v", got, want)
		}
	})

	t.Run("q filters by name prefix", func(t *testing.T) {
		f := newTagsFixture(t, h)
		user := f.newUser(t)
		f.bookmark(t, user, f.tag(t, "go"), f.tag(t, "golang"), f.tag(t, "rust"))

		got := tagsNames(tagsListAs(t, h, user, f.prefix+"go"))
		want := []string{f.prefix + "go", f.prefix + "golang"}
		if !slices.Equal(got, want) {
			t.Errorf("tags for q=%q = %v, want %v", f.prefix+"go", got, want)
		}
	})

	t.Run("q is matched literally, not as a LIKE pattern", func(t *testing.T) {
		f := newTagsFixture(t, h)
		user := f.newUser(t)
		f.bookmark(t, user, f.tag(t, "100%"), f.tag(t, "1000"))

		got := tagsNames(tagsListAs(t, h, user, f.prefix+"100%"))
		want := []string{f.prefix + "100%"}
		if !slices.Equal(got, want) {
			t.Errorf("tags for q=%q = %v, want %v", f.prefix+"100%", got, want)
		}
	})

	t.Run("a user without tags gets an empty list", func(t *testing.T) {
		f := newTagsFixture(t, h)
		user := f.newUser(t)

		list := tagsListAs(t, h, user, "")
		if len(list.Items) != 0 || list.Total != 0 {
			t.Errorf("list = %+v, want empty", list)
		}
	})
}

func TestListTagsHTTP(t *testing.T) {
	h := newTestHandler(t)
	server, err := api.NewServer(h, auth.NewSecurityHandler(h.tokens))
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ts := httptest.NewServer(server)
	t.Cleanup(ts.Close)

	get := func(t *testing.T, token string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, ts.URL+"/tags", nil)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		if token != "" {
			req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: token})
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET /tags: %v", err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		return resp.StatusCode, body
	}

	t.Run("without Authorization responds 401", func(t *testing.T) {
		// Only the status code is asserted: the body comes from ogen's
		// default security error handler, not from the spec's Error schema.
		if status, _ := get(t, ""); status != http.StatusUnauthorized {
			t.Errorf("status = %d, want %d", status, http.StatusUnauthorized)
		}
	})

	t.Run("a user without tags gets items as an empty array", func(t *testing.T) {
		f := newTagsFixture(t, h)
		user := f.newUser(t)

		status, body := get(t, tagsBearerToken(t, h, user))
		if status != http.StatusOK {
			t.Fatalf("status = %d, want %d (body: %s)", status, http.StatusOK, body)
		}
		var decoded struct {
			Items *[]json.RawMessage `json:"items"`
			Total *int               `json:"total"`
		}
		if err := json.Unmarshal(body, &decoded); err != nil {
			t.Fatalf("unmarshal %s: %v", body, err)
		}
		if decoded.Items == nil || len(*decoded.Items) != 0 {
			t.Errorf("items = %v, want an empty array (body: %s)", decoded.Items, body)
		}
		if decoded.Total == nil || *decoded.Total != 0 {
			t.Errorf("total = %v, want 0 (body: %s)", decoded.Total, body)
		}
	})

	t.Run("rejects NUL and invalid UTF-8 in q with 400", func(t *testing.T) {
		f := newTagsFixture(t, h)
		ctx := tagsAuthedContext(t, h, f.newUser(t))

		for _, q := range []string{"tag\x00", "\xff"} {
			res, err := h.ListTags(ctx, api.ListTagsParams{Q: api.NewOptString(q)})
			if err != nil {
				t.Fatalf("ListTags(%q): %v", q, err)
			}
			if _, ok := res.(*api.ListTagsBadRequest); !ok {
				t.Errorf("ListTags(%q) = %#v, want *api.ListTagsBadRequest", q, res)
			}
		}
	})
}
