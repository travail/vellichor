// Package handler adapts the ogen-generated HTTP API interface to the
// application services.
package handler

import (
	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/googleauth"
	"github.com/travail/vellichor/backend/internal/service"
)

// Handler implements the operations of api.Handler by delegating business
// logic to the service layer. Operations outside these flows fall back to
// api.UnimplementedHandler, which responds 501 Not Implemented.
type Handler struct {
	api.UnimplementedHandler

	bookmarks  *service.BookmarkService
	auth       *service.AuthService
	tags       *service.TagService
	apiTokens  *service.APITokenService
	sessionCfg auth.SessionCookieConfig
}

// Option configures optional parts of a Handler.
type Option func(*Handler)

// WithSessionCookieConfig configures session cookie attributes and TTLs.
func WithSessionCookieConfig(cfg auth.SessionCookieConfig) Option {
	return func(h *Handler) { h.sessionCfg = cfg }
}

// WithAPITokenService wires Personal Access Token management operations.
func WithAPITokenService(svc *service.APITokenService) Option {
	return func(h *Handler) { h.apiTokens = svc }
}

// New builds a Handler backed by the application services.
func New(
	bookmarks *service.BookmarkService,
	authSvc *service.AuthService,
	tags *service.TagService,
	opts ...Option,
) *Handler {
	h := &Handler{
		bookmarks: bookmarks,
		auth:      authSvc,
		tags:      tags,
	}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

// EnableGoogle delegates Google sign-in configuration to AuthService.
func (h *Handler) EnableGoogle(p googleauth.Provider, secret []byte) {
	h.auth.EnableGoogle(p, secret)
}
