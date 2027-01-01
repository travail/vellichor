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

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/service"
)

func patchStatusAs(t *testing.T, h *testHandler, userID, bookmarkID uuid.UUID, req *api.BookmarkStatusInput) api.UpdateBookmarkStatusRes {
	t.Helper()
	res, err := h.UpdateBookmarkStatus(bookmarksAuthedContext(t, h, userID), req, api.UpdateBookmarkStatusParams{ID: bookmarkID})
	if err != nil {
		t.Fatalf("UpdateBookmarkStatus: %v", err)
	}
	return res
}

func TestBookmarkStatusLifecycleAndFilters(t *testing.T) {
	h := newTestHandler(t)
	f := newBookmarksFixture(t, h)
	owner, other := f.newUser(t), f.newUser(t)

	// Create three bookmarks: b1 (oldest), b2 (middle), b3 (newest).
	b1 := mustBookmark(t, createAs(t, h, owner, bookmarkInput(t, f.url("1"))))
	b2 := mustBookmark(t, createAs(t, h, owner, bookmarkInput(t, f.url("2"))))
	b3 := mustBookmark(t, createAs(t, h, owner, bookmarkInput(t, f.url("3"))))

	if b1.ReadAt.IsSet() && !b1.ReadAt.IsNull() {
		t.Errorf("new bookmark should be unread, got %+v", b1.ReadAt)
	}
	if b1.ArchivedAt.IsSet() && !b1.ArchivedAt.IsNull() {
		t.Errorf("new bookmark should be unarchived, got %+v", b1.ArchivedAt)
	}
	if b1.IsPinned.Or(false) {
		t.Errorf("new bookmark should be unpinned")
	}

	// Pin b1 (oldest) and mark b2 as read, archive b3.
	res1 := patchStatusAs(t, h, owner, b1.ID, &api.BookmarkStatusInput{IsPinned: api.NewOptBool(true)})
	b1Pinned, ok := res1.(*api.Bookmark)
	if !ok || !b1Pinned.IsPinned.Or(false) {
		t.Fatalf("expected pinned bookmark, got %#v", res1)
	}

	res2 := patchStatusAs(t, h, owner, b2.ID, &api.BookmarkStatusInput{IsRead: api.NewOptBool(true)})
	b2Read, ok := res2.(*api.Bookmark)
	if !ok || !b2Read.ReadAt.IsSet() || b2Read.ReadAt.IsNull() {
		t.Fatalf("expected readAt to be set, got %#v", res2)
	}
	firstReadAt := b2Read.ReadAt.Value

	// Marking read again preserves the original readAt timestamp.
	res2Again := patchStatusAs(t, h, owner, b2.ID, &api.BookmarkStatusInput{IsRead: api.NewOptBool(true)})
	b2ReadAgain, ok := res2Again.(*api.Bookmark)
	if !ok || !b2ReadAgain.ReadAt.Value.Equal(firstReadAt) {
		t.Fatalf("expected readAt preserved (%v), got %#v", firstReadAt, res2Again)
	}

	res3 := patchStatusAs(t, h, owner, b3.ID, &api.BookmarkStatusInput{IsArchived: api.NewOptBool(true)})
	b3Archived, ok := res3.(*api.Bookmark)
	if !ok || !b3Archived.ArchivedAt.IsSet() || b3Archived.ArchivedAt.IsNull() {
		t.Fatalf("expected archivedAt to be set, got %#v", res3)
	}

	// Unfiltered list returns all three with pinned b1 first.
	ownerCtx := bookmarksAuthedContext(t, h, owner)
	allList := listBookmarks(t, h, ownerCtx, api.ListBookmarksParams{})
	if got, want := bookmarkIDs(allList.Items), []uuid.UUID{b1.ID, b3.ID, b2.ID}; !slices.Equal(got, want) || allList.Total != 3 {
		t.Errorf("all = %v (total %d), want %v (total 3)", got, allList.Total, want)
	}

	// Active (isArchived=false) excludes b3 and keeps b1 first.
	activeList := listBookmarks(t, h, ownerCtx, api.ListBookmarksParams{IsArchived: api.NewOptBool(false)})
	if got, want := bookmarkIDs(activeList.Items), []uuid.UUID{b1.ID, b2.ID}; !slices.Equal(got, want) || activeList.Total != 2 {
		t.Errorf("active = %v (total %d), want %v (total 2)", got, activeList.Total, want)
	}

	// Unread + active returns only b1.
	unreadList := listBookmarks(t, h, ownerCtx, api.ListBookmarksParams{
		IsRead:     api.NewOptBool(false),
		IsArchived: api.NewOptBool(false),
	})
	if got, want := bookmarkIDs(unreadList.Items), []uuid.UUID{b1.ID}; !slices.Equal(got, want) || unreadList.Total != 1 {
		t.Errorf("unread active = %v (total %d), want %v (total 1)", got, unreadList.Total, want)
	}

	// Archived returns only b3.
	archivedList := listBookmarks(t, h, ownerCtx, api.ListBookmarksParams{IsArchived: api.NewOptBool(true)})
	if got, want := bookmarkIDs(archivedList.Items), []uuid.UUID{b3.ID}; !slices.Equal(got, want) || archivedList.Total != 1 {
		t.Errorf("archived = %v (total %d), want %v (total 1)", got, archivedList.Total, want)
	}

	// Pinned returns only b1.
	pinnedList := listBookmarks(t, h, ownerCtx, api.ListBookmarksParams{IsPinned: api.NewOptBool(true)})
	if got, want := bookmarkIDs(pinnedList.Items), []uuid.UUID{b1.ID}; !slices.Equal(got, want) || pinnedList.Total != 1 {
		t.Errorf("pinned = %v (total %d), want %v (total 1)", got, pinnedList.Total, want)
	}

	// PUT /bookmarks/{id} must preserve existing readAt, archivedAt, and isPinned in DB and response.
	setAllRes := patchStatusAs(t, h, owner, b1.ID, &api.BookmarkStatusInput{
		IsRead:     api.NewOptBool(true),
		IsArchived: api.NewOptBool(true),
		IsPinned:   api.NewOptBool(true),
	})
	b1All, ok := setAllRes.(*api.Bookmark)
	if !ok || !b1All.IsPinned.Or(false) || b1All.ReadAt.IsNull() || b1All.ArchivedAt.IsNull() {
		t.Fatalf("expected all status fields set on b1, got %#v", setAllRes)
	}
	updateInput := bookmarkInput(t, f.url("1"), f.tag("updated"))
	updateRes := updateAs(t, h, owner, b1.ID, updateInput)
	b1Updated, ok := updateRes.(*api.Bookmark)
	if !ok {
		t.Fatalf("PUT failed: %#v", updateRes)
	}
	if !b1Updated.IsPinned.Or(false) || !b1Updated.ReadAt.Value.Equal(b1All.ReadAt.Value) || !b1Updated.ArchivedAt.Value.Equal(b1All.ArchivedAt.Value) {
		t.Fatalf("PUT must preserve all status fields in response, got %#v (want readAt=%v archivedAt=%v pinned=true)", b1Updated, b1All.ReadAt.Value, b1All.ArchivedAt.Value)
	}
	getRes, err := h.GetBookmark(ownerCtx, api.GetBookmarkParams{ID: b1.ID})
	if err != nil {
		t.Fatalf("GetBookmark: %v", err)
	}
	b1Fetched, ok := getRes.(*api.Bookmark)
	if !ok || !b1Fetched.IsPinned.Or(false) || !b1Fetched.ReadAt.Value.Equal(b1All.ReadAt.Value) || !b1Fetched.ArchivedAt.Value.Equal(b1All.ArchivedAt.Value) {
		t.Fatalf("GET after PUT must preserve all status fields in DB, got %#v", getRes)
	}

	// Empty status input returns 400.
	emptyRes := patchStatusAs(t, h, owner, b1.ID, &api.BookmarkStatusInput{})
	if _, ok := emptyRes.(*api.UpdateBookmarkStatusBadRequest); !ok {
		t.Errorf("empty status input = %#v, want 400", emptyRes)
	}

	// Other user cannot update b1 (404).
	otherRes := patchStatusAs(t, h, other, b1.ID, &api.BookmarkStatusInput{IsPinned: api.NewOptBool(false)})
	if _, ok := otherRes.(*api.UpdateBookmarkStatusNotFound); !ok {
		t.Errorf("other user status update = %#v, want 404", otherRes)
	}

	// Clearing readAt sets it back to null.
	clearReadRes := patchStatusAs(t, h, owner, b2.ID, &api.BookmarkStatusInput{IsRead: api.NewOptBool(false)})
	b2Unread, ok := clearReadRes.(*api.Bookmark)
	if !ok || !b2Unread.ReadAt.IsNull() {
		t.Fatalf("expected readAt cleared to null, got %#v", clearReadRes)
	}
}

func TestBookmarkStatusHTTPAndTokenScopes(t *testing.T) {
	h, apiTokenSvc, server := newTestServerWithAPITokens(t, nil)
	f := newBookmarksFixture(t, h)
	owner := f.newUser(t)
	b := mustBookmark(t, createAs(t, h, owner, bookmarkInput(t, f.url("http-status"))))

	ts := httptest.NewServer(server)
	t.Cleanup(ts.Close)

	readTok, err := apiTokenSvc.Create(context.Background(), owner, service.CreateAPITokenInput{
		Name:   "read-only",
		Scopes: []string{auth.ScopeBookmarksRead},
	})
	if err != nil {
		t.Fatalf("create read token: %v", err)
	}
	writeTok, err := apiTokenSvc.Create(context.Background(), owner, service.CreateAPITokenInput{
		Name:   "write",
		Scopes: []string{auth.ScopeBookmarksWrite},
	})
	if err != nil {
		t.Fatalf("create write token: %v", err)
	}

	doPatch := func(token, body string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPatch, ts.URL+"/bookmarks/"+b.ID.String()+"/status", bytes.NewBufferString(body))
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("Do: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		out, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, out
	}

	if code, body := doPatch(readTok.Token, `{"isPinned":true}`); code != http.StatusForbidden {
		t.Errorf("read-only token PATCH status = %d, want 403 (body: %s)", code, body)
	}
	if code, body := doPatch(writeTok.Token, `{"isPinned":null}`); code != http.StatusBadRequest {
		t.Errorf("null boolean PATCH status = %d, want 400 (body: %s)", code, body)
	}
	code, body := doPatch(writeTok.Token, `{"isPinned":true}`)
	if code != http.StatusOK {
		t.Fatalf("write token PATCH status = %d, want 200 (body: %s)", code, body)
	}
	var updated api.Bookmark
	if err := json.Unmarshal(body, &updated); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !updated.IsPinned.Or(false) {
		t.Errorf("expected isPinned=true, got %+v", updated.IsPinned)
	}
}
