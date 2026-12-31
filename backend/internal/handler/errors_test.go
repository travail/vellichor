package handler

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/httpmw"
)

func TestAPIError(t *testing.T) {
	t.Run("sets message, code, and requestId when request ID is in context", func(t *testing.T) {
		ctx := httpmw.WithRequestID(context.Background(), "req-123")
		got := apiError[api.ListBookmarksBadRequest](ctx, errCodeInvalidRequest, "invalid page")

		if got.Message != "invalid page" {
			t.Errorf("Message = %q, want %q", got.Message, "invalid page")
		}
		if !got.Code.Set || got.Code.Value != errCodeInvalidRequest {
			t.Errorf("Code = %+v, want %q", got.Code, errCodeInvalidRequest)
		}
		if !got.RequestId.Set || got.RequestId.Value != "req-123" {
			t.Errorf("RequestId = %+v, want %q", got.RequestId, "req-123")
		}

		raw, err := got.MarshalJSON()
		if err != nil {
			t.Fatalf("MarshalJSON: %v", err)
		}
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		if body["message"] != "invalid page" || body["code"] != errCodeInvalidRequest || body["requestId"] != "req-123" {
			t.Errorf("JSON body = %v, want message/code/requestId populated", body)
		}
	})

	t.Run("omits requestId when request ID is missing from context", func(t *testing.T) {
		got := apiError[api.Error](context.Background(), errCodeUnauthorized, "unauthorized")

		if got.Message != "unauthorized" {
			t.Errorf("Message = %q, want %q", got.Message, "unauthorized")
		}
		if !got.Code.Set || got.Code.Value != errCodeUnauthorized {
			t.Errorf("Code = %+v, want %q", got.Code, errCodeUnauthorized)
		}
		if got.RequestId.Set {
			t.Errorf("RequestId = %+v, want unset", got.RequestId)
		}

		raw, err := got.MarshalJSON()
		if err != nil {
			t.Fatalf("MarshalJSON: %v", err)
		}
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		if _, exists := body["requestId"]; exists {
			t.Errorf("JSON body = %v, want requestId omitted", body)
		}
		if body["message"] != "unauthorized" || body["code"] != errCodeUnauthorized {
			t.Errorf("JSON body = %v, want message and code", body)
		}
	})
}

func TestRequireUserID(t *testing.T) {
	t.Run("returns user ID when present in context", func(t *testing.T) {
		tokens := auth.NewTokenService([]byte("test-secret-key-at-least-32-bytes"), time.Hour)
		want := uuid.New()
		tok, err := tokens.Issue(want, 1)
		if err != nil {
			t.Fatalf("Issue: %v", err)
		}
		ctx, err := auth.NewSecurityHandler(tokens).HandleCookieAuth(context.Background(), api.GetMeOperation, api.CookieAuth{APIKey: tok})
		if err != nil {
			t.Fatalf("HandleCookieAuth: %v", err)
		}
		got, err := requireUserID(ctx)
		if err != nil {
			t.Fatalf("requireUserID: %v", err)
		}
		if got != want {
			t.Errorf("userID = %v, want %v", got, want)
		}
	})

	t.Run("returns error when missing from context", func(t *testing.T) {
		if _, err := requireUserID(context.Background()); err == nil {
			t.Fatal("requireUserID succeeded without user ID in context, want error")
		}
	})
}
