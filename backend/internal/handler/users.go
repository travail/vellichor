package handler

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
)

// meUnauthorizedMessage is the body message of the 401 response returned by
// GetMe.
const meUnauthorizedMessage = "unauthorized"

// GetMe returns the authenticated user. The user ID comes from the JWT
// validated by auth.SecurityHandler; the user itself is read from the
// database so that later changes to the profile are reflected. A valid token
// whose user no longer exists is answered with 401, the same as a missing
// or invalid token.
func (h *Handler) GetMe(ctx context.Context) (api.GetMeRes, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return &api.Error{Message: meUnauthorizedMessage}, nil
	}

	u, err := h.queries.GetUserByID(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return &api.Error{Message: meUnauthorizedMessage}, nil
	}
	if err != nil {
		return nil, err
	}

	return &api.User{
		ID:        u.ID,
		Name:      u.Name,
		CreatedAt: u.CreatedAt.Time,
		UpdatedAt: u.UpdatedAt.Time,
	}, nil
}
