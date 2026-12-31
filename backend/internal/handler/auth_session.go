package handler

import (
	"context"
	"log/slog"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/httpmw"
	"github.com/travail/vellichor/backend/internal/service"
)

const invalidSessionMessage = "invalid or expired session"

func (h *Handler) unauthorizedAndClearCookies(ctx context.Context) (api.RefreshSessionRes, error) {
	if err := auth.ClearSessionCookies(ctx, h.sessionCfg); err != nil {
		return nil, err
	}
	return apiError[api.RefreshSessionUnauthorized](ctx, errCodeUnauthorized, invalidSessionMessage), nil
}

// RefreshSession validates and rotates the refresh token cookie.
func (h *Handler) RefreshSession(ctx context.Context) (api.RefreshSessionRes, error) {
	rawToken, _ := auth.RequestCookie(ctx, auth.RefreshCookieName)
	result, err := h.auth.RefreshSession(ctx, rawToken)
	if err != nil {
		return nil, err
	}

	switch result.Outcome {
	case service.RefreshRotated:
		if err := auth.SetSessionCookies(ctx, h.sessionCfg, result.Tokens.AccessToken, result.Tokens.RefreshToken); err != nil {
			return nil, err
		}
		return userToAPI(result.User), nil
	case service.RefreshUnauthorizedKeep:
		return apiError[api.RefreshSessionUnauthorized](ctx, errCodeUnauthorized, invalidSessionMessage), nil
	default:
		return h.unauthorizedAndClearCookies(ctx)
	}
}

// Logout revokes the current refresh token family and clears session cookies.
func (h *Handler) Logout(ctx context.Context) (api.LogoutRes, error) {
	rawToken, _ := auth.RequestCookie(ctx, auth.RefreshCookieName)
	if err := h.auth.Logout(ctx, rawToken); err != nil {
		return nil, err
	}
	if err := auth.ClearSessionCookies(ctx, h.sessionCfg); err != nil {
		slog.ErrorContext(ctx, "failed to clear session cookies on logout",
			"request_id", httpmw.RequestIDFromContext(ctx),
			"error", err,
		)
		return nil, err
	}
	return &api.LogoutNoContent{}, nil
}
