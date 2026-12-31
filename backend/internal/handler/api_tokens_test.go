package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/httpmw"
	"github.com/travail/vellichor/backend/internal/service"
)

func cookieAuthContext(t *testing.T, tokens *auth.TokenService, userID uuid.UUID) context.Context {
	t.Helper()
	tok, err := tokens.Issue(userID, 1)
	if err != nil {
		t.Fatalf("tokens.Issue: %v", err)
	}
	ctx, err := auth.NewSecurityHandler(tokens).HandleCookieAuth(context.Background(), api.ListAPITokensOperation, api.CookieAuth{APIKey: tok})
	if err != nil {
		t.Fatalf("HandleCookieAuth: %v", err)
	}
	return ctx
}

func newTestServerWithAPITokens(t *testing.T, now func() time.Time) (*testHandler, *service.APITokenService, *api.Server) {
	t.Helper()
	h := newTestHandler(t)
	var opts []service.APITokenServiceOption
	if now != nil {
		opts = append(opts, service.WithAPITokenClock(now))
	}
	apiTokenSvc := service.NewAPITokenService(h.store, opts...)
	h.Handler = New(
		service.NewBookmarkService(h.store),
		service.NewAuthService(h.store, h.emailCipher, h.tokens, h.refreshTTL),
		service.NewTagService(h.store),
		WithAPITokenService(apiTokenSvc),
	)
	sec := auth.NewSecurityHandler(
		h.tokens,
		auth.WithTokenVersionChecker(h.store),
		auth.WithAPITokenChecker(apiTokenSvc),
	)
	srv, err := api.NewServer(
		h.Handler,
		sec,
		api.WithErrorHandler(httpmw.NewErrorHandler()),
	)
	if err != nil {
		t.Fatalf("api.NewServer: %v", err)
	}
	return h, apiTokenSvc, srv
}

func TestAPITokensLifecycleAndAuth(t *testing.T) {
	current := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	h, apiTokenSvc, srv := newTestServerWithAPITokens(t, func() time.Time { return current })
	f := newBookmarksFixture(t, h)
	alice := f.newUser(t)
	bob := f.newUser(t)

	aliceCtx := cookieAuthContext(t, h.tokens, alice)
	bobCtx := cookieAuthContext(t, h.tokens, bob)

	// Create a read-only token and a read+write token.
	days := 7
	createdReadRes, err := h.CreateAPIToken(aliceCtx, &api.CreateAPITokenInput{
		Name:          "Read only",
		Scopes:        []api.APITokenScope{api.APITokenScopeBookmarksRead},
		ExpiresInDays: api.NewOptInt(days),
	})
	if err != nil {
		t.Fatalf("CreateAPIToken(read): %v", err)
	}
	createdRead, ok := createdReadRes.(*api.CreateAPITokenResponse)
	if !ok {
		t.Fatalf("CreateAPIToken(read) = %T, want *api.CreateAPITokenResponse", createdReadRes)
	}
	if !strings.HasPrefix(createdRead.Token, service.APITokenPrefix) {
		t.Errorf("token prefix missing: %q", createdRead.Token)
	}
	if createdRead.ApiToken.TokenPrefix != createdRead.Token[:12] {
		t.Errorf("display prefix = %q, want %q", createdRead.ApiToken.TokenPrefix, createdRead.Token[:12])
	}

	// List never returns plaintext token.
	listRes, err := h.ListAPITokens(aliceCtx)
	if err != nil {
		t.Fatalf("ListAPITokens: %v", err)
	}
	list := listRes.(*api.APITokenList)
	if len(list.Items) != 1 || list.Items[0].ID != createdRead.ApiToken.ID {
		t.Fatalf("ListAPITokens = %+v, want 1 item matching %s", list.Items, createdRead.ApiToken.ID)
	}

	// Read-only bearer token can GET /bookmarks (200).
	req := httptest.NewRequest(http.MethodGet, "/bookmarks", nil)
	req.Header.Set("Authorization", "Bearer "+createdRead.Token)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /bookmarks with read token = %d (%s), want 200", rec.Code, rec.Body.String())
	}

	// Read-only bearer token cannot POST /bookmarks (403 insufficient_scope).
	body, _ := json.Marshal(map[string]any{"url": f.url("blocked"), "tags": []string{}, "isPublic": false})
	req = httptest.NewRequest(http.MethodPost, "/bookmarks", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+createdRead.Token)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST /bookmarks with read token = %d (%s), want 403", rec.Code, rec.Body.String())
	}
	var errResp httpmw.ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("decode 403 body: %v", err)
	}
	if errResp.Code != "insufficient_scope" {
		t.Errorf("403 code = %q, want insufficient_scope", errResp.Code)
	}

	// Cookie-only endpoints reject Bearer tokens with 401.
	for _, path := range []string{"/tokens", "/users/me"} {
		req = httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+createdRead.Token)
		rec = httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("GET %s with bearer token = %d, want 401", path, rec.Code)
		}
	}

	// Dual Cookie + Bearer: valid bearer + expired/invalid cookie fails closed (401).
	req = httptest.NewRequest(http.MethodGet, "/bookmarks", nil)
	req.Header.Set("Authorization", "Bearer "+createdRead.Token)
	req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: "invalid.jwt.token"})
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("GET /bookmarks with valid bearer + invalid cookie = %d, want 401", rec.Code)
	}

	// Bob cannot revoke Alice's token (404).
	revokeOther, err := h.RevokeAPIToken(bobCtx, api.RevokeAPITokenParams{ID: createdRead.ApiToken.ID})
	if err != nil {
		t.Fatalf("RevokeAPIToken(bob): %v", err)
	}
	if _, ok := revokeOther.(*api.RevokeAPITokenNotFound); !ok {
		t.Errorf("RevokeAPIToken(bob) = %T, want *api.RevokeAPITokenNotFound", revokeOther)
	}

	// Expired token is rejected (401).
	current = current.Add(8 * 24 * time.Hour)
	req = httptest.NewRequest(http.MethodGet, "/bookmarks", nil)
	req.Header.Set("Authorization", "Bearer "+createdRead.Token)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("GET /bookmarks with expired token = %d, want 401", rec.Code)
	}

	// Reset clock; revoke is idempotent (204 twice) and revoked token is rejected.
	current = time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	for i := range 2 {
		res, err := h.RevokeAPIToken(aliceCtx, api.RevokeAPITokenParams{ID: createdRead.ApiToken.ID})
		if err != nil {
			t.Fatalf("RevokeAPIToken attempt %d: %v", i+1, err)
		}
		if _, ok := res.(*api.RevokeAPITokenNoContent); !ok {
			t.Fatalf("RevokeAPIToken attempt %d = %T, want *api.RevokeAPITokenNoContent", i+1, res)
		}
	}
	if _, err := apiTokenSvc.AuthenticateAPIToken(context.Background(), createdRead.Token, auth.ScopeBookmarksRead); err == nil {
		t.Error("revoked token still authenticated")
	}

	// Active token limit (20) returns 409 Conflict.
	for i := range service.MaxActiveAPITokensPerUser {
		res, err := h.CreateAPIToken(aliceCtx, &api.CreateAPITokenInput{
			Name:   "Token " + uuid.NewString()[:8],
			Scopes: []api.APITokenScope{api.APITokenScopeBookmarksRead},
		})
		if err != nil {
			t.Fatalf("CreateAPIToken #%d: %v", i+1, err)
		}
		if _, ok := res.(*api.CreateAPITokenResponse); !ok {
			t.Fatalf("CreateAPIToken #%d = %T, want *api.CreateAPITokenResponse", i+1, res)
		}
	}
	limitRes, err := h.CreateAPIToken(aliceCtx, &api.CreateAPITokenInput{
		Name:   "Over limit",
		Scopes: []api.APITokenScope{api.APITokenScopeBookmarksRead},
	})
	if err != nil {
		t.Fatalf("CreateAPIToken(over limit): %v", err)
	}
	if _, ok := limitRes.(*api.CreateAPITokenConflict); !ok {
		t.Errorf("CreateAPIToken(over limit) = %T, want *api.CreateAPITokenConflict", limitRes)
	}

	// Verify AuthenticateAPIToken returns ErrInsufficientScope directly for write scope.
	createdWrite, err := apiTokenSvc.Create(context.Background(), bob, service.CreateAPITokenInput{
		Name:   "Bob write",
		Scopes: []string{auth.ScopeBookmarksRead},
	})
	if err != nil {
		t.Fatalf("apiTokenSvc.Create(bob): %v", err)
	}
	if _, err := apiTokenSvc.AuthenticateAPIToken(context.Background(), createdWrite.Token, auth.ScopeBookmarksWrite); !errors.Is(err, httpmw.ErrInsufficientScope) {
		t.Errorf("AuthenticateAPIToken err = %v, want ErrInsufficientScope", err)
	}
}
