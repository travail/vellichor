package handler

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
)

func buildImportMultipart(t *testing.T, filename string, content []byte, format, onDuplicate string) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := fw.Write(content); err != nil {
		t.Fatalf("Write file: %v", err)
	}
	if format != "" {
		_ = mw.WriteField("format", format)
	}
	if onDuplicate != "" {
		_ = mw.WriteField("onDuplicate", onDuplicate)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("Close multipart: %v", err)
	}
	return &buf, mw.FormDataContentType()
}

func TestImportBookmarksHTTP(t *testing.T) {
	h := newTestHandler(t)
	server, err := api.NewServer(h, auth.NewSecurityHandler(h.tokens))
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ts := httptest.NewServer(server)
	t.Cleanup(ts.Close)

	t.Run("responds 401 without authentication", func(t *testing.T) {
		body, ct := buildImportMultipart(t, "bookmarks.html", []byte(`<DL></DL>`), "", "")
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/bookmarks/import", body)
		req.Header.Set("Content-Type", ct)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST /bookmarks/import: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", resp.StatusCode)
		}
	})

	t.Run("imports HTML bookmarks and handles skip and merge for duplicates", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		token := tagsBearerToken(t, h, user)

		url1 := f.url("html1")
		htmlContent := `<DL><DT><H3>Imported</H3><DL><DT><A HREF="` + url1 + `">Custom From HTML</A><DD>Desc 1</DL></DL>`
		body, ct := buildImportMultipart(t, "bookmarks.html", []byte(htmlContent), "auto", "skip")
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/bookmarks/import", body)
		req.Header.Set("Content-Type", ct)
		req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: token})
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST /bookmarks/import: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			raw, _ := io.ReadAll(resp.Body)
			t.Fatalf("status = %d, want 200: %s", resp.StatusCode, raw)
		}
		var result api.BookmarkImportResult
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			t.Fatalf("decode result: %v", err)
		}
		if result.Created != 1 || result.Skipped != 0 || result.Failed != 0 {
			t.Fatalf("unexpected import result: %+v", result)
		}

		// Re-import with skip -> skipped=1
		body2, ct2 := buildImportMultipart(t, "bookmarks.html", []byte(htmlContent), "html", "skip")
		req2, _ := http.NewRequest(http.MethodPost, ts.URL+"/bookmarks/import", body2)
		req2.Header.Set("Content-Type", ct2)
		req2.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: token})
		resp2, err := http.DefaultClient.Do(req2)
		if err != nil {
			t.Fatalf("POST /bookmarks/import (skip): %v", err)
		}
		defer func() { _ = resp2.Body.Close() }()
		var result2 api.BookmarkImportResult
		_ = json.NewDecoder(resp2.Body).Decode(&result2)
		if result2.Skipped != 1 || result2.Created != 0 {
			t.Fatalf("expected skipped=1, got %+v", result2)
		}

		// Re-import with merge -> merged=1
		htmlMerge := `<DL><DT><H3>SecondTag</H3><DL><DT><A HREF="` + url1 + `">Custom From HTML</A></DL></DL>`
		body3, ct3 := buildImportMultipart(t, "bookmarks.html", []byte(htmlMerge), "html", "merge")
		req3, _ := http.NewRequest(http.MethodPost, ts.URL+"/bookmarks/import", body3)
		req3.Header.Set("Content-Type", ct3)
		req3.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: token})
		resp3, err := http.DefaultClient.Do(req3)
		if err != nil {
			t.Fatalf("POST /bookmarks/import (merge): %v", err)
		}
		defer func() { _ = resp3.Body.Close() }()
		var result3 api.BookmarkImportResult
		_ = json.NewDecoder(resp3.Body).Decode(&result3)
		if result3.Merged != 1 || result3.Created != 0 {
			t.Fatalf("expected merged=1, got %+v", result3)
		}
	})

	t.Run("round-trips user-editable fields via JSON export and import", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		srcUser := f.newUser(t)
		dstUser := f.newUser(t)

		in := bookmarkInput(t, f.url("rt1"), f.tag("go"), f.tag("backup"))
		in.Rate = api.NewOptNilInt(5)
		in.Note = api.NewOptNilString("backup note")
		in.CustomTitle = api.NewOptNilString("backup title")
		in.CustomDescription = api.NewOptNilString("backup desc")
		in.IsPublic = api.NewOptBool(true)
		createAs(t, h, srcUser, in)

		exportReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/bookmarks/export?format=json", nil)
		exportReq.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: tagsBearerToken(t, h, srcUser)})
		exportResp, err := http.DefaultClient.Do(exportReq)
		if err != nil {
			t.Fatalf("GET export json: %v", err)
		}
		exportedBytes, _ := io.ReadAll(exportResp.Body)
		_ = exportResp.Body.Close()

		body, ct := buildImportMultipart(t, "backup.json", exportedBytes, "auto", "skip")
		importReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/bookmarks/import", body)
		importReq.Header.Set("Content-Type", ct)
		importReq.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: tagsBearerToken(t, h, dstUser)})
		importResp, err := http.DefaultClient.Do(importReq)
		if err != nil {
			t.Fatalf("POST import json: %v", err)
		}
		defer func() { _ = importResp.Body.Close() }()
		if importResp.StatusCode != http.StatusOK {
			raw, _ := io.ReadAll(importResp.Body)
			t.Fatalf("status = %d, want 200: %s", importResp.StatusCode, raw)
		}

		var imported api.BookmarkImportResult
		if err := json.NewDecoder(importResp.Body).Decode(&imported); err != nil {
			t.Fatalf("decode import result: %v", err)
		}
		if imported.Created != 1 || imported.Failed != 0 {
			t.Fatalf("unexpected imported result: %+v", imported)
		}

		dstCtx := bookmarksAuthedContext(t, h, dstUser)
		listRes, err := h.ListBookmarks(dstCtx, api.ListBookmarksParams{})
		if err != nil {
			t.Fatalf("ListBookmarks: %v", err)
		}
		list, ok := listRes.(*api.BookmarkList)
		if !ok || len(list.Items) != 1 {
			t.Fatalf("unexpected dst bookmark list: %#v", listRes)
		}
		got := list.Items[0]
		if got.Rate.Value != 5 || got.Note.Value != "backup note" || got.CustomTitle.Value != "backup title" || got.CustomDescription.Value != "backup desc" || !got.IsPublic {
			t.Errorf("round-tripped bookmark mismatch: %+v", got)
		}
		if len(got.Tags) != 2 {
			t.Errorf("round-tripped tags = %+v, want 2 tags", got.Tags)
		}
	})

	t.Run("responds 413 when uploaded file exceeds 10 MiB", func(t *testing.T) {
		f := newBookmarksFixture(t, h)
		user := f.newUser(t)
		oversized := bytes.Repeat([]byte("a"), MaxImportFileBytes+1)
		body, ct := buildImportMultipart(t, "big.html", oversized, "html", "skip")
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/bookmarks/import", body)
		req.Header.Set("Content-Type", ct)
		req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: tagsBearerToken(t, h, user)})
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST /bookmarks/import (oversized): %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Errorf("status = %d, want 413", resp.StatusCode)
		}
	})
}
