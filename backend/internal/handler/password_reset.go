package handler

import (
	"context"
	"errors"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/service"
)

// RequestPasswordReset starts the password reset verification flow.
func (h *Handler) RequestPasswordReset(ctx context.Context, req *api.PasswordResetRequestInput) (api.RequestPasswordResetRes, error) {
	if err := h.auth.RequestPasswordReset(ctx, req.Email); err != nil {
		if errors.Is(err, service.ErrInvalidInput) {
			return apiError[api.RequestPasswordResetBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		}
		return nil, err
	}
	return &api.RequestPasswordResetNoContent{}, nil
}

// ConfirmPasswordReset verifies a password reset token, updates the password,
// revokes all refresh tokens, and clears session cookies.
func (h *Handler) ConfirmPasswordReset(ctx context.Context, req *api.PasswordResetConfirmInput) (api.ConfirmPasswordResetRes, error) {
	if err := h.auth.ConfirmPasswordReset(ctx, req.Token, req.Password); err != nil {
		if errors.Is(err, service.ErrInvalidToken) || errors.Is(err, service.ErrInvalidInput) {
			return apiError[api.ConfirmPasswordResetBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		}
		return nil, err
	}
	if err := auth.ClearSessionCookies(ctx, h.sessionCfg); err != nil {
		return nil, err
	}
	return &api.ConfirmPasswordResetNoContent{}, nil
}
