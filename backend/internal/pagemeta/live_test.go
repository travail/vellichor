package pagemeta

import (
	"context"
	"os"
	"testing"
)

// TestFetchLiveSites fetches a few real pages with the production fetcher and
// logs what it extracted. It needs the network, so it only runs when
// PAGEMETA_LIVE=1:
//
//	PAGEMETA_LIVE=1 go test ./internal/pagemeta -run TestFetchLiveSites -v
//
// The sites change over time, so the test asserts nothing about their content;
// it only fails when the fetch itself fails, and the log is for a human to
// read.
func TestFetchLiveSites(t *testing.T) {
	if os.Getenv("PAGEMETA_LIVE") != "1" {
		t.Skip("set PAGEMETA_LIVE=1 to fetch real sites")
	}
	for _, raw := range []string{
		"https://example.com/",
		"https://go.dev/",
		"https://github.com/golang/go",
		"https://ja.wikipedia.org/wiki/Go_(%E3%83%97%E3%83%AD%E3%82%B0%E3%83%A9%E3%83%9F%E3%83%B3%E3%82%B0%E8%A8%80%E8%AA%9E)",
		"https://www.aozora.gr.jp/",
		"http://example.com/",
	} {
		t.Run(raw, func(t *testing.T) {
			meta, err := NewHTTPFetcher().Fetch(context.Background(), mustParseURL(t, raw))
			if err != nil {
				t.Fatalf("Fetch: %v", err)
			}
			t.Logf("title=%q description=%q favicon=%q", meta.Title, meta.Description, meta.FaviconURL)
		})
	}
}
