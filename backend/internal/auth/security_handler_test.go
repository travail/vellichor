package auth

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/travail/vellichor/backend/internal/api"
)

func TestSecurityHandlerHandleCookieAuth(t *testing.T) {
	t.Run("valid token authenticates the user", func(t *testing.T) {
		tokens := NewTokenService(randomSecret(t), time.Hour)
		sec := NewSecurityHandler(tokens)
		userID := uuid.New()
		token, err := tokens.Issue(userID)
		if err != nil {
			t.Fatalf("Issue: %v", err)
		}

		gotCtx, err := sec.HandleCookieAuth(context.Background(), "getMe", api.CookieAuth{APIKey: token})
		if err != nil {
			t.Fatalf("HandleCookieAuth: %v", err)
		}

		gotUserID, ok := UserIDFromContext(gotCtx)
		if !ok {
			t.Fatal("UserIDFromContext: not present in returned context")
		}
		if gotUserID != userID {
			t.Errorf("UserIDFromContext = %q, want %q", gotUserID, userID)
		}
	})

	t.Run("invalid token is rejected", func(t *testing.T) {
		sec := NewSecurityHandler(NewTokenService(randomSecret(t), time.Hour))

		if _, err := sec.HandleCookieAuth(context.Background(), "getMe", api.CookieAuth{APIKey: "not-a-jwt"}); err == nil {
			t.Fatal("HandleCookieAuth with invalid token succeeded, want error")
		}
	})
}

func TestUserIDFromContextMissing(t *testing.T) {
	if _, ok := UserIDFromContext(context.Background()); ok {
		t.Error("UserIDFromContext on a plain context = ok, want not ok")
	}
}
