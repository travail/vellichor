// Package pagemeta fetches the title, description and favicon URL of a web
// page, so a bookmark can show what the page is instead of only its URL.
//
// The fetched URL is entered by users, so the fetcher is hardened against
// server-side request forgery: every connection is checked after name
// resolution (see guard.go), redirects are limited and re-validated, and the
// time, the response size and the number of concurrent fetches are bounded.
package pagemeta

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"net/url"
	"time"
)

const (
	// requestTimeout bounds one whole fetch, including connecting, redirects and
	// reading the body.
	requestTimeout = 5 * time.Second
	dialTimeout    = 3 * time.Second
	tlsTimeout     = 3 * time.Second
	// maxBodyBytes is how much of a response body is read. The metadata is in
	// the head, so a truncated body is still parsed.
	maxBodyBytes = 512 << 10
	// maxHeaderBytes bounds the response headers (net/http defaults to 1 MiB).
	maxHeaderBytes = 64 << 10
	// maxRedirects is how many redirects are followed.
	maxRedirects = 3
	// maxConcurrent bounds the fetches in flight. A fetch over the limit fails
	// at once instead of queueing, so a slow target cannot pile up goroutines
	// and connections.
	maxConcurrent = 8

	userAgent = "vellichor-bot/1.0"
)

// Errors returned by Fetch. None of them, and no error returned by Fetch,
// contains the fetched URL: callers log the errors, and URLs may carry
// secrets in their query strings.
var (
	// ErrPermanent marks a failure that will not succeed on retry (such as
	// 4xx other than 408/429, non-HTML responses, or unsupported URLs and
	// content encodings).
	ErrPermanent = errors.New("permanent fetch failure")

	errBusy            = errors.New("too many concurrent fetches")
	errUnsupportedURL  = errors.New("url must be an absolute http or https URL without credentials")
	errContentType     = errors.New("response is not HTML")
	errContentEncoding = errors.New("response has an unsupported content encoding")
)

// Meta is the metadata extracted from a page. An empty field means it was not
// found.
type Meta struct {
	Title       string
	Description string
	FaviconURL  string
}

// Fetcher fetches the metadata of a page. Implementations must be safe for
// concurrent use, must not modify pageURL, and must not include the URL in the
// errors they return.
type Fetcher interface {
	Fetch(ctx context.Context, pageURL *url.URL) (Meta, error)
}

// HTTPFetcher is the Fetcher that downloads the page over HTTP(S).
type HTTPFetcher struct {
	client *http.Client
	slots  chan struct{}
}

var _ Fetcher = (*HTTPFetcher)(nil)

// NewHTTPFetcher returns a Fetcher that only connects to public addresses.
func NewHTTPFetcher() *HTTPFetcher {
	return newHTTPFetcher(defaultCheck)
}

// newHTTPFetcher is the only place the client is assembled. Tests pass their
// own check (the test servers listen on loopback, which defaultCheck rejects)
// and so exercise the same Transport, redirect policy and limits as
// production.
func newHTTPFetcher(check func(netip.AddrPort) error) *HTTPFetcher {
	return &HTTPFetcher{
		client: &http.Client{
			Timeout: requestTimeout,
			Transport: &http.Transport{
				// A proxy taken from the environment would be the connection
				// target instead of the page, which would defeat the check.
				Proxy:                  nil,
				DialContext:            newDialer(check).DialContext,
				ForceAttemptHTTP2:      true,
				TLSHandshakeTimeout:    tlsTimeout,
				MaxResponseHeaderBytes: maxHeaderBytes,
				// Without compression there is nothing to expand, so the body limit
				// counts bytes as the server sent them.
				DisableCompression: true,
				// Targets are arbitrary hosts, so idle connections would only
				// accumulate.
				DisableKeepAlives: true,
			},
			CheckRedirect: checkRedirect,
		},
		slots: make(chan struct{}, maxConcurrent),
	}
}

// checkRedirect applies the redirect policy. The target address is checked by
// the dialer; this handles what the dialer cannot see.
func checkRedirect(req *http.Request, via []*http.Request) error {
	if !fetchable(req.URL) {
		return fmt.Errorf("%w: %w", ErrPermanent, errUnsupportedURL)
	}
	// The client sets Referer to the previous URL, query string included,
	// before calling this function. It would hand that URL to the next host.
	req.Header.Del("Referer")
	if len(via) > maxRedirects {
		// Returns the last response (a 3xx), which Fetch reports as a failure.
		return http.ErrUseLastResponse
	}
	return nil
}

// fetchable reports whether u is an absolute http(s) URL without credentials.
func fetchable(u *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil
}

// Fetch downloads pageURL and extracts its metadata. The returned error never
// contains the URL.
func (f *HTTPFetcher) Fetch(ctx context.Context, pageURL *url.URL) (Meta, error) {
	select {
	case f.slots <- struct{}{}:
		defer func() { <-f.slots }()
	default:
		return Meta{}, errBusy
	}

	// Work on a copy: pageURL belongs to the caller. Credentials are dropped,
	// not sent, and a fragment is never part of a request.
	u := *pageURL
	u.User = nil
	u.Fragment = ""
	u.RawFragment = ""
	if !fetchable(&u) {
		return Meta{}, fmt.Errorf("%w: %w", ErrPermanent, errUnsupportedURL)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Meta{}, fmt.Errorf("%w: %w", ErrPermanent, errUnsupportedURL)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html, application/xhtml+xml")

	resp, err := f.client.Do(req)
	if err != nil {
		return Meta{}, stripURL(err)
	}
	// Closing is needed on every path, including the last response of a
	// redirect chain that CheckRedirect stopped.
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		if resp.StatusCode >= 400 && resp.StatusCode <= 499 &&
			resp.StatusCode != http.StatusRequestTimeout &&
			resp.StatusCode != http.StatusTooManyRequests {
			return Meta{}, fmt.Errorf("%w: unexpected status %d", ErrPermanent, resp.StatusCode)
		}
		return Meta{}, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	if enc := resp.Header.Get("Content-Encoding"); enc != "" && enc != "identity" {
		// Compression was not requested; reading such a body as HTML would store
		// garbage.
		return Meta{}, fmt.Errorf("%w: %w", ErrPermanent, errContentEncoding)
	}
	mediaType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || (mediaType != "text/html" && mediaType != "application/xhtml+xml") {
		return Meta{}, fmt.Errorf("%w: %w", ErrPermanent, errContentType)
	}

	meta, err := parse(io.LimitReader(resp.Body, maxBodyBytes), resp.Header.Get("Content-Type"), resp.Request.URL)
	if err != nil {
		return Meta{}, stripURL(err)
	}
	return meta, nil
}

// stripURL replaces the *url.Error that net/http wraps every client error in
// with the error inside it. Its Error() string contains the whole URL,
// including the query string.
func stripURL(err error) error {
	if ue, ok := errors.AsType[*url.Error](err); ok {
		return fmt.Errorf("fetch: %w", ue.Err)
	}
	return fmt.Errorf("fetch: %w", err)
}
