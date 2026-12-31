package handler

import (
	"bytes"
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
	h *testHandler
	// prefix is prepended to every tag name so that tests sharing one
	// database (tags.name is globally UNIQUE) never collide.
	prefix string

	userIDs []uuid.UUID
	pageIDs []uuid.UUID
	tagIDs  []uuid.UUID
}

func newTagsFixture(t *testing.T, h *testHandler) *tagsFixture {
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

	page := seedPageWithMeta(t, f.h.queries, "https://example.com/"+uuid.New().String(), pgtype.Text{String: "test page", Valid: true}, pgtype.Text{})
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
func tagsBearerToken(t *testing.T, h *testHandler, userID uuid.UUID) string {
	t.Helper()
	token, err := h.tokens.Issue(userID, 1)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	return token
}

// tagsAuthedContext returns a context as the security layer would build it
// for a request authenticated as userID.
func tagsAuthedContext(t *testing.T, h *testHandler, userID uuid.UUID) context.Context {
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
func tagsListAs(t *testing.T, h *testHandler, userID uuid.UUID, q string) *api.TagList {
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
		defer func() { _ = resp.Body.Close() }()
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

func TestManageTags(t *testing.T) {
	h := newTestHandler(t)

	t.Run("listManagedTags counts only caller bookmarks, supports sort and LIKE escape", func(t *testing.T) {
		f := newTagsFixture(t, h)
		userA, userB := f.newUser(t), f.newUser(t)
		alpha := f.tag(t, "alpha")
		beta := f.tag(t, "beta")
		pct := f.tag(t, "100%")
		under := f.tag(t, "a_b")
		plain := f.tag(t, "1000")
		plain2 := f.tag(t, "axb")

		f.bookmark(t, userA, alpha, pct, under, plain, plain2)
		f.bookmark(t, userA, alpha, beta)
		f.bookmark(t, userB, beta)
		f.bookmark(t, userB, beta)

		ctx := tagsAuthedContext(t, h, userA)
		res, err := h.ListManagedTags(ctx, api.ListManagedTagsParams{Sort: api.NewOptListManagedTagsSort(api.ListManagedTagsSortCount)})
		if err != nil {
			t.Fatalf("ListManagedTags: %v", err)
		}
		list, ok := res.(*api.ManagedTagList)
		if !ok {
			t.Fatalf("result = %#v, want *api.ManagedTagList", res)
		}
		if list.Items[0].ID != alpha || list.Items[0].BookmarkCount != 2 {
			t.Errorf("first tag = %+v, want alpha count=2", list.Items[0])
		}
		for _, item := range list.Items {
			if item.ID == beta && item.BookmarkCount != 1 {
				t.Errorf("beta count for userA = %d, want 1", item.BookmarkCount)
			}
		}

		for _, tc := range []struct {
			q    string
			want string
		}{
			{f.prefix + "100%", f.prefix + "100%"},
			{f.prefix + "a_b", f.prefix + "a_b"},
		} {
			r, err := h.ListManagedTags(ctx, api.ListManagedTagsParams{Q: api.NewOptString(tc.q)})
			if err != nil {
				t.Fatalf("ListManagedTags(%q): %v", tc.q, err)
			}
			l, ok := r.(*api.ManagedTagList)
			if !ok {
				t.Fatalf("result = %#v, want *api.ManagedTagList", r)
			}
			if len(l.Items) != 1 || l.Items[0].Name != tc.want {
				t.Errorf("q=%q got %+v, want [%q]", tc.q, l.Items, tc.want)
			}
		}
	})

	t.Run("rename updates only caller bookmarks, supports no-op, rejects 409 and 404", func(t *testing.T) {
		f := newTagsFixture(t, h)
		userA, userB := f.newUser(t), f.newUser(t)
		oldTag := f.tag(t, "old")
		existingTag := f.tag(t, "existing")

		f.bookmark(t, userA, oldTag)
		f.bookmark(t, userA, oldTag, existingTag)
		f.bookmark(t, userB, oldTag)

		ctxA := tagsAuthedContext(t, h, userA)

		// No-op rename
		res, err := h.RenameTag(ctxA, &api.RenameTagInput{Name: "  " + f.prefix + "old  "}, api.RenameTagParams{ID: oldTag})
		if err != nil {
			t.Fatalf("RenameTag noop: %v", err)
		}
		if got, ok := res.(*api.ManagedTag); !ok || got.ID != oldTag || got.BookmarkCount != 2 {
			t.Errorf("noop rename = %#v, want same tag count=2", res)
		}

		// Conflict with caller's existing tag
		res, err = h.RenameTag(ctxA, &api.RenameTagInput{Name: f.prefix + "existing"}, api.RenameTagParams{ID: oldTag})
		if err != nil {
			t.Fatalf("RenameTag conflict: %v", err)
		}
		if _, ok := res.(*api.RenameTagConflict); !ok {
			t.Errorf("conflict rename = %#v, want *api.RenameTagConflict", res)
		}

		// Valid rename creates a new tag and leaves userB untouched
		newName := f.prefix + "renamed"
		res, err = h.RenameTag(ctxA, &api.RenameTagInput{Name: newName}, api.RenameTagParams{ID: oldTag})
		if err != nil {
			t.Fatalf("RenameTag: %v", err)
		}
		renamed, ok := res.(*api.ManagedTag)
		if !ok {
			t.Fatalf("rename = %#v, want *api.ManagedTag", res)
		}
		f.tagIDs = append(f.tagIDs, renamed.ID)
		if renamed.Name != newName || renamed.BookmarkCount != 2 {
			t.Errorf("renamed = %+v, want name=%q count=2", renamed, newName)
		}

		// userB still has oldTag
		gotB := tagsNames(tagsListAs(t, h, userB, ""))
		if !slices.Equal(gotB, []string{f.prefix + "old"}) {
			t.Errorf("userB tags = %v, want [%s]", gotB, f.prefix+"old")
		}

		// Caller no longer uses oldTag -> 404
		res, err = h.RenameTag(ctxA, &api.RenameTagInput{Name: f.prefix + "again"}, api.RenameTagParams{ID: oldTag})
		if err != nil {
			t.Fatalf("RenameTag unused: %v", err)
		}
		if _, ok := res.(*api.RenameTagNotFound); !ok {
			t.Errorf("unused rename = %#v, want *api.RenameTagNotFound", res)
		}
	})

	t.Run("merge consolidates tags, handles single-source noop and target in source", func(t *testing.T) {
		f := newTagsFixture(t, h)
		userA, userB := f.newUser(t), f.newUser(t)
		t1 := f.tag(t, "go")
		t2 := f.tag(t, "golang")
		unused := f.tag(t, "unused")

		f.bookmark(t, userA, t1)
		f.bookmark(t, userA, t2)
		f.bookmark(t, userA, t1, t2)
		f.bookmark(t, userB, t2)

		ctxA := tagsAuthedContext(t, h, userA)

		// Unused source tag -> 404
		res, err := h.MergeTags(ctxA, &api.MergeTagsInput{
			SourceTagIds: []uuid.UUID{t1, unused},
			TargetName:   f.prefix + "go",
		})
		if err != nil {
			t.Fatalf("MergeTags unused: %v", err)
		}
		if _, ok := res.(*api.MergeTagsNotFound); !ok {
			t.Errorf("unused merge = %#v, want *api.MergeTagsNotFound", res)
		}

		// Single-source same-name no-op
		res, err = h.MergeTags(ctxA, &api.MergeTagsInput{
			SourceTagIds: []uuid.UUID{t1},
			TargetName:   " " + f.prefix + "go ",
		})
		if err != nil {
			t.Fatalf("MergeTags noop: %v", err)
		}
		if got, ok := res.(*api.ManagedTag); !ok || got.ID != t1 || got.BookmarkCount != 2 {
			t.Errorf("noop merge = %#v, want t1 count=2", res)
		}

		// Merge t1 and t2 into t1's name (targetTag.ID is in sourceTagIds)
		res, err = h.MergeTags(ctxA, &api.MergeTagsInput{
			SourceTagIds: []uuid.UUID{t1, t2, t2},
			TargetName:   f.prefix + "go",
		})
		if err != nil {
			t.Fatalf("MergeTags: %v", err)
		}
		merged, ok := res.(*api.ManagedTag)
		if !ok {
			t.Fatalf("merge = %#v, want *api.ManagedTag", res)
		}
		if merged.ID != t1 || merged.BookmarkCount != 3 {
			t.Errorf("merged = %+v, want id=%v count=3", merged, t1)
		}

		gotB := tagsNames(tagsListAs(t, h, userB, ""))
		if !slices.Equal(gotB, []string{f.prefix + "golang"}) {
			t.Errorf("userB tags = %v, want [%s]", gotB, f.prefix+"golang")
		}
	})

	t.Run("delete detaches tag only from caller bookmarks", func(t *testing.T) {
		f := newTagsFixture(t, h)
		userA, userB := f.newUser(t), f.newUser(t)
		tag := f.tag(t, "del")

		f.bookmark(t, userA, tag)
		f.bookmark(t, userB, tag)

		ctxA := tagsAuthedContext(t, h, userA)
		res, err := h.DeleteTag(ctxA, api.DeleteTagParams{ID: tag})
		if err != nil {
			t.Fatalf("DeleteTag: %v", err)
		}
		if _, ok := res.(*api.DeleteTagNoContent); !ok {
			t.Errorf("DeleteTag = %#v, want *api.DeleteTagNoContent", res)
		}

		if got := tagsNames(tagsListAs(t, h, userA, "")); len(got) != 0 {
			t.Errorf("userA tags = %v, want empty", got)
		}
		if got := tagsNames(tagsListAs(t, h, userB, "")); !slices.Equal(got, []string{f.prefix + "del"}) {
			t.Errorf("userB tags = %v, want [%s]", got, f.prefix+"del")
		}

		res, err = h.DeleteTag(ctxA, api.DeleteTagParams{ID: tag})
		if err != nil {
			t.Fatalf("DeleteTag unused: %v", err)
		}
		if _, ok := res.(*api.DeleteTagNotFound); !ok {
			t.Errorf("DeleteTag unused = %#v, want *api.DeleteTagNotFound", res)
		}
	})

	t.Run("HTTP routes do not conflict with /tags/{id} and require auth", func(t *testing.T) {
		server, err := api.NewServer(h, auth.NewSecurityHandler(h.tokens))
		if err != nil {
			t.Fatalf("NewServer: %v", err)
		}
		ts := httptest.NewServer(server)
		t.Cleanup(ts.Close)

		f := newTagsFixture(t, h)
		token := tagsBearerToken(t, h, f.newUser(t))

		// Unauthenticated -> 401
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/tags/manage", nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET /tags/manage: %v", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("unauth GET /tags/manage = %d, want 401", resp.StatusCode)
		}

		// Authenticated /tags/manage -> 200
		req, _ = http.NewRequest(http.MethodGet, ts.URL+"/tags/manage", nil)
		req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: token})
		resp, err = http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET /tags/manage authed: %v", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("authed GET /tags/manage = %d, want 200", resp.StatusCode)
		}

		// Invalid UUID on /tags/{id} -> 400
		req, _ = http.NewRequest(http.MethodDelete, ts.URL+"/tags/not-a-uuid", nil)
		req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: token})
		resp, err = http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("DELETE /tags/not-a-uuid: %v", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("DELETE /tags/not-a-uuid = %d, want 400", resp.StatusCode)
		}

		// POST /tags/merge does not collide with /tags/{id}: unauth -> 401, unused -> 404
		mergeBody := `{"sourceTagIds":["` + uuid.New().String() + `"],"targetName":"target"}`
		req, _ = http.NewRequest(http.MethodPost, ts.URL+"/tags/merge", bytes.NewReader([]byte(mergeBody)))
		req.Header.Set("Content-Type", "application/json")
		resp, err = http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST /tags/merge unauth: %v", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("unauth POST /tags/merge = %d, want 401", resp.StatusCode)
		}

		req, _ = http.NewRequest(http.MethodPost, ts.URL+"/tags/merge", bytes.NewReader([]byte(mergeBody)))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: token})
		resp, err = http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST /tags/merge authed: %v", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("authed POST /tags/merge (unused) = %d, want 404", resp.StatusCode)
		}
	})
}
