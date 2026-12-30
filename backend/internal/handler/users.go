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
		return &api.Error{Message: meUnauthorizedMessage}, nil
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
