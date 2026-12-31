package handler

import (
	"context"
	"errors"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/service"
)

// ListAPITokens implements api.Handler.
func (h *Handler) ListAPITokens(ctx context.Context) (api.ListAPITokensRes, error) {
	if h.apiTokens == nil {
		return nil, errors.New("handler: api token service not configured")
	}
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}
	items, err := h.apiTokens.List(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]api.APIToken, len(items))
	for i, item := range items {
		out[i] = apiTokenToAPI(item)
	}
	return &api.APITokenList{Items: out}, nil
}

// CreateAPIToken implements api.Handler.
func (h *Handler) CreateAPIToken(ctx context.Context, req *api.CreateAPITokenInput) (api.CreateAPITokenRes, error) {
	if h.apiTokens == nil {
		return nil, errors.New("handler: api token service not configured")
	}
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}
	scopes := make([]string, len(req.Scopes))
	for i, scope := range req.Scopes {
		scopes[i] = string(scope)
	}
	var expiresInDays *int
	if req.ExpiresInDays.Set {
		v := req.ExpiresInDays.Value
		expiresInDays = &v
	}
	created, err := h.apiTokens.Create(ctx, userID, service.CreateAPITokenInput{
		Name:          req.Name,
		Scopes:        scopes,
		ExpiresInDays: expiresInDays,
	})
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidInput):
			return apiError[api.CreateAPITokenBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		case errors.Is(err, service.ErrConflict):
			return apiError[api.CreateAPITokenConflict](ctx, errCodeConflict, err.Error()), nil
		default:
			return nil, err
		}
	}
	return &api.CreateAPITokenResponse{
		Token:    created.Token,
		ApiToken: apiTokenToAPI(created.APIToken),
	}, nil
}

// RevokeAPIToken implements api.Handler.
func (h *Handler) RevokeAPIToken(ctx context.Context, params api.RevokeAPITokenParams) (api.RevokeAPITokenRes, error) {
	if h.apiTokens == nil {
		return nil, errors.New("handler: api token service not configured")
	}
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.apiTokens.Revoke(ctx, userID, params.ID); err != nil {
		if errors.Is(err, service.ErrAPITokenNotFound) {
			return apiError[api.RevokeAPITokenNotFound](ctx, errCodeNotFound, "api token not found"), nil
		}
		return nil, err
	}
	return &api.RevokeAPITokenNoContent{}, nil
}

func apiTokenToAPI(item service.APIToken) api.APIToken {
	scopes := make([]api.APITokenScope, len(item.Scopes))
	for i, s := range item.Scopes {
		scopes[i] = api.APITokenScope(s)
	}
	res := api.APIToken{
		ID:          item.ID,
		Name:        item.Name,
		TokenPrefix: item.TokenPrefix,
		Scopes:      scopes,
		CreatedAt:   item.CreatedAt,
	}
	if item.ExpiresAt != nil {
		res.ExpiresAt = api.NewOptNilDateTime(*item.ExpiresAt)
	}
	if item.LastUsedAt != nil {
		res.LastUsedAt = api.NewOptNilDateTime(*item.LastUsedAt)
	}
	if item.RevokedAt != nil {
		res.RevokedAt = api.NewOptNilDateTime(*item.RevokedAt)
	}
	return res
}
