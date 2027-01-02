package handler

import (
	"context"
	"errors"

	"github.com/google/uuid"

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

// UnlinkGoogle removes the Google sign-in link from the authenticated user.
func (h *Handler) UnlinkGoogle(ctx context.Context, req *api.DeleteGoogleLinkInput) (api.UnlinkGoogleRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	err = h.auth.UnlinkGoogle(ctx, userID, req.Password)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrUserNotFound):
			return apiError[api.UnlinkGoogleUnauthorized](ctx, errCodeUnauthorized, meUnauthorizedMessage), nil
		case errors.Is(err, service.ErrInvalidPassword):
			return apiError[api.UnlinkGoogleForbidden](ctx, errCodeForbidden, err.Error()), nil
		case errors.Is(err, service.ErrConflict):
			return apiError[api.UnlinkGoogleConflict](ctx, errCodeConflict, err.Error()), nil
		case errors.Is(err, service.ErrInvalidInput):
			return apiError[api.UnlinkGoogleBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		default:
			return nil, err
		}
	}
	return &api.UnlinkGoogleNoContent{}, nil
}

// SetPassword sets or updates the authenticated user's password.
func (h *Handler) SetPassword(ctx context.Context, req *api.SetPasswordInput) (api.SetPasswordRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	res, err := h.auth.SetPassword(ctx, userID, currentSessionPtr(ctx), req.CurrentPassword.Or(""), req.NewPassword)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrUserNotFound):
			return apiError[api.SetPasswordUnauthorized](ctx, errCodeUnauthorized, meUnauthorizedMessage), nil
		case errors.Is(err, service.ErrInvalidPassword):
			return apiError[api.SetPasswordForbidden](ctx, errCodeForbidden, err.Error()), nil
		case errors.Is(err, service.ErrInvalidInput):
			return apiError[api.SetPasswordBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		default:
			return nil, err
		}
	}
	if err := h.applySessionUpdate(ctx, res); err != nil {
		return nil, err
	}
	return &api.SetPasswordNoContent{}, nil
}

// ListSessions returns active login sessions for the authenticated user.
func (h *Handler) ListSessions(ctx context.Context) (api.ListSessionsRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	sessions, err := h.auth.ListSessions(ctx, userID, currentSessionPtr(ctx))
	if err != nil {
		return nil, err
	}
	items := make([]api.Session, 0, len(sessions))
	for _, s := range sessions {
		items = append(items, api.Session{
			ID:           s.ID,
			UserAgent:    s.UserAgent,
			IpAddress:    s.IPAddress,
			CreatedAt:    s.CreatedAt,
			LastActiveAt: s.LastActiveAt,
			ExpiresAt:    s.ExpiresAt,
			IsCurrent:    s.IsCurrent,
		})
	}
	return &api.SessionList{Sessions: items}, nil
}

// RevokeSession revokes a specific active session for the authenticated user.
func (h *Handler) RevokeSession(ctx context.Context, params api.RevokeSessionParams) (api.RevokeSessionRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	res, err := h.auth.RevokeSession(ctx, userID, params.ID, currentSessionPtr(ctx))
	if err != nil {
		switch {
		case errors.Is(err, service.ErrSessionNotFound):
			return apiError[api.RevokeSessionNotFound](ctx, errCodeNotFound, err.Error()), nil
		default:
			return nil, err
		}
	}
	if err := h.applySessionUpdate(ctx, res); err != nil {
		return nil, err
	}
	return &api.RevokeSessionNoContent{}, nil
}

// RevokeOtherSessions revokes all active sessions except the current one.
func (h *Handler) RevokeOtherSessions(ctx context.Context) (api.RevokeOtherSessionsRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	res, err := h.auth.RevokeOtherSessions(ctx, userID, currentSessionPtr(ctx))
	if err != nil {
		return nil, err
	}
	if err := h.applySessionUpdate(ctx, res); err != nil {
		return nil, err
	}
	return &api.RevokeOtherSessionsNoContent{}, nil
}

func (h *Handler) applySessionUpdate(ctx context.Context, res service.SessionUpdateResult) error {
	if res.ClearCookies {
		return auth.ClearSessionCookies(ctx, h.sessionCfg)
	}
	if res.NewAccessToken != "" {
		return auth.SetAccessCookie(ctx, h.sessionCfg, res.NewAccessToken)
	}
	return nil
}

func currentSessionPtr(ctx context.Context) *uuid.UUID {
	sid, ok := auth.SessionIDFromContext(ctx)
	if !ok {
		return nil
	}
	return &sid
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
