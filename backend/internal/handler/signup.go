package handler

import (
	"context"
	"errors"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/service"
)

// SignUp starts the signup verification flow.
func (h *Handler) SignUp(ctx context.Context, req *api.SignUpInput) (api.SignUpRes, error) {
	if err := h.auth.SignUp(ctx, req.Email); err != nil {
		if errors.Is(err, service.ErrInvalidInput) {
			return apiError[api.SignUpBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		}
		return nil, err
	}
	return &api.SignUpNoContent{}, nil
}

// VerifyEmail validates a signup verification token and returns its email.
func (h *Handler) VerifyEmail(ctx context.Context, params api.VerifyEmailParams) (api.VerifyEmailRes, error) {
	email, err := h.auth.VerifyEmail(ctx, params.Token)
	if err != nil {
		if errors.Is(err, service.ErrInvalidToken) {
			return apiError[api.VerifyEmailBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		}
		return nil, err
	}
	return &api.VerifyEmailResult{Email: email}, nil
}

// CompleteSignUp verifies the signup token, creates the user, and sets session cookies.
func (h *Handler) CompleteSignUp(ctx context.Context, req *api.CompleteSignUpInput) (api.CompleteSignUpRes, error) {
	session, err := h.auth.CompleteSignUp(ctx, req.Token, req.Name, req.Password)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidToken), errors.Is(err, service.ErrInvalidInput):
			return apiError[api.CompleteSignUpBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		case errors.Is(err, service.ErrConflict):
			return apiError[api.CompleteSignUpConflict](ctx, errCodeConflict, err.Error()), nil
		default:
			return nil, err
		}
	}
	if err := auth.SetSessionCookies(ctx, h.sessionCfg, session.Tokens.AccessToken, session.Tokens.RefreshToken); err != nil {
		return nil, err
	}
	return userToAPI(session.User), nil
}
