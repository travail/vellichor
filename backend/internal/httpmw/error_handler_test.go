package httpmw

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	ht "github.com/ogen-go/ogen/http"
	"github.com/ogen-go/ogen/ogenerrors"
	"github.com/ogen-go/ogen/validate"
)

func decodeErrorResponse(t *testing.T, rec *httptest.ResponseRecorder) ErrorResponse {
	t.Helper()
	var resp ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body is not valid JSON ErrorResponse: %v (%q)", err, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "error_message") {
		t.Fatalf("response must not contain error_message: %s", rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	return resp
}

func TestNewErrorHandler(t *testing.T) {
	eh := NewErrorHandler()

	tests := []struct {
		name        string
		err         error
		wantStatus  int
		wantCode    string
		wantMessage string
	}{
		{
			name: "validation field error",
			err: &ogenerrors.DecodeRequestError{
				Err: &validate.Error{
					Fields: []validate.FieldError{{Name: "email", Error: validate.ErrFieldRequired}},
				},
			},
			wantStatus:  http.StatusBadRequest,
			wantCode:    "invalid_request",
			wantMessage: "invalid email",
		},
		{
			name: "decode param error",
			err: &ogenerrors.DecodeParamsError{
				Err: &ogenerrors.DecodeParamError{
					Name: "id",
					In:   "path",
					Err:  errors.New("invalid uuid"),
				},
			},
			wantStatus:  http.StatusBadRequest,
			wantCode:    "invalid_request",
			wantMessage: "invalid id",
		},
		{
			name: "decode body error",
			err: &ogenerrors.DecodeRequestError{
				Err: &ogenerrors.DecodeBodyError{
					ContentType: "application/json",
					Body:        []byte("{"),
					Err:         errors.New("unexpected EOF"),
				},
			},
			wantStatus:  http.StatusBadRequest,
			wantCode:    "invalid_request",
			wantMessage: "invalid request body",
		},
		{
			name: "unauthorized",
			err: &ogenerrors.SecurityError{
				Err: ogenerrors.ErrSecurityRequirementIsNotSatisfied,
			},
			wantStatus:  http.StatusUnauthorized,
			wantCode:    "unauthorized",
			wantMessage: "unauthorized",
		},
		{
			name:        "unsupported media type",
			err:         &validate.InvalidContentTypeError{ContentType: "text/plain"},
			wantStatus:  http.StatusUnsupportedMediaType,
			wantCode:    "unsupported_media_type",
			wantMessage: "unsupported media type",
		},
		{
			name:        "not implemented",
			err:         ht.ErrNotImplemented,
			wantStatus:  http.StatusNotImplemented,
			wantCode:    "not_implemented",
			wantMessage: "not implemented",
		},
		{
			name: "max bytes error wrapped by DecodeRequestError",
			err: &ogenerrors.DecodeRequestError{
				Err: &http.MaxBytesError{Limit: 1024},
			},
			wantStatus:  http.StatusRequestEntityTooLarge,
			wantCode:    "payload_too_large",
			wantMessage: "request body too large",
		},
		{
			name: "insufficient scope wrapped by SecurityError",
			err: &ogenerrors.SecurityError{
				Err: ErrInsufficientScope,
			},
			wantStatus:  http.StatusForbidden,
			wantCode:    "insufficient_scope",
			wantMessage: "insufficient scope",
		},
		{
			name:        "internal error hides details",
			err:         errors.New("pq: secret db detail"),
			wantStatus:  http.StatusInternalServerError,
			wantCode:    "internal_error",
			wantMessage: "internal server error",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := WithRequestID(context.Background(), "req-test-1")
			req := httptest.NewRequest(http.MethodPost, "/api/test", nil).WithContext(ctx)
			rec := httptest.NewRecorder()

			eh(ctx, rec, req, tt.err)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			resp := decodeErrorResponse(t, rec)
			if resp.Code != tt.wantCode || resp.Message != tt.wantMessage || resp.RequestID != "req-test-1" {
				t.Errorf("resp = %+v, want {Message:%q Code:%q RequestID:%q}", resp, tt.wantMessage, tt.wantCode, "req-test-1")
			}
		})
	}
}

func TestNotFoundAndMethodNotAllowed(t *testing.T) {
	t.Run("not found", func(t *testing.T) {
		ctx := WithRequestID(context.Background(), "req-404")
		req := httptest.NewRequest(http.MethodGet, "/api/nope", nil).WithContext(ctx)
		rec := httptest.NewRecorder()

		NotFoundHandler()(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", rec.Code)
		}
		resp := decodeErrorResponse(t, rec)
		if resp.Code != "not_found" || resp.RequestID != "req-404" {
			t.Errorf("resp = %+v", resp)
		}
	})

	t.Run("method not allowed sets Allow and returns JSON", func(t *testing.T) {
		ctx := WithRequestID(context.Background(), "req-405")
		req := httptest.NewRequest(http.MethodDelete, "/api/signin", nil).WithContext(ctx)
		rec := httptest.NewRecorder()

		MethodNotAllowedHandler()(rec, req, "POST")

		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("status = %d, want 405", rec.Code)
		}
		if allow := rec.Header().Get("Allow"); allow != "POST" {
			t.Errorf("Allow = %q, want POST", allow)
		}
		resp := decodeErrorResponse(t, rec)
		if resp.Code != "method_not_allowed" || resp.RequestID != "req-405" {
			t.Errorf("resp = %+v", resp)
		}
	})

	t.Run("OPTIONS returns 204 with Allow", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodOptions, "/api/signin", nil)
		rec := httptest.NewRecorder()

		MethodNotAllowedHandler()(rec, req, "POST")

		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204", rec.Code)
		}
		if allow := rec.Header().Get("Allow"); allow != "POST" {
			t.Errorf("Allow = %q, want POST", allow)
		}
		if rec.Body.Len() != 0 {
			t.Errorf("expected empty body for OPTIONS, got %q", rec.Body.String())
		}
	})
}
