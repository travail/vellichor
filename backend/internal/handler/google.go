package handler

import (
	"context"
	"errors"
	"log/slog"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/googleauth"
	"github.com/travail/vellichor/backend/internal/httpmw"
	"github.com/travail/vellichor/backend/internal/service"
)

// AuthGoogle returns the Google authorization URL and sets an HttpOnly cookie
// binding the issued state nonce to the initiating browser.
func (h *Handler) AuthGoogle(ctx context.Context) (api.AuthGoogleRes, error) {
	u, nonce, err := h.auth.AuthGoogle(ctx)
	if err != nil {
		if errors.Is(err, service.ErrGoogleNotEnabled) {
			return h.UnimplementedHandler.AuthGoogle(ctx)
		}
		return nil, err
	}
	if err := auth.SetOAuthStateCookie(ctx, h.sessionCfg, nonce, googleauth.StateTTL); err != nil {
		return nil, err
	}
	return &api.AuthUrl{AuthUrl: u}, nil
}

// AuthGoogleCallback completes Google OAuth sign-in, clears the OAuth state
// cookie when present, and sets session cookies.
func (h *Handler) AuthGoogleCallback(ctx context.Context, req *api.GoogleCallbackInput) (api.AuthGoogleCallbackRes, error) {
	cookieNonce, hasCookie := auth.RequestCookie(ctx, auth.OAuthStateCookieName)
	session, err := h.auth.AuthGoogleCallback(ctx, req.State.Or(""), req.Code, cookieNonce)
	if errors.Is(err, service.ErrGoogleNotEnabled) {
		return h.UnimplementedHandler.AuthGoogleCallback(ctx, req)
	}
	if hasCookie {
		if clearErr := auth.ClearOAuthStateCookie(ctx, h.sessionCfg); clearErr != nil {
			if err == nil {
				return nil, clearErr
			}
			slog.ErrorContext(ctx, "failed to clear oauth state cookie",
				"request_id", httpmw.RequestIDFromContext(ctx),
				"error", clearErr,
			)
		}
	}
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidOAuthState),
			errors.Is(err, service.ErrInvalidOAuthCode),
			errors.Is(err, service.ErrGoogleRejected):
			return apiError[api.AuthGoogleCallbackBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		default:
			return nil, err
		}
	}
	if err := auth.SetSessionCookies(ctx, h.sessionCfg, session.Tokens.AccessToken, session.Tokens.RefreshToken); err != nil {
		return nil, err
	}
	return userToAPI(session.User), nil
}
