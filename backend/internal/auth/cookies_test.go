package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSetCookieWithoutJarReturnsError(t *testing.T) {
	err := SetCookie(context.Background(), &http.Cookie{Name: "a", Value: "1"})
	if !errors.Is(err, ErrNoCookieJar) {
		t.Fatalf("SetCookie() error = %v, want ErrNoCookieJar", err)
	}
}

func TestCookieJarMiddlewareEmitsMultipleCookies(t *testing.T) {
	h := CookieJarMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if v, ok := RequestCookie(r.Context(), "incoming"); !ok || v != "yes" {
			t.Errorf("RequestCookie(incoming) = (%q, %v), want (yes, true)", v, ok)
		}
		if err := SetCookie(r.Context(), &http.Cookie{Name: AccessCookieName, Value: "acc", Path: AccessCookiePath, HttpOnly: true}); err != nil {
			t.Fatalf("SetCookie access: %v", err)
		}
		if err := SetCookie(r.Context(), &http.Cookie{Name: RefreshCookieName, Value: "ref", Path: RefreshCookiePath, HttpOnly: true}); err != nil {
			t.Fatalf("SetCookie refresh: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/api/signin", nil)
	req.AddCookie(&http.Cookie{Name: "incoming", Value: "yes"})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	cookies := rec.Result().Cookies()
	if len(cookies) != 2 {
		t.Fatalf("got %d Set-Cookie headers, want 2", len(cookies))
	}
}

func TestOAuthStateCookieAttributes(t *testing.T) {
	cfg := SessionCookieConfig{Secure: true}
	ctx, jar := WithCookieJarContext(context.Background())

	if err := SetOAuthStateCookie(ctx, cfg, "nonce-123", 10*time.Minute); err != nil {
		t.Fatalf("SetOAuthStateCookie: %v", err)
	}
	if err := ClearOAuthStateCookie(ctx, cfg); err != nil {
		t.Fatalf("ClearOAuthStateCookie: %v", err)
	}

	cookies := jar.Cookies()
	if len(cookies) != 2 {
		t.Fatalf("got %d cookies, want 2", len(cookies))
	}
	set, cleared := cookies[0], cookies[1]
	if set.Name != OAuthStateCookieName || set.Value != "nonce-123" || set.Path != OAuthStateCookiePath ||
		!set.HttpOnly || !set.Secure || set.SameSite != http.SameSiteLaxMode || set.MaxAge != 600 {
		t.Errorf("set cookie = %+v, unexpected attributes", set)
	}
	if cleared.Name != OAuthStateCookieName || cleared.Value != "" || cleared.Path != OAuthStateCookiePath ||
		!cleared.HttpOnly || !cleared.Secure || cleared.SameSite != http.SameSiteLaxMode || cleared.MaxAge != -1 {
		t.Errorf("cleared cookie = %+v, unexpected attributes", cleared)
	}
}
