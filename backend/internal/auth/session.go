package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"time"
)

const refreshTokenBytes = 32

// SessionCookieConfig holds the attributes applied to issued and cleared
// session cookies.
type SessionCookieConfig struct {
	Secure     bool
	AccessTTL  time.Duration
	RefreshTTL time.Duration
}

// GenerateRefreshToken returns a cryptographically random opaque refresh token
// encoded with base64.RawURLEncoding.
func GenerateRefreshToken() (string, error) {
	b := make([]byte, refreshTokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("auth: generate refresh token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// SetAccessCookie queues the access HttpOnly cookie on ctx.
func SetAccessCookie(ctx context.Context, cfg SessionCookieConfig, accessToken string) error {
	accessMaxAge := int(cfg.AccessTTL.Seconds())
	if accessMaxAge <= 0 {
		accessMaxAge = 1
	}
	return SetCookie(ctx, &http.Cookie{
		Name:     AccessCookieName,
		Value:    accessToken,
		Path:     AccessCookiePath,
		MaxAge:   accessMaxAge,
		HttpOnly: true,
		Secure:   cfg.Secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// SetSessionCookies queues both the access and refresh HttpOnly cookies on ctx.
func SetSessionCookies(ctx context.Context, cfg SessionCookieConfig, accessToken, refreshToken string) error {
	refreshMaxAge := int(cfg.RefreshTTL.Seconds())
	if refreshMaxAge <= 0 {
		refreshMaxAge = 1
	}
	if err := SetAccessCookie(ctx, cfg, accessToken); err != nil {
		return err
	}
	return SetCookie(ctx, &http.Cookie{
		Name:     RefreshCookieName,
		Value:    refreshToken,
		Path:     RefreshCookiePath,
		MaxAge:   refreshMaxAge,
		HttpOnly: true,
		Secure:   cfg.Secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearSessionCookies queues expiring Set-Cookie headers matching the issued
// cookies' Path, HttpOnly, Secure, and SameSite attributes.
func ClearSessionCookies(ctx context.Context, cfg SessionCookieConfig) error {
	if err := SetCookie(ctx, &http.Cookie{
		Name:     AccessCookieName,
		Value:    "",
		Path:     AccessCookiePath,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   cfg.Secure,
		SameSite: http.SameSiteLaxMode,
	}); err != nil {
		return err
	}
	return SetCookie(ctx, &http.Cookie{
		Name:     RefreshCookieName,
		Value:    "",
		Path:     RefreshCookiePath,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   cfg.Secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// SetOAuthStateCookie queues the short-lived HttpOnly cookie that binds an
// OAuth state nonce to the initiating browser.
func SetOAuthStateCookie(ctx context.Context, cfg SessionCookieConfig, nonce string, ttl time.Duration) error {
	maxAge := int(ttl.Seconds())
	if maxAge <= 0 {
		maxAge = 1
	}
	return SetCookie(ctx, &http.Cookie{
		Name:     OAuthStateCookieName,
		Value:    nonce,
		Path:     OAuthStateCookiePath,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   cfg.Secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearOAuthStateCookie queues an expiring Set-Cookie header matching the
// attributes used by SetOAuthStateCookie.
func ClearOAuthStateCookie(ctx context.Context, cfg SessionCookieConfig) error {
	return SetCookie(ctx, &http.Cookie{
		Name:     OAuthStateCookieName,
		Value:    "",
		Path:     OAuthStateCookiePath,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   cfg.Secure,
		SameSite: http.SameSiteLaxMode,
	})
}
