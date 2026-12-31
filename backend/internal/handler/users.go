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
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, errors.New("handler: authenticated user ID missing from context")
	}

	u, err := h.auth.GetMe(ctx, userID)
	if errors.Is(err, service.ErrUserNotFound) {
		return &api.Error{Message: meUnauthorizedMessage}, nil
	}
	if err != nil {
		return nil, err
	}
	return userToAPI(u), nil
}

// GetMyAccount returns private account details for the authenticated user.
func (h *Handler) GetMyAccount(ctx context.Context) (api.GetMyAccountRes, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, errors.New("handler: authenticated user ID missing from context")
	}

	a, err := h.auth.GetMyAccount(ctx, userID)
	if errors.Is(err, service.ErrUserNotFound) {
		return &api.Error{Message: meUnauthorizedMessage}, nil
	}
	if err != nil {
		return nil, err
	}
	return accountToAPI(a), nil
}

// UpdateMe updates the authenticated user's name.
func (h *Handler) UpdateMe(ctx context.Context, req *api.UpdateUsernameInput) (api.UpdateMeRes, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, errors.New("handler: authenticated user ID missing from context")
	}

	u, err := h.auth.UpdateUsername(ctx, userID, req.Name)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrUserNotFound):
			return &api.UpdateMeUnauthorized{Message: meUnauthorizedMessage}, nil
		case errors.Is(err, service.ErrInvalidInput):
			return &api.UpdateMeBadRequest{Message: err.Error()}, nil
		case errors.Is(err, service.ErrConflict):
			return &api.UpdateMeConflict{Message: err.Error()}, nil
		default:
			return nil, err
		}
	}
	return userToAPI(u), nil
}

// DeleteMe deletes the authenticated user's account and clears session cookies.
func (h *Handler) DeleteMe(ctx context.Context, req *api.DeleteAccountInput) (api.DeleteMeRes, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, errors.New("handler: authenticated user ID missing from context")
	}

	err := h.auth.DeleteAccount(ctx, userID, req.Password.Or(""), req.ConfirmName.Or(""))
	if err != nil {
		switch {
		case errors.Is(err, service.ErrUserNotFound):
			return &api.DeleteMeUnauthorized{Message: meUnauthorizedMessage}, nil
		case errors.Is(err, service.ErrInvalidPassword):
			return &api.DeleteMeForbidden{Message: err.Error()}, nil
		case errors.Is(err, service.ErrInvalidInput):
			return &api.DeleteMeBadRequest{Message: err.Error()}, nil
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
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, errors.New("handler: authenticated user ID missing from context")
	}

	err := h.auth.RequestEmailChange(ctx, userID, req.NewEmail, req.Password.Or(""))
	if err != nil {
		switch {
		case errors.Is(err, service.ErrUserNotFound):
			return &api.RequestEmailChangeUnauthorized{Message: meUnauthorizedMessage}, nil
		case errors.Is(err, service.ErrInvalidPassword):
			return &api.RequestEmailChangeForbidden{Message: err.Error()}, nil
		case errors.Is(err, service.ErrInvalidInput):
			return &api.RequestEmailChangeBadRequest{Message: err.Error()}, nil
		case errors.Is(err, service.ErrConflict):
			return &api.RequestEmailChangeConflict{Message: err.Error()}, nil
		default:
			return nil, err
		}
	}
	return &api.RequestEmailChangeNoContent{}, nil
}

// ConfirmEmailChange applies a pending email change, revokes all refresh tokens,
// and clears session cookies.
func (h *Handler) ConfirmEmailChange(ctx context.Context, req *api.EmailChangeConfirmInput) (api.ConfirmEmailChangeRes, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, errors.New("handler: authenticated user ID missing from context")
	}

	err := h.auth.ConfirmEmailChange(ctx, userID, req.Token)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidToken), errors.Is(err, service.ErrInvalidInput):
			return &api.ConfirmEmailChangeBadRequest{Message: err.Error()}, nil
		case errors.Is(err, service.ErrConflict):
			return &api.ConfirmEmailChangeConflict{Message: err.Error()}, nil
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
