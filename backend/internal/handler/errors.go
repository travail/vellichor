package handler

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/httpmw"
)

const (
	errCodeInvalidRequest = "invalid_request"
	errCodeUnauthorized   = "unauthorized"
	errCodeForbidden      = "forbidden"
	errCodeNotFound       = "not_found"
	errCodeConflict       = "conflict"
)

func newAPIError(ctx context.Context, code, message string) api.Error {
	res := api.Error{
		Message: message,
		Code:    api.NewOptString(code),
	}
	if reqID := httpmw.RequestIDFromContext(ctx); reqID != "" {
		res.RequestId = api.NewOptString(reqID)
	}
	return res
}

func apiError[T ~struct {
	Message   string        `json:"message"`
	Code      api.OptString `json:"code"`
	RequestId api.OptString `json:"requestId"`
}](ctx context.Context, code, message string) *T {
	res := T(newAPIError(ctx, code, message))
	return &res
}

func requireUserID(ctx context.Context) (uuid.UUID, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return uuid.Nil, errors.New("handler: authenticated user ID missing from context")
	}
	return userID, nil
}
