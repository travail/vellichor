package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
)

func exportAs(t *testing.T, h *testHandler, ctx context.Context) string {
	t.Helper()
	res, err := h.ExportBookmarks(ctx)
	if err != nil {
		t.Fatalf("ExportBookmarks: %v", err)
	}
	ok, isOK := res.(*api.ExportBookmarksOKHeaders)
	if !isOK {
		t.Fatalf("ExportBookmarks result = %#v, want *api.ExportBookmarksOKHeaders", res)
	}
	body, err := io.ReadAll(ok.Response)
	if err != nil {
		t.Fatalf("read export: %v", err)
	}
	return string(body)
}

func TestExportBookmarks(t *testing.T) {
	h := newTestHandler(t)

	t.Run("exports only the caller's bookmarks, oldest first, with tags and title", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user, other := f.newUser(t), f.newUser(t)

		mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("first"), f.tag("b"), f.tag("a"))))
		// A bookmark without tags must not break the export.
		mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("second"))))
		createAs(t, h, other, bookmarkInput(t, f.url("other")))

		if _, err := h.pool.Exec(context.Background(),
			"UPDATE pages SET title = $1, description = $2 WHERE url = $3",
			"First <page>", "About & more", f.url("first")); err != nil {
			t.Fatalf("set page title: %v", err)
		}

		got := exportAs(t, h, bookmarksAuthedContext(t, h, user))

		if strings.Contains(got, f.url("other")) {
			t.Errorf("export contains another user's bookmark:\n%s", got)
		}
		first, second := strings.Index(got, f.url("first")), strings.Index(got, f.url("second"))
		if first < 0 || second < 0 || first > second {
			t.Fatalf("want first before second (oldest first), got positions %d and %d:\n%s", first, second, got)
		}
		if want := `TAGS="` + f.tag("a") + "," + f.tag("b") + `"`; !strings.Contains(got, want) {
			t.Errorf("export lacks %q:\n%s", want, got)
		}
		if want := ">First &lt;page&gt;</A>"; !strings.Contains(got, want) {
			t.Errorf("export lacks the escaped title %q:\n%s", want, got)
		}
		if want := "<DD>About &amp; more"; !strings.Contains(got, want) {
			t.Errorf("export lacks the escaped description %q:\n%s", want, got)
		}
		// The second bookmark has neither tags nor title: the URL is its link text.
		if want := ">" + f.url("second") + "</A>"; !strings.Contains(got, want) {
			t.Errorf("export lacks the URL as link text %q:\n%s", want, got)
		}
		if got := strings.Count(got, "TAGS="); got != 1 {
			t.Errorf("TAGS appears %d times, want 1 (only the tagged bookmark)", got)
		}
	})

	t.Run("exports an empty file for a user without bookmarks", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)

		got := exportAs(t, h, bookmarksAuthedContext(t, h, user))

		if !strings.Contains(got, "<!DOCTYPE NETSCAPE-Bookmark-file-1>") || strings.Contains(got, "<DT>") {
			t.Errorf("want a skeleton without entries, got:\n%s", got)
		}
	})
}

func TestExportBookmarksHTTP(t *testing.T) {
	h := newTestHandler(t)
	server, err := api.NewServer(h, auth.NewSecurityHandler(h.tokens))
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ts := httptest.NewServer(server)
	t.Cleanup(ts.Close)

	do := func(t *testing.T, token string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, ts.URL+"/bookmarks/export", nil)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		if token != "" {
			req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: token})
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET /bookmarks/export: %v", err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		return resp
	}

	t.Run("serves the file as an HTML attachment, not as a bookmark ID", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		createAs(t, h, user, bookmarkInput(t, f.url("1")))

		resp := do(t, tagsBearerToken(t, h, user))

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		if got, want := resp.Header.Get("Content-Type"), "text/html; charset=utf-8"; got != want {
			t.Errorf("Content-Type = %q, want %q", got, want)
		}
		if got, want := resp.Header.Get("Content-Disposition"), `attachment; filename="vellichor-bookmarks.html"`; got != want {
			t.Errorf("Content-Disposition = %q, want %q", got, want)
		}
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		if !strings.Contains(string(body), f.url("1")) {
			t.Errorf("body lacks the bookmark:\n%s", body)
		}
	})

	t.Run("responds 401 without authentication", func(t *testing.T) {
		resp := do(t, "")

		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", resp.StatusCode)
		}
	})
}
