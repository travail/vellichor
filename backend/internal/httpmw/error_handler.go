package httpmw

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"

	"github.com/ogen-go/ogen/ogenerrors"
	"github.com/ogen-go/ogen/validate"
)

// ErrInsufficientScope indicates a valid bearer token does not include the
// scope required for the requested operation.
var ErrInsufficientScope = errors.New("insufficient scope")

// ErrorResponse matches the Error schema in spec/openapi.yaml.
type ErrorResponse struct {
	Message   string `json:"message"`
	Code      string `json:"code,omitempty"`
	RequestID string `json:"requestId,omitempty"`
}

var safeFieldName = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// WriteError writes a unified JSON error response with the request ID from ctx
// when present.
func WriteError(ctx context.Context, w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(ErrorResponse{
		Message:   message,
		Code:      code,
		RequestID: RequestIDFromContext(ctx),
	}); err != nil {
		slog.ErrorContext(ctx, "write error response failed",
			"request_id", RequestIDFromContext(ctx),
			"error", err,
		)
	}
}

// NewErrorHandler returns an ogen ErrorHandler that formats errors using the
// unified Error schema without exposing internal operation details.
func NewErrorHandler() ogenerrors.ErrorHandler {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, err error) {
		// Check *http.MaxBytesError before ogenerrors.ErrorCode because ogen wraps
		// body-read errors in DecodeRequestError whose Code() is 400.
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			WriteError(ctx, w, http.StatusRequestEntityTooLarge, "payload_too_large", "request body too large")
			return
		}
		// Check ErrInsufficientScope before ogenerrors.ErrorCode because ogen wraps
		// SecurityHandler errors in SecurityError whose Code() is 401.
		if errors.Is(err, ErrInsufficientScope) {
			WriteError(ctx, w, http.StatusForbidden, "insufficient_scope", "insufficient scope")
			return
		}
		status := ogenerrors.ErrorCode(err)
		switch status {
		case http.StatusBadRequest:
			WriteError(ctx, w, status, "invalid_request", safeBadRequestMessage(err))
		case http.StatusUnauthorized:
			WriteError(ctx, w, status, "unauthorized", "unauthorized")
		case http.StatusUnsupportedMediaType:
			WriteError(ctx, w, status, "unsupported_media_type", "unsupported media type")
		case http.StatusNotImplemented:
			WriteError(ctx, w, status, "not_implemented", "not implemented")
		default:
			slog.ErrorContext(ctx, "unhandled api error",
				"request_id", RequestIDFromContext(ctx),
				"method", r.Method,
				"path", r.URL.Path,
				"error", err,
			)
			WriteError(ctx, w, http.StatusInternalServerError, "internal_error", "internal server error")
		}
	}
}

// NotFoundHandler responds with the unified Error schema for unknown API routes.
func NotFoundHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		WriteError(r.Context(), w, http.StatusNotFound, "not_found", "not found")
	}
}

// MethodNotAllowedHandler sets Allow and answers OPTIONS with 204 No Content,
// matching ogen's default behavior, and writes the unified Error schema for
// other disallowed methods.
func MethodNotAllowedHandler() func(w http.ResponseWriter, r *http.Request, allowed string) {
	return func(w http.ResponseWriter, r *http.Request, allowed string) {
		if allowed != "" {
			w.Header().Set("Allow", allowed)
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		WriteError(r.Context(), w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
	}
}

// safeBadRequestMessage converts ogen decode and validation errors into short,
// user-safe messages without operation names or internal error strings.
func safeBadRequestMessage(err error) string {
	var paramErr *ogenerrors.DecodeParamError
	if errors.As(err, &paramErr) && safeFieldName.MatchString(paramErr.Name) {
		return "invalid " + paramErr.Name
	}

	var valErr *validate.Error
	if errors.As(err, &valErr) && len(valErr.Fields) > 0 {
		name := valErr.Fields[0].Name
		if safeFieldName.MatchString(name) {
			return "invalid " + name
		}
	}

	var bodyErr *ogenerrors.DecodeBodyError
	if errors.As(err, &bodyErr) {
		return "invalid request body"
	}

	return "invalid request"
}
