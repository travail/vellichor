package auth

import (
	"context"
	"errors"
	"net/http"
	"sync"
)

const (
	// AccessCookieName is the HttpOnly cookie carrying the short-lived JWT access token.
	AccessCookieName = "vellichor_access"
	// RefreshCookieName is the HttpOnly cookie carrying the opaque DB-backed refresh token.
	RefreshCookieName = "vellichor_refresh"
	// OAuthStateCookieName is the short-lived HttpOnly cookie binding a Google
	// OAuth flow to the browser that started it.
	OAuthStateCookieName = "vellichor_oauth_state"

	// AccessCookiePath limits the access cookie to API endpoints.
	AccessCookiePath = "/api"
	// RefreshCookiePath limits the refresh cookie to /api/auth/ endpoints.
	RefreshCookiePath = "/api/auth"
	// OAuthStateCookiePath limits the OAuth state cookie to /api endpoints so
	// both sign-in (/api/auth/google/callback) and account linking
	// (/api/users/me/google/link) receive it.
	OAuthStateCookiePath = "/api"
)

// ErrNoCookieJar is returned by SetCookie when the request context does not
// carry a CookieJar (for example if WithCookieJar middleware was not wired).
var ErrNoCookieJar = errors.New("auth: no cookie jar in context")

type cookieJarContextKey struct{}
type requestCookiesContextKey struct{}

// CookieJar collects cookies to emit before the HTTP response headers are written.
type CookieJar struct {
	mu      sync.Mutex
	cookies []*http.Cookie
}

// Add appends cookie to the jar.
func (j *CookieJar) Add(cookie *http.Cookie) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.cookies = append(j.cookies, cookie)
}

// Cookies returns a copy of all cookies added to the jar so far.
func (j *CookieJar) Cookies() []*http.Cookie {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := make([]*http.Cookie, len(j.cookies))
	copy(out, j.cookies)
	return out
}

// WithCookieJarContext attaches a fresh CookieJar to ctx and returns both.
// Intended primarily for unit tests that invoke handlers without HTTP middleware.
func WithCookieJarContext(ctx context.Context) (context.Context, *CookieJar) {
	jar := &CookieJar{}
	return context.WithValue(ctx, cookieJarContextKey{}, jar), jar
}

// WithRequestCookieContext attaches an incoming cookie value map to ctx.
// Intended primarily for unit tests that invoke handlers without HTTP middleware.
func WithRequestCookieContext(ctx context.Context, cookies map[string]string) context.Context {
	copied := make(map[string]string, len(cookies))
	for k, v := range cookies {
		copied[k] = v
	}
	return context.WithValue(ctx, requestCookiesContextKey{}, copied)
}

// SetCookie queues cookie to be written as a Set-Cookie header.
// It returns ErrNoCookieJar when ctx does not contain a CookieJar.
func SetCookie(ctx context.Context, cookie *http.Cookie) error {
	jar, ok := ctx.Value(cookieJarContextKey{}).(*CookieJar)
	if !ok || jar == nil {
		return ErrNoCookieJar
	}
	jar.Add(cookie)
	return nil
}

// RequestCookie returns the value of the named cookie from the incoming request
// stored in ctx, if present.
func RequestCookie(ctx context.Context, name string) (string, bool) {
	cookies, ok := ctx.Value(requestCookiesContextKey{}).(map[string]string)
	if !ok {
		return "", false
	}
	v, exists := cookies[name]
	return v, exists
}

// CookieJarMiddleware installs a CookieJar and incoming request cookies into
// each request's context and flushes queued Set-Cookie headers before the
// response status or body is written.
func CookieJarMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, jar := WithCookieJarContext(r.Context())
		if reqCookies := r.Cookies(); len(reqCookies) > 0 {
			m := make(map[string]string, len(reqCookies))
			for _, c := range reqCookies {
				m[c.Name] = c.Value
			}
			ctx = context.WithValue(ctx, requestCookiesContextKey{}, m)
		}
		rw := &cookieResponseWriter{ResponseWriter: w, jar: jar}
		next.ServeHTTP(rw, r.WithContext(ctx))
	})
}

type cookieResponseWriter struct {
	http.ResponseWriter
	jar     *CookieJar
	flushed bool
}

func (w *cookieResponseWriter) flushCookies() {
	if w.flushed {
		return
	}
	w.flushed = true
	for _, c := range w.jar.Cookies() {
		http.SetCookie(w.ResponseWriter, c)
	}
}

func (w *cookieResponseWriter) WriteHeader(code int) {
	w.flushCookies()
	w.ResponseWriter.WriteHeader(code)
}

func (w *cookieResponseWriter) Write(p []byte) (int, error) {
	w.flushCookies()
	return w.ResponseWriter.Write(p)
}

func (w *cookieResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}
