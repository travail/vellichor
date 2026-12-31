package pagemeta

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const secret = "SECRET"

// allowAll lets the fetcher connect to the loopback test servers. Everything
// else about the fetcher is production configuration: newHTTPFetcher is the
// only place it is assembled.
func allowAll(netip.AddrPort) error { return nil }

func newTestFetcher() *HTTPFetcher { return newHTTPFetcher(allowAll) }

const fullPage = `<!doctype html><html><head>
<title>Page title</title>
<meta name="description" content="Page description">
<link rel="icon" href="/favicon.png">
</head><body>hello</body></html>`

func htmlServer(t *testing.T, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func fetch(t *testing.T, f Fetcher, raw string) (Meta, error) {
	t.Helper()
	return f.Fetch(context.Background(), mustParseURL(t, raw))
}

func TestFetchSuccess(t *testing.T) {
	var gotUA, gotAccept, gotEncoding atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA.Store(r.Header.Get("User-Agent"))
		gotAccept.Store(r.Header.Get("Accept"))
		gotEncoding.Store(r.Header.Get("Accept-Encoding"))
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, fullPage)
	}))
	t.Cleanup(srv.Close)

	got, err := fetch(t, newTestFetcher(), srv.URL+"/some/page?x=1#frag")
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	want := Meta{Title: "Page title", Description: "Page description", FaviconURL: srv.URL + "/favicon.png"}
	if got != want {
		t.Errorf("Fetch = %+v, want %+v", got, want)
	}
	if ua := gotUA.Load(); ua != userAgent {
		t.Errorf("User-Agent = %v, want %q", ua, userAgent)
	}
	if enc := gotEncoding.Load(); enc != "" {
		t.Errorf("Accept-Encoding = %q, want none (compression is disabled)", enc)
	}
}

func TestFetchRejectsUnsuccessfulResponses(t *testing.T) {
	tests := []struct {
		name          string
		handler       http.HandlerFunc
		wantPermanent bool
	}{
		{"400", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
		}, true},
		{"403", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		}, true},
		{"404", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprint(w, fullPage)
		}, true},
		{"410", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusGone)
		}, true},
		{"408", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusRequestTimeout)
		}, false},
		{"429", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
		}, false},
		{"500", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}, false},
		{"not HTML", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, fullPage)
		}, true},
		{"no content type", func(w http.ResponseWriter, r *http.Request) {
			w.Header()["Content-Type"] = nil
			_, _ = fmt.Fprint(w, fullPage)
		}, true},
		{"content encoding", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("Content-Encoding", "gzip")
			_, _ = fmt.Fprint(w, "\x1f\x8b not really gzip")
		}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(tt.handler)
			t.Cleanup(srv.Close)
			got, err := fetch(t, newTestFetcher(), srv.URL+"/?token="+secret)
			if err == nil {
				t.Fatalf("Fetch = %+v, want an error", got)
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("error leaks the URL: %v", err)
			}
			if gotPerm := errors.Is(err, ErrPermanent); gotPerm != tt.wantPermanent {
				t.Errorf("errors.Is(err, ErrPermanent) = %v, want %v (err=%v)", gotPerm, tt.wantPermanent, err)
			}
		})
	}
}

func TestFetchBodyLimit(t *testing.T) {
	pad := strings.Repeat("x", maxBodyBytes)
	t.Run("title past the limit is not read", func(t *testing.T) {
		srv := htmlServer(t, "<head><!--"+pad+"--><title>late</title></head>")
		got, err := fetch(t, newTestFetcher(), srv.URL)
		if err != nil {
			t.Fatalf("Fetch: %v", err)
		}
		if got != (Meta{}) {
			t.Errorf("Fetch = %+v, want empty", got)
		}
	})
	t.Run("a truncated body is still parsed", func(t *testing.T) {
		srv := htmlServer(t, "<head><title>early</title></head><body>"+pad+pad)
		got, err := fetch(t, newTestFetcher(), srv.URL)
		if err != nil {
			t.Fatalf("Fetch: %v", err)
		}
		if got.Title != "early" {
			t.Errorf("Title = %q, want early", got.Title)
		}
	})
}

func TestFetchTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err := newTestFetcher().Fetch(ctx, mustParseURL(t, srv.URL+"/?token="+secret))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("error leaks the URL: %v", err)
	}
}

// redirectChain serves /hop/N, which redirects to /hop/N+1 until /hop/last.
// seen records the headers each hop received.
type redirectChain struct {
	srv  *httptest.Server
	mu   sync.Mutex
	seen map[string]http.Header
}

func newRedirectChain(t *testing.T, last int) *redirectChain {
	t.Helper()
	c := &redirectChain{seen: map[string]http.Header{}}
	c.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		c.seen[r.URL.Path] = r.Header.Clone()
		c.mu.Unlock()
		var n int
		if _, err := fmt.Sscanf(r.URL.Path, "/hop/%d", &n); err != nil || n >= last {
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprint(w, fullPage)
			return
		}
		http.Redirect(w, r, fmt.Sprintf("/hop/%d", n+1), http.StatusFound)
	}))
	t.Cleanup(c.srv.Close)
	return c
}

func TestFetchRedirectLimit(t *testing.T) {
	// maxRedirects redirects succeed; one more fails.
	for redirects := 0; redirects <= maxRedirects+1; redirects++ {
		t.Run(fmt.Sprintf("%d redirects", redirects), func(t *testing.T) {
			c := newRedirectChain(t, redirects)
			got, err := fetch(t, newTestFetcher(), c.srv.URL+"/hop/0?token="+secret)
			if redirects <= maxRedirects {
				if err != nil {
					t.Fatalf("Fetch: %v", err)
				}
				if got.Title != "Page title" {
					t.Errorf("Title = %q", got.Title)
				}
				return
			}
			if err == nil {
				t.Fatalf("Fetch = %+v, want an error", got)
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("error leaks the URL: %v", err)
			}
		})
	}
}

func TestFetchDoesNotSendReferer(t *testing.T) {
	c := newRedirectChain(t, 1)
	if _, err := fetch(t, newTestFetcher(), c.srv.URL+"/hop/0?token="+secret); err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for path, h := range c.seen {
		if ref := h.Get("Referer"); ref != "" {
			t.Errorf("%s received Referer %q", path, ref)
		}
	}
	if _, ok := c.seen["/hop/1"]; !ok {
		t.Error("the redirect was not followed")
	}
}

func TestFetchDoesNotSendCredentials(t *testing.T) {
	c := newRedirectChain(t, 1)
	pageURL := mustParseURL(t, c.srv.URL+"/hop/0#frag")
	pageURL.User = url.UserPassword("user", "pass")
	before := pageURL.String()

	if _, err := newTestFetcher().Fetch(context.Background(), pageURL); err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for path, h := range c.seen {
		if auth := h.Get("Authorization"); auth != "" {
			t.Errorf("%s received Authorization %q", path, auth)
		}
	}
	if pageURL.String() != before {
		t.Errorf("Fetch modified its argument: %s, was %s", pageURL, before)
	}
}

func TestFetchRejectsUnsupportedRedirects(t *testing.T) {
	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	t.Cleanup(target.Close)
	targetURL := mustParseURL(t, target.URL)
	targetWithUser := *targetURL
	targetWithUser.User = url.UserPassword("user", "pass")

	for name, location := range map[string]string{
		"ftp scheme":        "ftp://example.com/",
		"file scheme":       "file:///etc/passwd",
		"userinfo in URL":   targetWithUser.String(),
		"javascript scheme": "javascript:alert(1)",
	} {
		t.Run(name, func(t *testing.T) {
			hits.Store(0)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Location", location)
				w.WriteHeader(http.StatusFound)
			}))
			t.Cleanup(srv.Close)
			if got, err := fetch(t, newTestFetcher(), srv.URL); err == nil {
				t.Errorf("Fetch = %+v, want an error", got)
			} else if !errors.Is(err, ErrPermanent) || !errors.Is(err, errUnsupportedURL) {
				t.Errorf("Fetch err = %v, want ErrPermanent wrapping errUnsupportedURL", err)
			}
			if n := hits.Load(); n != 0 {
				t.Errorf("the redirect target received %d requests", n)
			}
		})
	}
}

func TestFetchRejectsUnsupportedURLs(t *testing.T) {
	for _, raw := range []string{"ftp://example.com/", "file:///etc/passwd", "http:///nohost", "/relative"} {
		if got, err := fetch(t, newTestFetcher(), raw); !errors.Is(err, errUnsupportedURL) || !errors.Is(err, ErrPermanent) {
			t.Errorf("Fetch(%q) = %+v, %v; want ErrPermanent wrapping errUnsupportedURL", raw, got, err)
		}
	}
}

// A server that the check allows must not be able to lead the fetcher to an
// address the check rejects, however it gets there.
func TestFetchRevalidatesRedirectTargets(t *testing.T) {
	var forbiddenHits atomic.Int32
	forbidden := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forbiddenHits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		_, _ = fmt.Fprint(w, fullPage)
	}))
	t.Cleanup(forbidden.Close)
	forbiddenPort := mustParseURL(t, forbidden.URL).Port()

	allowed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, forbidden.URL+"/?token="+secret, http.StatusFound)
	}))
	t.Cleanup(allowed.Close)

	f := newHTTPFetcher(func(ap netip.AddrPort) error {
		if fmt.Sprint(ap.Port()) == forbiddenPort {
			return errBlockedAddress
		}
		return nil
	})
	_, err := fetch(t, f, allowed.URL)
	if err == nil {
		t.Fatal("Fetch followed a redirect to a rejected address")
	}
	if !errors.Is(err, errBlockedAddress) {
		t.Errorf("err = %v, want errBlockedAddress", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("error leaks the redirect URL: %v", err)
	}
	if n := forbiddenHits.Load(); n != 0 {
		t.Errorf("the rejected address received %d requests", n)
	}
}

func TestFetchConcurrencyLimit(t *testing.T) {
	arrived := make(chan struct{}, maxConcurrent)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrived <- struct{}{}
		<-release
		w.Header().Set("Content-Type", "text/html")
		_, _ = fmt.Fprint(w, fullPage)
	}))
	t.Cleanup(srv.Close)
	var releaseOnce sync.Once
	releaseAll := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseAll)

	f := newTestFetcher()
	var wg sync.WaitGroup
	errs := make(chan error, maxConcurrent)
	for range maxConcurrent {
		wg.Go(func() {
			_, err := f.Fetch(context.Background(), mustParseURL(t, srv.URL))
			errs <- err
		})
	}
	for range maxConcurrent {
		select {
		case <-arrived:
		case <-time.After(5 * time.Second):
			t.Fatal("the in-flight fetches did not reach the server")
		}
	}

	start := time.Now()
	if _, err := fetch(t, f, srv.URL); !errors.Is(err, errBusy) {
		t.Errorf("fetch over the limit: err = %v, want errBusy", err)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("the fetch over the limit waited %v instead of failing at once", d)
	}

	releaseAll()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("in-flight fetch: %v", err)
		}
	}
	// The slots are free again.
	if _, err := fetch(t, f, srv.URL); err != nil {
		t.Errorf("fetch after the others finished: %v", err)
	}
}

// The default fetcher must refuse loopback, however the address is written,
// and must never reach the server.
func TestDefaultFetcherRejectsLoopback(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		_, _ = fmt.Fprint(w, fullPage)
	}))
	t.Cleanup(srv.Close)
	port := mustParseURL(t, srv.URL).Port()

	// The same fetcher as production, except that the port is replaced by 443
	// before the check. The server listens on a random port, which the port rule
	// alone would reject; this way the address rules are what rejects it.
	portMasked := newHTTPFetcher(func(ap netip.AddrPort) error {
		return defaultCheck(netip.AddrPortFrom(ap.Addr(), 443))
	})

	hosts := []string{
		"127.0.0.1",
		"127.1",
		"2130706433",
		"0x7f000001",
		"[::1]",
		"[::ffff:7f00:1]",
		"[::ffff:127.0.0.1]",
		"localhost",
	}
	for _, host := range hosts {
		for name, f := range map[string]*HTTPFetcher{"default": NewHTTPFetcher(), "port masked": portMasked} {
			t.Run(name+" "+host, func(t *testing.T) {
				got, err := fetch(t, f, "http://"+host+":"+port+"/")
				if err == nil {
					t.Errorf("Fetch = %+v, want an error", got)
				}
			})
		}
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("the loopback server received %d requests", n)
	}
}

func TestDefaultFetcherRejectsDisallowedPort(t *testing.T) {
	// The address is public, so only the port rule can reject it. The check
	// runs before the connection is attempted, so nothing is sent to it.
	if got, err := fetch(t, NewHTTPFetcher(), "http://93.184.216.34:8080/"); err == nil {
		t.Errorf("Fetch = %+v, want an error", got)
	} else if !errors.Is(err, errBlockedAddress) {
		t.Errorf("err = %v, want errBlockedAddress", err)
	}
}
