package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
)

// seedBookmark stores a page with the given metadata and bookmarks it for the
// user. An empty title or description is stored as NULL, and rate 0 as no rate.
func seedBookmark(t *testing.T, h *testHandler, user uuid.UUID, rawURL, title, description string, rate int, tags ...string) uuid.UUID {
	t.Helper()
	text := func(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }
	seedPageWithMeta(t, h.queries, rawURL, text(title), text(description))
	req := bookmarkInput(t, rawURL, tags...)
	if rate != 0 {
		req.Rate = api.NewOptNilInt(rate)
	}
	return mustBookmark(t, createAs(t, h, user, req)).ID
}

// assertSearchResult checks that the list holds exactly the wanted bookmarks
// (in any order) and that total agrees with the items. The default limit covers
// every bookmark these tests create, so a mismatch means the count query and
// the list query filter differently.
func assertSearchResult(t *testing.T, name string, list *api.BookmarkList, want ...uuid.UUID) {
	t.Helper()
	got := bookmarkIDs(list.Items)
	cmp := func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) }
	slices.SortFunc(got, cmp)
	want = slices.Clone(want)
	slices.SortFunc(want, cmp)
	if !slices.Equal(got, want) {
		t.Errorf("%s: ids = %v, want %v", name, got, want)
	}
	if list.Total != len(list.Items) {
		t.Errorf("%s: total = %d, items = %d, want them equal", name, list.Total, len(list.Items))
	}
}

func TestListBookmarksSearch(t *testing.T) {
	h := newTestHandler(t)

	t.Run("q matches the title, description and URL case-insensitively and ignores others' bookmarks", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user, other := f.newUser(t), f.newUser(t)
		ctx := bookmarksAuthedContext(t, h, user)

		byTitle := seedBookmark(t, h, user, f.url("a"), "Go Concurrency Patterns", "", 0)
		byDescription := seedBookmark(t, h, user, f.url("b"), "", "A guide to Rust ownership", 0)
		byURL := seedBookmark(t, h, user, f.url("needle-c"), "", "", 0)
		seedBookmark(t, h, other, f.url("d"), "Go Concurrency", "ownership needle", 0)

		all := []uuid.UUID{byTitle, byDescription, byURL}
		for _, tc := range []struct {
			name string
			q    string
			want []uuid.UUID
		}{
			{"title", "concurrency", []uuid.UUID{byTitle}},
			{"title in another case", "CONCURRENCY", []uuid.UUID{byTitle}},
			{"description", "Ownership", []uuid.UUID{byDescription}},
			{"url", "needle", []uuid.UUID{byURL}},
			{"substring across the middle of a word", "ncurren", []uuid.UUID{byTitle}},
			{"surrounding whitespace is ignored", "  concurrency\t", []uuid.UUID{byTitle}},
			{"no match", "nonexistent", nil},
			{"blank is the same as omitted", "   ", all},
		} {
			list := listBookmarks(t, h, ctx, api.ListBookmarksParams{Q: api.NewOptString(tc.q)})
			assertSearchResult(t, tc.name, list, tc.want...)
		}
		assertSearchResult(t, "omitted", listBookmarks(t, h, ctx, api.ListBookmarksParams{}), all...)
	})

	t.Run("q matches the note of the user's own bookmarks", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user, other := f.newUser(t), f.newUser(t)
		ctx := bookmarksAuthedContext(t, h, user)

		seedNoted := func(user uuid.UUID, name, note string) uuid.UUID {
			req := bookmarkInput(t, f.url(name))
			req.Note = api.NewOptNilString(note)
			return mustBookmark(t, createAs(t, h, user, req)).ID
		}
		noted := seedNoted(user, "1", "Read before the Kubernetes upgrade")
		seedNoted(user, "2", "unrelated memo")
		seedBookmark(t, h, user, f.url("3"), "", "", 0) // no note
		seedNoted(other, "4", "kubernetes")

		for _, tc := range []struct {
			name string
			q    string
			want []uuid.UUID
		}{
			{"a word only in the note", "Kubernetes", []uuid.UUID{noted}},
			{"another case", "KUBERNETES", []uuid.UUID{noted}},
			{"no match", "nonexistent", nil},
		} {
			list := listBookmarks(t, h, ctx, api.ListBookmarksParams{Q: api.NewOptString(tc.q)})
			assertSearchResult(t, tc.name, list, tc.want...)
		}
	})

	t.Run("q matches LIKE metacharacters literally", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		ctx := bookmarksAuthedContext(t, h, user)

		percent := seedBookmark(t, h, user, f.url("1"), "pct 100% sure", "", 0)
		seedBookmark(t, h, user, f.url("2"), "pct 100 percent", "", 0)
		underscore := seedBookmark(t, h, user, f.url("3"), "und a_b", "", 0)
		seedBookmark(t, h, user, f.url("4"), "und axb", "", 0)
		inner := seedBookmark(t, h, user, f.url("5"), `bs back\slash`, "", 0)
		trailing := seedBookmark(t, h, user, f.url("6"), `bs trail\`, "", 0)
		escapedPercent := seedBookmark(t, h, user, f.url("7"), `bs lit\%x`, "", 0)
		other := seedBookmark(t, h, user, f.url("8"), `bs lit\Zx`, "", 0)

		for _, tc := range []struct {
			name string
			q    string
			want []uuid.UUID
		}{
			{"percent", "100%", []uuid.UUID{percent}},
			{"underscore", "a_b", []uuid.UUID{underscore}},
			{"backslash in the middle", `back\s`, []uuid.UUID{inner}},
			{"backslash at the end", `trail\`, []uuid.UUID{trailing}},
			{"backslash before a percent", `\%`, []uuid.UUID{escapedPercent}},
			{"lone backslash", `\`, []uuid.UUID{inner, trailing, escapedPercent, other}},
		} {
			list := listBookmarks(t, h, ctx, api.ListBookmarksParams{Q: api.NewOptString(tc.q)})
			assertSearchResult(t, tc.name, list, tc.want...)
		}
	})

	t.Run("tag matches the exact name only", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		ctx := bookmarksAuthedContext(t, h, user)

		both := seedBookmark(t, h, user, f.url("1"), "", "", 0, f.tag("Go"), f.tag("Web"))
		onlyGopher := seedBookmark(t, h, user, f.url("2"), "", "", 0, f.tag("Gopher"))
		untagged := seedBookmark(t, h, user, f.url("3"), "", "", 0)

		for _, tc := range []struct {
			name string
			tag  string
			want []uuid.UUID
		}{
			{"exact", f.tag("Go"), []uuid.UUID{both}},
			{"another tag of the same bookmark", f.tag("Web"), []uuid.UUID{both}},
			{"a longer name that starts with the tag", f.tag("Gopher"), []uuid.UUID{onlyGopher}},
			{"a prefix of a name", f.tag("G"), nil},
			{"another case", f.tag("go"), nil},
			{"unknown", f.tag("none"), nil},
			{"surrounding whitespace is ignored", " " + f.tag("Go") + " ", []uuid.UUID{both}},
			{"blank is the same as omitted", "  ", []uuid.UUID{both, onlyGopher, untagged}},
		} {
			list := listBookmarks(t, h, ctx, api.ListBookmarksParams{Tag: api.NewOptString(tc.tag)})
			assertSearchResult(t, tc.name, list, tc.want...)
		}
	})

	t.Run("rate is a minimum and excludes bookmarks without a rate", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		ctx := bookmarksAuthedContext(t, h, user)

		one := seedBookmark(t, h, user, f.url("1"), "", "", 1)
		three := seedBookmark(t, h, user, f.url("2"), "", "", 3)
		five := seedBookmark(t, h, user, f.url("3"), "", "", 5)
		seedBookmark(t, h, user, f.url("4"), "", "", 0)

		for _, tc := range []struct {
			rate int
			want []uuid.UUID
		}{
			{1, []uuid.UUID{one, three, five}},
			{3, []uuid.UUID{three, five}},
			{4, []uuid.UUID{five}},
			{5, []uuid.UUID{five}},
		} {
			list := listBookmarks(t, h, ctx, api.ListBookmarksParams{Rate: api.NewOptInt(tc.rate)})
			assertSearchResult(t, "rate "+string(rune('0'+tc.rate)), list, tc.want...)
		}
	})

	t.Run("several filters are combined with AND", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		ctx := bookmarksAuthedContext(t, h, user)

		match := seedBookmark(t, h, user, f.url("1"), "Go tour", "", 4, f.tag("go"))
		seedBookmark(t, h, user, f.url("2"), "Go tour", "", 2, f.tag("go"))   // rate too low
		seedBookmark(t, h, user, f.url("3"), "Go tour", "", 4, f.tag("web"))  // wrong tag
		seedBookmark(t, h, user, f.url("4"), "Rust tour", "", 4, f.tag("go")) // wrong keyword

		list := listBookmarks(t, h, ctx, api.ListBookmarksParams{
			Q:    api.NewOptString("go tour"),
			Tag:  api.NewOptString(f.tag("go")),
			Rate: api.NewOptInt(3),
		})
		assertSearchResult(t, "q+tag+rate", list, match)
	})

	t.Run("total counts the filtered bookmarks and paging applies to them", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		ctx := bookmarksAuthedContext(t, h, user)

		var matching []uuid.UUID // oldest first
		for _, s := range []string{"1", "2", "3", "4", "5"} {
			matching = append(matching, seedBookmark(t, h, user, f.url("m"+s), "wanted "+s, "", 0))
			seedBookmark(t, h, user, f.url("x"+s), "unrelated "+s, "", 0)
		}
		newestFirst := slices.Clone(matching)
		slices.Reverse(newestFirst)

		for _, tc := range []struct {
			name        string
			page, limit int
			want        []uuid.UUID
		}{
			{"first page", 1, 2, newestFirst[0:2]},
			{"second page", 2, 2, newestFirst[2:4]},
			{"last partial page", 3, 2, newestFirst[4:5]},
			{"beyond the last page", 4, 2, nil},
		} {
			list := listBookmarks(t, h, ctx, api.ListBookmarksParams{
				Q:    api.NewOptString("wanted"),
				Page: api.NewOptInt(tc.page), Limit: api.NewOptInt(tc.limit),
			})
			if list.Total != 5 {
				t.Errorf("%s: total = %d, want 5", tc.name, list.Total)
			}
			if got := bookmarkIDs(list.Items); !slices.Equal(got, tc.want) {
				t.Errorf("%s: ids = %v, want %v", tc.name, got, tc.want)
			}
		}
	})

	t.Run("a tab or newline in q is searched, not rejected", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		ctx := bookmarksAuthedContext(t, h, user)
		id := seedBookmark(t, h, user, f.url("1"), "line one\n\ttabbed", "", 0)

		list := listBookmarks(t, h, ctx, api.ListBookmarksParams{Q: api.NewOptString("one\n\ttab")})
		assertSearchResult(t, "tab and newline", list, id)
	})

	t.Run("invalid values are answered with 400", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		ctx := bookmarksAuthedContext(t, h, f.newUser(t))

		for name, params := range map[string]api.ListBookmarksParams{
			"q with invalid UTF-8":         {Q: api.NewOptString("a\xffb")},
			"q with NUL":                   {Q: api.NewOptString("a\x00b")},
			"tag with invalid UTF-8":       {Tag: api.NewOptString("a\xffb")},
			"tag with NUL":                 {Tag: api.NewOptString("a\x00b")},
			"tag with a control character": {Tag: api.NewOptString("a\tb")},
		} {
			res, err := h.ListBookmarks(ctx, params)
			if err != nil {
				t.Fatalf("%s: ListBookmarks: %v", name, err)
			}
			if _, ok := res.(*api.ListBookmarksBadRequest); !ok {
				t.Errorf("%s: result = %#v, want *api.ListBookmarksBadRequest", name, res)
			}
		}
	})
}

func TestListBookmarksSearchHTTP(t *testing.T) {
	h := newTestHandler(t)
	server, err := api.NewServer(h, auth.NewSecurityHandler(h.tokens))
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ts := httptest.NewServer(server)
	t.Cleanup(ts.Close)

	get := func(t *testing.T, token, rawQuery string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, ts.URL+"/bookmarks?"+rawQuery, nil)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		if token != "" {
			req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: token})
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET /bookmarks: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		out, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		return resp.StatusCode, out
	}

	t.Run("without Authorization responds 401", func(t *testing.T) {
		if status, _ := get(t, "", "q=x"); status != http.StatusUnauthorized {
			t.Errorf("status = %d, want %d", status, http.StatusUnauthorized)
		}
	})

	t.Run("filters are read from the query string", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		token := tagsBearerToken(t, h, user)
		id := seedBookmark(t, h, user, f.url("1"), "Hello\tWorld 100%", "", 4, f.tag("go"))
		seedBookmark(t, h, user, f.url("2"), "Hello", "", 2, f.tag("go"))

		for name, rawQuery := range map[string]string{
			"q with an encoded tab and percent": "q=hello%09world%20100%25&tag=" + f.tag("go") + "&rate=3",
			"q only":                            "q=world",
		} {
			status, body := get(t, token, rawQuery)
			if status != http.StatusOK {
				t.Fatalf("%s: status = %d, want %d (body: %s)", name, status, http.StatusOK, body)
			}
			var list struct {
				Total int `json:"total"`
				Items []struct {
					ID uuid.UUID `json:"id"`
				} `json:"items"`
			}
			if err := json.Unmarshal(body, &list); err != nil {
				t.Fatalf("%s: unmarshal %s: %v", name, body, err)
			}
			if list.Total != 1 || len(list.Items) != 1 || list.Items[0].ID != id {
				t.Errorf("%s: list = %+v, want only %s", name, list, id)
			}
		}
	})

	t.Run("invalid requests respond 400", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		token := tagsBearerToken(t, h, f.newUser(t))

		for name, rawQuery := range map[string]string{
			"q with invalid UTF-8":   "q=a%FFb",
			"q with NUL":             "q=a%00b",
			"tag with invalid UTF-8": "tag=a%FFb",
			"tag with NUL":           "tag=a%00b",
			"tag with a tab":         "tag=a%09b",
			"q of 201 characters":    "q=" + strings.Repeat("a", 201),
			"tag of 101 characters":  "tag=" + strings.Repeat("a", 101),
			"rate 0":                 "rate=0",
			"rate 6":                 "rate=6",
			"rate not a number":      "rate=high",
		} {
			if status, body := get(t, token, rawQuery); status != http.StatusBadRequest {
				t.Errorf("%s: status = %d, want %d (body: %s)", name, status, http.StatusBadRequest, body)
			}
		}
	})

	t.Run("the limits themselves are accepted", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		token := tagsBearerToken(t, h, f.newUser(t))

		for name, rawQuery := range map[string]string{
			"q of 200 characters":   "q=" + strings.Repeat("a", 200),
			"tag of 100 characters": "tag=" + strings.Repeat("a", 100),
			"rate 1":                "rate=1",
			"rate 5":                "rate=5",
		} {
			if status, body := get(t, token, rawQuery); status != http.StatusOK {
				t.Errorf("%s: status = %d, want %d (body: %s)", name, status, http.StatusOK, body)
			}
		}
	})
}

func TestListBookmarksAdvancedFiltersAndSort(t *testing.T) {
	h := newTestHandler(t)

	t.Run("tags with tagMode and/or, legacy tag combination, and untagged", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		ctx := bookmarksAuthedContext(t, h, user)

		tGo, tWeb, tDB := f.tag("go"), f.tag("web"), f.tag("db,sql")
		bGoWeb := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("goweb"), tGo, tWeb))).ID
		bGoDB := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("godb"), tGo, tDB))).ID
		bUntagged := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, f.url("untagged")))).ID

		// Default tagMode (and)
		assertSearchResult(t, "tags and", listBookmarks(t, h, ctx, api.ListBookmarksParams{
			Tags: []string{tGo, tWeb},
		}), bGoWeb)

		// Comma inside tag name with AND
		assertSearchResult(t, "tags with comma", listBookmarks(t, h, ctx, api.ListBookmarksParams{
			Tags:    []string{tGo, tDB},
			TagMode: api.NewOptListBookmarksTagMode(api.ListBookmarksTagModeAnd),
		}), bGoDB)

		// tagMode=or
		assertSearchResult(t, "tags or", listBookmarks(t, h, ctx, api.ListBookmarksParams{
			Tags:    []string{tWeb, tDB},
			TagMode: api.NewOptListBookmarksTagMode(api.ListBookmarksTagModeOr),
		}), bGoWeb, bGoDB)

		// Independent AND with legacy tag: tag=go & tags=[web, db] & tagMode=or
		assertSearchResult(t, "legacy tag + tags or", listBookmarks(t, h, ctx, api.ListBookmarksParams{
			Tag:     api.NewOptString(tGo),
			Tags:    []string{tWeb, tDB},
			TagMode: api.NewOptListBookmarksTagMode(api.ListBookmarksTagModeOr),
		}), bGoWeb, bGoDB)

		// Blank-only items and duplicates are ignored
		assertSearchResult(t, "blank and duplicate tags", listBookmarks(t, h, ctx, api.ListBookmarksParams{
			Tags: []string{"  ", tGo, tGo, tWeb},
		}), bGoWeb)

		// All-blank tags behaves as omitted
		assertSearchResult(t, "all-blank tags", listBookmarks(t, h, ctx, api.ListBookmarksParams{
			Tags: []string{" ", "  "},
		}), bGoWeb, bGoDB, bUntagged)

		// untagged=true / false
		assertSearchResult(t, "untagged=true", listBookmarks(t, h, ctx, api.ListBookmarksParams{
			Untagged: api.NewOptBool(true),
		}), bUntagged)
		assertSearchResult(t, "untagged=false", listBookmarks(t, h, ctx, api.ListBookmarksParams{
			Untagged: api.NewOptBool(false),
		}), bGoWeb, bGoDB)

		// Contradictory tags + untagged=true returns 0 items (not 400)
		assertSearchResult(t, "tags + untagged=true", listBookmarks(t, h, ctx, api.ListBookmarksParams{
			Tags:     []string{tGo},
			Untagged: api.NewOptBool(true),
		}))
	})

	t.Run("isPublic and metaStatus filters", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		ctx := bookmarksAuthedContext(t, h, user)

		pubReq := bookmarkInput(t, f.url("pub"))
		pubReq.IsPublic = api.NewOptBool(true)
		bPub := mustBookmark(t, createAs(t, h, user, pubReq)).ID

		privReq := bookmarkInput(t, f.url("priv"))
		privReq.IsPublic = api.NewOptBool(false)
		bPriv := mustBookmark(t, createAs(t, h, user, privReq)).ID

		if _, err := h.pool.Exec(context.Background(), `UPDATE pages SET meta_status = 'failed' WHERE url = $1`, f.url("pub")); err != nil {
			t.Fatalf("update meta_status failed: %v", err)
		}
		if _, err := h.pool.Exec(context.Background(), `UPDATE pages SET meta_status = 'fetched' WHERE url = $1`, f.url("priv")); err != nil {
			t.Fatalf("update meta_status fetched: %v", err)
		}

		assertSearchResult(t, "isPublic=true", listBookmarks(t, h, ctx, api.ListBookmarksParams{
			IsPublic: api.NewOptBool(true),
		}), bPub)
		assertSearchResult(t, "isPublic=false", listBookmarks(t, h, ctx, api.ListBookmarksParams{
			IsPublic: api.NewOptBool(false),
		}), bPriv)
		assertSearchResult(t, "metaStatus=failed", listBookmarks(t, h, ctx, api.ListBookmarksParams{
			MetaStatus: api.NewOptListBookmarksMetaStatus(api.ListBookmarksMetaStatusFailed),
		}), bPub)
		assertSearchResult(t, "metaStatus=fetched", listBookmarks(t, h, ctx, api.ListBookmarksParams{
			MetaStatus: api.NewOptListBookmarksMetaStatus(api.ListBookmarksMetaStatusFetched),
		}), bPriv)
	})

	t.Run("domain filter matches host exactly for IPv4, IPv6, port, and userinfo URLs", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		ctx := bookmarksAuthedContext(t, h, user)

		bExample := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, "https://Example.COM:8443/path?x=1"))).ID
		bSub := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, "https://docs.example.com/guide"))).ID
		bUserinfo := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, "https://auth.example.org/repo"))).ID
		if _, err := h.pool.Exec(context.Background(), `UPDATE pages SET url = 'https://alice:secret@auth.example.org/repo' WHERE url = 'https://auth.example.org/repo'`); err != nil {
			t.Fatalf("update userinfo url: %v", err)
		}
		bIPv4 := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, "http://192.0.2.10:8080/admin"))).ID
		bIPv6 := mustBookmark(t, createAs(t, h, user, bookmarkInput(t, "http://[::1]:3000/status"))).ID

		assertSearchResult(t, "case-insensitive host", listBookmarks(t, h, ctx, api.ListBookmarksParams{
			Domain: api.NewOptString("  EXAMPLE.com "),
		}), bExample)
		assertSearchResult(t, "subdomain does not match parent", listBookmarks(t, h, ctx, api.ListBookmarksParams{
			Domain: api.NewOptString("docs.example.com"),
		}), bSub)
		assertSearchResult(t, "userinfo stripped", listBookmarks(t, h, ctx, api.ListBookmarksParams{
			Domain: api.NewOptString("auth.example.org"),
		}), bUserinfo)
		assertSearchResult(t, "IPv4 host", listBookmarks(t, h, ctx, api.ListBookmarksParams{
			Domain: api.NewOptString("192.0.2.10"),
		}), bIPv4)
		assertSearchResult(t, "IPv6 bracketed host", listBookmarks(t, h, ctx, api.ListBookmarksParams{
			Domain: api.NewOptString("[::1]"),
		}), bIPv6)
		assertSearchResult(t, "domain with port returns 0 items", listBookmarks(t, h, ctx, api.ListBookmarksParams{
			Domain: api.NewOptString("example.com:8443"),
		}))
	})

	t.Run("sort orders keep pinned first and unrated last", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		ctx := bookmarksAuthedContext(t, h, user)

		makeRated := func(name string, rate int) uuid.UUID {
			req := bookmarkInput(t, f.url(name))
			if rate > 0 {
				req.Rate = api.NewOptNilInt(rate)
			}
			return mustBookmark(t, createAs(t, h, user, req)).ID
		}
		bPinned := makeRated("pinned", 1)
		bHigh := makeRated("high", 5)
		bMid := makeRated("mid", 3)
		bUnrated := makeRated("unrated", 0)

		if _, err := h.UpdateBookmarkStatus(ctx, &api.BookmarkStatusInput{
			IsPinned: api.NewOptBool(true),
		}, api.UpdateBookmarkStatusParams{ID: bPinned}); err != nil {
			t.Fatalf("pin bookmark: %v", err)
		}

		base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		setTimes := func(id uuid.UUID, createdOffset, updatedOffset time.Duration) {
			if _, err := h.pool.Exec(context.Background(),
				`UPDATE bookmarks SET created_at = $2, updated_at = $3 WHERE id = $1`,
				id, base.Add(createdOffset), base.Add(updatedOffset),
			); err != nil {
				t.Fatalf("update timestamps: %v", err)
			}
		}
		setTimes(bPinned, 1*time.Hour, 1*time.Hour)
		setTimes(bHigh, 2*time.Hour, 4*time.Hour)
		setTimes(bMid, 4*time.Hour, 2*time.Hour)
		setTimes(bUnrated, 3*time.Hour, 3*time.Hour)

		for _, tc := range []struct {
			sort api.ListBookmarksSort
			want []uuid.UUID
		}{
			{api.ListBookmarksSortCreatedDesc, []uuid.UUID{bPinned, bMid, bUnrated, bHigh}},
			{api.ListBookmarksSortCreatedAsc, []uuid.UUID{bPinned, bHigh, bUnrated, bMid}},
			{api.ListBookmarksSortUpdatedDesc, []uuid.UUID{bPinned, bHigh, bUnrated, bMid}},
			{api.ListBookmarksSortUpdatedAsc, []uuid.UUID{bPinned, bMid, bUnrated, bHigh}},
			{api.ListBookmarksSortRateDesc, []uuid.UUID{bPinned, bHigh, bMid, bUnrated}},
			{api.ListBookmarksSortRateAsc, []uuid.UUID{bPinned, bMid, bHigh, bUnrated}},
		} {
			list := listBookmarks(t, h, ctx, api.ListBookmarksParams{
				Sort: api.NewOptListBookmarksSort(tc.sort),
			})
			if got := bookmarkIDs(list.Items); !slices.Equal(got, tc.want) {
				t.Errorf("sort=%s: ids = %v, want %v", tc.sort, got, tc.want)
			}
		}
	})

	t.Run("HTTP query validation rejects invalid tags, domain, tagMode, metaStatus, and sort", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		token := tagsBearerToken(t, h, f.newUser(t))
		server, err := api.NewServer(h, auth.NewSecurityHandler(h.tokens))
		if err != nil {
			t.Fatalf("NewServer: %v", err)
		}
		ts := httptest.NewServer(server)
		t.Cleanup(ts.Close)

		get := func(rawQuery string) int {
			req, err := http.NewRequest(http.MethodGet, ts.URL+"/bookmarks?"+rawQuery, nil)
			if err != nil {
				t.Fatalf("NewRequest: %v", err)
			}
			req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: token})
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("GET /bookmarks: %v", err)
			}
			_ = resp.Body.Close()
			return resp.StatusCode
		}

		for name, rawQuery := range map[string]string{
			"tags with tab-only element": "tags=%09",
			"tags with invalid UTF-8":    "tags=a%FFb",
			"tags with > 50 elements":    strings.Repeat("tags=a&", 51),
			"tags element > 100 chars":   "tags=" + strings.Repeat("a", 101),
			"tagMode invalid":            "tagMode=xor",
			"metaStatus invalid":         "metaStatus=unknown",
			"domain with control char":   "domain=example.com%09",
			"domain > 255 chars":         "domain=" + strings.Repeat("a", 256),
			"sort invalid":               "sort=title_asc",
		} {
			if status := get(rawQuery); status != http.StatusBadRequest {
				t.Errorf("%s: status = %d, want %d", name, status, http.StatusBadRequest)
			}
		}
	})
}
