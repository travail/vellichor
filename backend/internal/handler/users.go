package handler

import (
	"context"
	"errors"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/service"
)

const meUnauthorizedMessage = "unauthorized"

// GetMe returns the authenticated user.
func (h *Handler) GetMe(ctx context.Context) (api.GetMeRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	u, err := h.auth.GetMe(ctx, userID)
	if errors.Is(err, service.ErrUserNotFound) {
		return apiError[api.Error](ctx, errCodeUnauthorized, meUnauthorizedMessage), nil
	}
	if err != nil {
		return nil, err
	}
	return userToAPI(u), nil
}

// GetMyAccount returns private account details for the authenticated user.
func (h *Handler) GetMyAccount(ctx context.Context) (api.GetMyAccountRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	a, err := h.auth.GetMyAccount(ctx, userID)
	if errors.Is(err, service.ErrUserNotFound) {
		return apiError[api.Error](ctx, errCodeUnauthorized, meUnauthorizedMessage), nil
	}
	if err != nil {
		return nil, err
	}
	return accountToAPI(a), nil
}

// UpdateMe updates the authenticated user's name.
func (h *Handler) UpdateMe(ctx context.Context, req *api.UpdateUsernameInput) (api.UpdateMeRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	u, err := h.auth.UpdateUsername(ctx, userID, req.Name)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrUserNotFound):
			return apiError[api.UpdateMeUnauthorized](ctx, errCodeUnauthorized, meUnauthorizedMessage), nil
		case errors.Is(err, service.ErrInvalidInput):
			return apiError[api.UpdateMeBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		case errors.Is(err, service.ErrConflict):
			return apiError[api.UpdateMeConflict](ctx, errCodeConflict, err.Error()), nil
		default:
			return nil, err
		}
	}
	return userToAPI(u), nil
}

// DeleteMe deletes the authenticated user's account and clears session cookies.
func (h *Handler) DeleteMe(ctx context.Context, req *api.DeleteAccountInput) (api.DeleteMeRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	err = h.auth.DeleteAccount(ctx, userID, req.Password.Or(""), req.ConfirmName.Or(""))
	if err != nil {
		switch {
		case errors.Is(err, service.ErrUserNotFound):
			return apiError[api.DeleteMeUnauthorized](ctx, errCodeUnauthorized, meUnauthorizedMessage), nil
		case errors.Is(err, service.ErrInvalidPassword):
			return apiError[api.DeleteMeForbidden](ctx, errCodeForbidden, err.Error()), nil
		case errors.Is(err, service.ErrInvalidInput):
			return apiError[api.DeleteMeBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		default:
			return nil, err
		}
	}
	if err := auth.ClearSessionCookies(ctx, h.sessionCfg); err != nil {
		return nil, err
	}
	return &api.DeleteMeNoContent{}, nil
}

// RequestEmailChange starts an email change flow for the authenticated user.
func (h *Handler) RequestEmailChange(ctx context.Context, req *api.EmailChangeRequestInput) (api.RequestEmailChangeRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	err = h.auth.RequestEmailChange(ctx, userID, req.NewEmail, req.Password.Or(""))
	if err != nil {
		switch {
		case errors.Is(err, service.ErrUserNotFound):
			return apiError[api.RequestEmailChangeUnauthorized](ctx, errCodeUnauthorized, meUnauthorizedMessage), nil
		case errors.Is(err, service.ErrInvalidPassword):
			return apiError[api.RequestEmailChangeForbidden](ctx, errCodeForbidden, err.Error()), nil
		case errors.Is(err, service.ErrInvalidInput):
			return apiError[api.RequestEmailChangeBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		case errors.Is(err, service.ErrConflict):
			return apiError[api.RequestEmailChangeConflict](ctx, errCodeConflict, err.Error()), nil
		default:
			return nil, err
		}
	}
	return &api.RequestEmailChangeNoContent{}, nil
}

// ConfirmEmailChange applies a pending email change, revokes all refresh tokens,
// and clears session cookies.
func (h *Handler) ConfirmEmailChange(ctx context.Context, req *api.EmailChangeConfirmInput) (api.ConfirmEmailChangeRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	err = h.auth.ConfirmEmailChange(ctx, userID, req.Token)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidToken), errors.Is(err, service.ErrInvalidInput):
			return apiError[api.ConfirmEmailChangeBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		case errors.Is(err, service.ErrConflict):
			return apiError[api.ConfirmEmailChangeConflict](ctx, errCodeConflict, err.Error()), nil
		default:
			return nil, err
		}
	}
	if err := auth.ClearSessionCookies(ctx, h.sessionCfg); err != nil {
		return nil, err
	}
	return &api.ConfirmEmailChangeNoContent{}, nil
}

func accountToAPI(a service.Account) *api.Account {
	return &api.Account{
		ID:          a.ID,
		Name:        a.Name,
		Email:       a.Email,
		HasPassword: a.HasPassword,
		HasGoogle:   a.HasGoogle,
		CreatedAt:   a.CreatedAt,
		UpdatedAt:   a.UpdatedAt,
	}
}
