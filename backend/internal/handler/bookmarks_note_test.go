package handler

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
)

func TestNormalizeNote(t *testing.T) {
	var null api.OptNilString
	null.SetToNull()

	tests := []struct {
		name    string
		in      api.OptNilString
		want    string
		valid   bool
		wantErr bool
	}{
		{name: "omitted", in: api.OptNilString{}},
		{name: "null", in: null},
		{name: "plain", in: api.NewOptNilString("read later"), want: "read later", valid: true},
		{name: "surrounding whitespace is removed", in: api.NewOptNilString(" \n\tmemo \r\n"), want: "memo", valid: true},
		{name: "NEL at the edge is removed", in: api.NewOptNilString("\u0085memo\u0085"), want: "memo", valid: true},
		{name: "blank is none", in: api.NewOptNilString(" \n\t "), valid: false},
		{name: "empty is none", in: api.NewOptNilString(""), valid: false},
		{name: "inner newline and tab are kept", in: api.NewOptNilString("a\n\tb\r\nc"), want: "a\n\tb\r\nc", valid: true},
		{name: "exactly 2000 runes", in: api.NewOptNilString(strings.Repeat("あ", 2000)), want: strings.Repeat("あ", 2000), valid: true},
		{name: "2001 runes", in: api.NewOptNilString(strings.Repeat("あ", 2001)), wantErr: true},
		{name: "NUL", in: api.NewOptNilString("a\x00b"), wantErr: true},
		{name: "ESC", in: api.NewOptNilString("a\x1bb"), wantErr: true},
		{name: "DEL", in: api.NewOptNilString("a\x7fb"), wantErr: true},
		{name: "C1 control", in: api.NewOptNilString("a\u0090b"), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := normalizeNote(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr = %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if got.Valid != tt.valid || got.String != tt.want {
				t.Errorf("got = %+v, want valid = %v and %q", got, tt.valid, tt.want)
			}
		})
	}
}

func TestBookmarkNoteHTTP(t *testing.T) {
	h := newTestHandler(t)
	server, err := api.NewServer(h, auth.NewSecurityHandler(h.tokens))
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ts := httptest.NewServer(server)
	t.Cleanup(ts.Close)

	do := func(t *testing.T, method, path, token string, body any) (int, []byte) {
		t.Helper()
		var payload []byte
		if body != nil {
			var err error
			if payload, err = json.Marshal(body); err != nil {
				t.Fatalf("marshal: %v", err)
			}
		}
		req, err := http.NewRequest(method, ts.URL+path, bytes.NewReader(payload))
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		out, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		return resp.StatusCode, out
	}

	// noteOf decodes the note of a bookmark response as raw JSON, so that "null"
	// and an absent key stay distinguishable. present is false when the key is
	// missing.
	noteOf := func(t *testing.T, body []byte) (raw string, present bool) {
		t.Helper()
		var decoded map[string]json.RawMessage
		if err := json.Unmarshal(body, &decoded); err != nil {
			t.Fatalf("unmarshal %s: %v", body, err)
		}
		v, ok := decoded["note"]
		return string(v), ok
	}

	t.Run("POST stores the note and every owner response returns it", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		token := tagsBearerToken(t, h, f.newUser(t))
		memo := "why: read\nlater\twith a tab"

		status, out := do(t, http.MethodPost, "/bookmarks", token, map[string]any{"url": f.url("n1"), "note": "  " + memo + "\n"})
		if status != http.StatusCreated {
			t.Fatalf("POST status = %d, want %d (body: %s)", status, http.StatusCreated, out)
		}
		want, _ := json.Marshal(memo)
		if raw, _ := noteOf(t, out); raw != string(want) {
			t.Errorf("POST note = %s, want %s", raw, want)
		}
		var created api.Bookmark
		if err := json.Unmarshal(out, &created); err != nil {
			t.Fatalf("unmarshal %s: %v", out, err)
		}

		status, out = do(t, http.MethodGet, "/bookmarks/"+created.ID.String(), token, nil)
		if status != http.StatusOK {
			t.Fatalf("GET status = %d, want %d (body: %s)", status, http.StatusOK, out)
		}
		if raw, _ := noteOf(t, out); raw != string(want) {
			t.Errorf("GET note = %s, want %s", raw, want)
		}

		status, out = do(t, http.MethodGet, "/bookmarks", token, nil)
		if status != http.StatusOK {
			t.Fatalf("list status = %d, want %d (body: %s)", status, http.StatusOK, out)
		}
		var list api.BookmarkList
		if err := json.Unmarshal(out, &list); err != nil {
			t.Fatalf("unmarshal %s: %v", out, err)
		}
		if len(list.Items) != 1 || list.Items[0].Note.Or("") != memo {
			t.Errorf("list items = %+v, want one with note %q", list.Items, memo)
		}
	})

	t.Run("POST without a note, with null, and with a blank note returns null", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		token := tagsBearerToken(t, h, f.newUser(t))
		for name, body := range map[string]map[string]any{
			"omitted": {"url": f.url("omitted")},
			"null":    {"url": f.url("null"), "note": nil},
			"blank":   {"url": f.url("blank"), "note": " \n\t "},
		} {
			t.Run(name, func(t *testing.T) {
				status, out := do(t, http.MethodPost, "/bookmarks", token, body)
				if status != http.StatusCreated {
					t.Fatalf("status = %d, want %d (body: %s)", status, http.StatusCreated, out)
				}
				if raw, present := noteOf(t, out); !present || raw != "null" {
					t.Errorf("note = %s (present: %v), want null (body: %s)", raw, present, out)
				}
			})
		}
	})

	t.Run("PUT replaces and clears the note", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		token := tagsBearerToken(t, h, f.newUser(t))
		u := f.url("put")
		status, out := do(t, http.MethodPost, "/bookmarks", token, map[string]any{"url": u, "note": "first"})
		if status != http.StatusCreated {
			t.Fatalf("POST status = %d, want %d (body: %s)", status, http.StatusCreated, out)
		}
		var created api.Bookmark
		if err := json.Unmarshal(out, &created); err != nil {
			t.Fatalf("unmarshal %s: %v", out, err)
		}
		path := "/bookmarks/" + created.ID.String()

		status, out = do(t, http.MethodPut, path, token, map[string]any{"url": u, "note": " second "})
		if status != http.StatusOK {
			t.Fatalf("PUT status = %d, want %d (body: %s)", status, http.StatusOK, out)
		}
		if raw, _ := noteOf(t, out); raw != `"second"` {
			t.Errorf("PUT note = %s, want \"second\"", raw)
		}
		// The stored value is what a later GET returns, not just the response.
		_, out = do(t, http.MethodGet, path, token, nil)
		if raw, _ := noteOf(t, out); raw != `"second"` {
			t.Errorf("GET note after PUT = %s, want \"second\"", raw)
		}

		for name, body := range map[string]map[string]any{
			"omitted": {"url": u},
			"null":    {"url": u, "note": nil},
		} {
			do(t, http.MethodPut, path, token, map[string]any{"url": u, "note": "again"})
			status, out = do(t, http.MethodPut, path, token, body)
			if status != http.StatusOK {
				t.Fatalf("%s: PUT status = %d, want %d (body: %s)", name, status, http.StatusOK, out)
			}
			if raw, present := noteOf(t, out); !present || raw != "null" {
				t.Errorf("%s: PUT note = %s (present: %v), want null", name, raw, present)
			}
			_, out = do(t, http.MethodGet, path, token, nil)
			if raw, _ := noteOf(t, out); raw != "null" {
				t.Errorf("%s: GET note after PUT = %s, want null", name, raw)
			}
		}
	})

	t.Run("the note limit is 2000 characters and is enforced over HTTP", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		token := tagsBearerToken(t, h, f.newUser(t))
		u := f.url("limit")
		atLimit, overLimit := strings.Repeat("あ", 2000), strings.Repeat("あ", 2001)

		if status, out := do(t, http.MethodPost, "/bookmarks", token, map[string]any{"url": f.url("over"), "note": overLimit}); status != http.StatusBadRequest {
			t.Errorf("POST 2001 characters: status = %d, want %d (body: %s)", status, http.StatusBadRequest, out)
		}
		status, out := do(t, http.MethodPost, "/bookmarks", token, map[string]any{"url": u, "note": atLimit})
		if status != http.StatusCreated {
			t.Fatalf("POST 2000 characters: status = %d, want %d (body: %s)", status, http.StatusCreated, out)
		}
		var created api.Bookmark
		if err := json.Unmarshal(out, &created); err != nil {
			t.Fatalf("unmarshal %s: %v", out, err)
		}
		path := "/bookmarks/" + created.ID.String()
		if status, out := do(t, http.MethodPut, path, token, map[string]any{"url": u, "note": atLimit}); status != http.StatusOK {
			t.Errorf("PUT 2000 characters: status = %d, want %d (body: %s)", status, http.StatusOK, out)
		}
		if status, out := do(t, http.MethodPut, path, token, map[string]any{"url": u, "note": overLimit}); status != http.StatusBadRequest {
			t.Errorf("PUT 2001 characters: status = %d, want %d (body: %s)", status, http.StatusBadRequest, out)
		}
	})

	t.Run("control characters respond 400 on POST and PUT", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		token := tagsBearerToken(t, h, f.newUser(t))
		u := f.url("ctl")
		status, out := do(t, http.MethodPost, "/bookmarks", token, map[string]any{"url": u})
		if status != http.StatusCreated {
			t.Fatalf("POST status = %d, want %d (body: %s)", status, http.StatusCreated, out)
		}
		var created api.Bookmark
		if err := json.Unmarshal(out, &created); err != nil {
			t.Fatalf("unmarshal %s: %v", out, err)
		}
		path := "/bookmarks/" + created.ID.String()

		for name, note := range map[string]string{"NUL": "a\x00b", "ESC": "a\x1bb"} {
			if status, out := do(t, http.MethodPost, "/bookmarks", token, map[string]any{"url": f.url("ctl-" + name), "note": note}); status != http.StatusBadRequest {
				t.Errorf("POST %s: status = %d, want %d (body: %s)", name, status, http.StatusBadRequest, out)
			}
			if status, out := do(t, http.MethodPut, path, token, map[string]any{"url": u, "note": note}); status != http.StatusBadRequest {
				t.Errorf("PUT %s: status = %d, want %d (body: %s)", name, status, http.StatusBadRequest, out)
			}
		}
	})

	t.Run("the public list never returns the note, even for a public bookmark", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		owner := f.newUser(t)
		token := tagsBearerToken(t, h, owner)
		secret := "a private reason " + f.prefix
		status, out := do(t, http.MethodPost, "/bookmarks", token, map[string]any{"url": f.url("pub"), "note": secret, "isPublic": true})
		if status != http.StatusCreated {
			t.Fatalf("POST status = %d, want %d (body: %s)", status, http.StatusCreated, out)
		}

		status, out = do(t, http.MethodGet, "/bookmarks/@"+url.PathEscape(usernameOf(t, h, owner)), "", nil)
		if status != http.StatusOK {
			t.Fatalf("public list status = %d, want %d (body: %s)", status, http.StatusOK, out)
		}
		var list struct {
			Items []map[string]json.RawMessage `json:"items"`
		}
		if err := json.Unmarshal(out, &list); err != nil {
			t.Fatalf("unmarshal %s: %v", out, err)
		}
		if len(list.Items) != 1 {
			t.Fatalf("items = %d, want 1 (body: %s)", len(list.Items), out)
		}
		if _, ok := list.Items[0]["note"]; ok {
			t.Errorf("public item has a note key (body: %s)", out)
		}
		if strings.Contains(string(out), secret) {
			t.Errorf("public response leaks the note: %s", out)
		}
	})
}
