package handler

import (
	"context"
	"errors"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/service"
)

// AuthGoogle returns the Google authorization URL.
func (h *Handler) AuthGoogle(ctx context.Context) (api.AuthGoogleRes, error) {
	u, err := h.auth.AuthGoogle(ctx)
	if err != nil {
		if errors.Is(err, service.ErrGoogleNotEnabled) {
			return h.UnimplementedHandler.AuthGoogle(ctx)
		}
		return nil, err
	}
	return &api.AuthUrl{AuthUrl: u}, nil
}

// AuthGoogleCallback completes Google OAuth sign-in and sets session cookies.
func (h *Handler) AuthGoogleCallback(ctx context.Context, req *api.GoogleCallbackInput) (api.AuthGoogleCallbackRes, error) {
	session, err := h.auth.AuthGoogleCallback(ctx, req.State.Or(""), req.Code)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrGoogleNotEnabled):
			return h.UnimplementedHandler.AuthGoogleCallback(ctx, req)
		case errors.Is(err, service.ErrInvalidOAuthState),
			errors.Is(err, service.ErrInvalidOAuthCode),
			errors.Is(err, service.ErrGoogleRejected):
			return &api.AuthGoogleCallbackBadRequest{Message: err.Error()}, nil
		default:
			return nil, err
		}
	}
	if err := auth.SetSessionCookies(ctx, h.sessionCfg, session.Tokens.AccessToken, session.Tokens.RefreshToken); err != nil {
		return nil, err
	}
	return userToAPI(session.User), nil
}
