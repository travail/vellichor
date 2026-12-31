package handler

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

func TestBulkBookmarkOperations(t *testing.T) {
	h := newTestHandler(t)

	seedBookmark := func(t *testing.T, f *tagsFixture, userID uuid.UUID, isPublic bool, tagIDs ...uuid.UUID) uuid.UUID {
		t.Helper()
		ctx := context.Background()
		page := seedPageWithMeta(t, h.queries, "https://example.com/"+uuid.New().String(), pgtype.Text{String: "bulk test", Valid: true}, pgtype.Text{})
		f.pageIDs = append(f.pageIDs, page.ID)
		b, err := h.queries.CreateBookmark(ctx, db.CreateBookmarkParams{
			ID:       uuid.New(),
			UserID:   userID,
			PageID:   page.ID,
			IsPublic: isPublic,
		})
		if err != nil {
			t.Fatalf("CreateBookmark: %v", err)
		}
		for _, tagID := range tagIDs {
			if err := h.queries.CreateBookmarkTag(ctx, db.CreateBookmarkTagParams{
				BookmarkID: b.ID,
				TagID:      tagID,
			}); err != nil {
				t.Fatalf("CreateBookmarkTag: %v", err)
			}
		}
		return b.ID
	}

	t.Run("bulkUpdateBookmarkTags adds, removes, keeps overlap, ignores missing removeTags and other users", func(t *testing.T) {
		f := newTagsFixture(t, h)
		userA, userB := f.newUser(t), f.newUser(t)
		tKeep := f.tag(t, "keep")
		tRem := f.tag(t, "rem")
		b1 := seedBookmark(t, f, userA, false, tKeep, tRem)
		b2 := seedBookmark(t, f, userA, false, tRem)
		bOther := seedBookmark(t, f, userB, false, tRem)

		ctxA := tagsAuthedContext(t, h, userA)
		addName := f.prefix + "added"
		missingName := f.prefix + "nonexistent"

		// Both addTags and removeTags empty -> 400
		res, err := h.BulkUpdateBookmarkTags(ctxA, &api.BulkBookmarkTagsInput{
			BookmarkIds: []uuid.UUID{b1},
		})
		if err != nil {
			t.Fatalf("BulkUpdateBookmarkTags empty: %v", err)
		}
		if _, ok := res.(*api.BulkUpdateBookmarkTagsBadRequest); !ok {
			t.Errorf("empty tags = %#v, want 400", res)
		}

		// Apply: remove tRem, add tKeep (already on b1) + added, missingName ignored
		res, err = h.BulkUpdateBookmarkTags(ctxA, &api.BulkBookmarkTagsInput{
			BookmarkIds: []uuid.UUID{b1, b2, bOther},
			AddTags:     []string{f.prefix + "keep", addName},
			RemoveTags:  []string{f.prefix + "keep", f.prefix + "rem", missingName},
		})
		if err != nil {
			t.Fatalf("BulkUpdateBookmarkTags: %v", err)
		}
		got, ok := res.(*api.BulkOperationResult)
		if !ok {
			t.Fatalf("result = %#v, want *api.BulkOperationResult", res)
		}
		if got.Affected != 2 {
			t.Errorf("affected = %d, want 2", got.Affected)
		}

		// Missing tag must not have been created
		tags, err := h.queries.GetTagsByNames(context.Background(), []string{addName, missingName})
		if err != nil {
			t.Fatalf("GetTagsByNames: %v", err)
		}
		for _, tag := range tags {
			f.tagIDs = append(f.tagIDs, tag.ID)
			if tag.Name == missingName {
				t.Errorf("missing tag %q was unexpectedly created", missingName)
			}
		}

		// b1 should still have keep (overlap) + added, not rem
		b1Tags, err := h.queries.GetTagsByBookmarkID(context.Background(), b1)
		if err != nil {
			t.Fatalf("GetTagsByBookmarkID(b1): %v", err)
		}
		if len(b1Tags) != 2 {
			t.Errorf("b1 tags = %+v, want 2 tags (keep, added)", b1Tags)
		}

		// bOther untouched
		bOtherTags, err := h.queries.GetTagsByBookmarkID(context.Background(), bOther)
		if err != nil {
			t.Fatalf("GetTagsByBookmarkID(bOther): %v", err)
		}
		if len(bOtherTags) != 1 || bOtherTags[0].ID != tRem {
			t.Errorf("bOther tags = %+v, want untouched tRem", bOtherTags)
		}
	})

	t.Run("bulkUpdateBookmarkTags checks 50-tag limit after removeTags and rolls back on overflow", func(t *testing.T) {
		f := newTagsFixture(t, h)
		user := f.newUser(t)
		tagIDs := make([]uuid.UUID, 50)
		for i := range 50 {
			tagIDs[i] = f.tag(t, fmt.Sprintf("t%02d", i))
		}
		bFull := seedBookmark(t, f, user, false, tagIDs...)
		ctx := tagsAuthedContext(t, h, user)

		// Adding 1 without removing fails (51 > 50)
		overTag := f.prefix + "overflow"
		res, err := h.BulkUpdateBookmarkTags(ctx, &api.BulkBookmarkTagsInput{
			BookmarkIds: []uuid.UUID{bFull},
			AddTags:     []string{overTag},
		})
		if err != nil {
			t.Fatalf("BulkUpdateBookmarkTags overflow: %v", err)
		}
		if _, ok := res.(*api.BulkUpdateBookmarkTagsBadRequest); !ok {
			t.Errorf("overflow = %#v, want 400", res)
		}

		// Removing 1 and adding 1 succeeds (50 - 1 + 1 = 50)
		res, err = h.BulkUpdateBookmarkTags(ctx, &api.BulkBookmarkTagsInput{
			BookmarkIds: []uuid.UUID{bFull},
			RemoveTags:  []string{f.prefix + "t00"},
			AddTags:     []string{overTag},
		})
		if err != nil {
			t.Fatalf("BulkUpdateBookmarkTags replace: %v", err)
		}
		got, ok := res.(*api.BulkOperationResult)
		if !ok || got.Affected != 1 {
			t.Errorf("replace = %#v, want affected=1", res)
		}
		created, err := h.queries.GetTagsByNames(context.Background(), []string{overTag})
		if err == nil {
			for _, tag := range created {
				f.tagIDs = append(f.tagIDs, tag.ID)
			}
		}
	})

	t.Run("bulkUpdateBookmarkVisibility updates only changed owned rows", func(t *testing.T) {
		f := newTagsFixture(t, h)
		userA, userB := f.newUser(t), f.newUser(t)
		bPriv := seedBookmark(t, f, userA, false)
		bPub := seedBookmark(t, f, userA, true)
		bOther := seedBookmark(t, f, userB, false)

		ctxA := tagsAuthedContext(t, h, userA)
		res, err := h.BulkUpdateBookmarkVisibility(ctxA, &api.BulkBookmarkVisibilityInput{
			BookmarkIds: []uuid.UUID{bPriv, bPub, bOther},
			IsPublic:    true,
		})
		if err != nil {
			t.Fatalf("BulkUpdateBookmarkVisibility: %v", err)
		}
		got, ok := res.(*api.BulkOperationResult)
		if !ok || got.Affected != 1 {
			t.Errorf("visibility affected = %#v, want 1", res)
		}
	})

	t.Run("bulkDeleteBookmarks deletes only owned rows", func(t *testing.T) {
		f := newTagsFixture(t, h)
		userA, userB := f.newUser(t), f.newUser(t)
		b1 := seedBookmark(t, f, userA, false)
		b2 := seedBookmark(t, f, userA, true)
		bOther := seedBookmark(t, f, userB, false)

		ctxA := tagsAuthedContext(t, h, userA)
		res, err := h.BulkDeleteBookmarks(ctxA, &api.BulkBookmarkDeleteInput{
			BookmarkIds: []uuid.UUID{b1, b2, bOther},
		})
		if err != nil {
			t.Fatalf("BulkDeleteBookmarks: %v", err)
		}
		got, ok := res.(*api.BulkOperationResult)
		if !ok || got.Affected != 2 {
			t.Errorf("delete affected = %#v, want 2", res)
		}
	})

	t.Run("HTTP routes do not conflict with /bookmarks/{id}", func(t *testing.T) {
		server, err := api.NewServer(h, auth.NewSecurityHandler(h.tokens))
		if err != nil {
			t.Fatalf("NewServer: %v", err)
		}
		ts := httptest.NewServer(server)
		t.Cleanup(ts.Close)

		f := newTagsFixture(t, h)
		token := tagsBearerToken(t, h, f.newUser(t))

		// Unauthenticated -> 401
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/bookmarks/bulk/delete", bytes.NewReader([]byte(`{"bookmarkIds":["`+uuid.New().String()+`"]}`)))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST /bookmarks/bulk/delete: %v", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("unauth POST /bookmarks/bulk/delete = %d, want 401", resp.StatusCode)
		}

		// Invalid JSON -> 400
		req, _ = http.NewRequest(http.MethodPost, ts.URL+"/bookmarks/bulk/delete", bytes.NewReader([]byte(`{bad`)))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: token})
		resp, err = http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST /bookmarks/bulk/delete bad json: %v", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("bad json POST /bookmarks/bulk/delete = %d, want 400", resp.StatusCode)
		}

		// Verify /bookmarks/bulk/tags and /bookmarks/bulk/visibility routes
		for _, tc := range []struct {
			path string
			body string
		}{
			{"/bookmarks/bulk/tags", `{"bookmarkIds":["` + uuid.New().String() + `"],"addTags":["go"]}`},
			{"/bookmarks/bulk/visibility", `{"bookmarkIds":["` + uuid.New().String() + `"],"isPublic":true}`},
		} {
			req, _ = http.NewRequest(http.MethodPost, ts.URL+tc.path, bytes.NewReader([]byte(tc.body)))
			req.Header.Set("Content-Type", "application/json")
			resp, err = http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("POST %s unauth: %v", tc.path, err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("unauth POST %s = %d, want 401", tc.path, resp.StatusCode)
			}

			req, _ = http.NewRequest(http.MethodPost, ts.URL+tc.path, bytes.NewReader([]byte(`{bad`)))
			req.Header.Set("Content-Type", "application/json")
			req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: token})
			resp, err = http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("POST %s bad json: %v", tc.path, err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("bad json POST %s = %d, want 400", tc.path, resp.StatusCode)
			}
		}
	})
}
