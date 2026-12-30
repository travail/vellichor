package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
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
