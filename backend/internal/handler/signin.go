package handler

import (
	"context"
	"errors"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/service"
)

// SignIn verifies credentials and sets session cookies.
func (h *Handler) SignIn(ctx context.Context, req *api.SignInInput) (api.SignInRes, error) {
	session, err := h.auth.SignIn(ctx, req.Email, req.Password)
	if err != nil {
		if errors.Is(err, service.ErrInvalidCredentials) {
			return apiError[api.SignInUnauthorized](ctx, errCodeUnauthorized, err.Error()), nil
		}
		return nil, err
	}
	if err := auth.SetSessionCookies(ctx, h.sessionCfg, session.Tokens.AccessToken, session.Tokens.RefreshToken); err != nil {
		return nil, err
	}
	return userToAPI(session.User), nil
}
