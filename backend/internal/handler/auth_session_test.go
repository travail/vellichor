package handler

import (
	"context"
	"net/http"
	"testing"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
)

func TestRefreshSessionRotationAndReuseDetection(t *testing.T) {
	h := newTestHandler(t)
	ctx := context.Background()
	email := uniqueEmail()
	user := seedPasswordUser(t, h, email, "correct-password")

	// Sign in to obtain initial cookies.
	signInCtx, signInJar := auth.WithCookieJarContext(ctx)
	res, err := h.SignIn(signInCtx, &api.SignInInput{Email: email, Password: "correct-password"})
	if err != nil {
		t.Fatalf("SignIn: %v", err)
	}
	if _, ok := res.(*api.User); !ok {
		t.Fatalf("SignIn result = %T, want *api.User", res)
	}
	refresh1, ok := cookieValueByName(signInJar, auth.RefreshCookieName)
	if !ok || refresh1 == "" {
		t.Fatalf("missing %s cookie after sign-in", auth.RefreshCookieName)
	}

	// First refresh rotates refresh1 -> refresh2.
	r1Ctx, r1Jar := auth.WithCookieJarContext(auth.WithRequestCookieContext(ctx, map[string]string{
		auth.RefreshCookieName: refresh1,
	}))
	r1Res, err := h.RefreshSession(r1Ctx)
	if err != nil {
		t.Fatalf("RefreshSession(1): %v", err)
	}
	gotUser, ok := r1Res.(*api.User)
	if !ok || gotUser.ID != user.ID {
		t.Fatalf("RefreshSession(1) = %#v, want user %s", r1Res, user.ID)
	}
	refresh2, ok := cookieValueByName(r1Jar, auth.RefreshCookieName)
	if !ok || refresh2 == "" || refresh2 == refresh1 {
		t.Fatalf("expected rotated refresh token, got %q", refresh2)
	}

	// Reusing consumed refresh1 must return 401 and revoke the family.
	reuseCtx, reuseJar := auth.WithCookieJarContext(auth.WithRequestCookieContext(ctx, map[string]string{
		auth.RefreshCookieName: refresh1,
	}))
	reuseRes, err := h.RefreshSession(reuseCtx)
	if err != nil {
		t.Fatalf("RefreshSession(reuse): %v", err)
	}
	reuseGot, ok := reuseRes.(*api.RefreshSessionUnauthorized)
	if !ok {
		t.Fatalf("RefreshSession(reuse) = %T, want *api.RefreshSessionUnauthorized", reuseRes)
	}
	if !reuseGot.Code.Set || reuseGot.Code.Value != errCodeUnauthorized {
		t.Errorf("RefreshSession(reuse) code = %+v, want %q", reuseGot.Code, errCodeUnauthorized)
	}
	if len(reuseJar.Cookies()) != 2 {
		t.Fatalf("expected cleared cookies on reuse, got %d", len(reuseJar.Cookies()))
	}

	// refresh2 belongs to the revoked family and must now fail with 401.
	r2Ctx, _ := auth.WithCookieJarContext(auth.WithRequestCookieContext(ctx, map[string]string{
		auth.RefreshCookieName: refresh2,
	}))
	r2Res, err := h.RefreshSession(r2Ctx)
	if err != nil {
		t.Fatalf("RefreshSession(2): %v", err)
	}
	if _, ok := r2Res.(*api.RefreshSessionUnauthorized); !ok {
		t.Fatalf("RefreshSession(2) after family revoke = %T, want *api.RefreshSessionUnauthorized", r2Res)
	}
}

func TestLogoutRevokesSessionAndClearsCookies(t *testing.T) {
	h := newTestHandler(t)
	ctx := context.Background()
	email := uniqueEmail()
	user := seedPasswordUser(t, h, email, "correct-password")

	signInCtx, signInJar := auth.WithCookieJarContext(ctx)
	if _, err := h.SignIn(signInCtx, &api.SignInInput{Email: email, Password: "correct-password"}); err != nil {
		t.Fatalf("SignIn: %v", err)
	}
	access, _ := cookieValueByName(signInJar, auth.AccessCookieName)
	refresh, _ := cookieValueByName(signInJar, auth.RefreshCookieName)

	sec := auth.NewSecurityHandler(h.tokens, auth.WithTokenVersionChecker(h.store))
	if _, err := sec.HandleCookieAuth(ctx, api.GetMeOperation, api.CookieAuth{APIKey: access}); err != nil {
		t.Fatalf("HandleCookieAuth before logout: %v", err)
	}

	logoutCtx, logoutJar := auth.WithCookieJarContext(auth.WithRequestCookieContext(ctx, map[string]string{
		auth.RefreshCookieName: refresh,
	}))
	logoutRes, err := h.Logout(logoutCtx)
	if err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if _, ok := logoutRes.(*api.LogoutNoContent); !ok {
		t.Fatalf("Logout result = %T, want *api.LogoutNoContent", logoutRes)
	}

	reloaded, err := h.queries.GetUserByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetUserByID after logout: %v", err)
	}
	if reloaded.TokenVersion != user.TokenVersion+1 {
		t.Errorf("token_version after logout = %d, want %d", reloaded.TokenVersion, user.TokenVersion+1)
	}
	if _, err := sec.HandleCookieAuth(ctx, api.GetMeOperation, api.CookieAuth{APIKey: access}); err == nil {
		t.Error("HandleCookieAuth with pre-logout access JWT succeeded, want error")
	}
	if len(logoutJar.Cookies()) != 2 {
		t.Fatalf("expected 2 cleared cookies on logout, got %d", len(logoutJar.Cookies()))
	}
	for _, c := range logoutJar.Cookies() {
		if c.MaxAge != -1 {
			t.Errorf("cookie %s MaxAge = %d, want -1", c.Name, c.MaxAge)
		}
		if !c.HttpOnly {
			t.Errorf("cookie %s HttpOnly = false, want true", c.Name)
		}
		if c.SameSite != http.SameSiteLaxMode {
			t.Errorf("cookie %s SameSite = %v, want Lax", c.Name, c.SameSite)
		}
		if c.Secure != h.sessionCfg.Secure {
			t.Errorf("cookie %s Secure = %v, want %v", c.Name, c.Secure, h.sessionCfg.Secure)
		}
		wantPath := auth.AccessCookiePath
		if c.Name == auth.RefreshCookieName {
			wantPath = auth.RefreshCookiePath
		}
		if c.Path != wantPath {
			t.Errorf("cookie %s Path = %q, want %q", c.Name, c.Path, wantPath)
		}
	}

	// Refresh after logout must return 401.
	refreshCtx, _ := auth.WithCookieJarContext(auth.WithRequestCookieContext(ctx, map[string]string{
		auth.RefreshCookieName: refresh,
	}))
	refreshRes, err := h.RefreshSession(refreshCtx)
	if err != nil {
		t.Fatalf("RefreshSession after logout: %v", err)
	}
	if _, ok := refreshRes.(*api.RefreshSessionUnauthorized); !ok {
		t.Fatalf("RefreshSession after logout = %T, want *api.RefreshSessionUnauthorized", refreshRes)
	}
}
