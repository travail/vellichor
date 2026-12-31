package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/travail/vellichor/backend/internal/api"
)

type fakeVersionChecker struct {
	version int32
	err     error
}

func (f fakeVersionChecker) GetUserTokenVersion(context.Context, uuid.UUID) (int32, error) {
	return f.version, f.err
}

func TestSecurityHandlerHandleCookieAuth(t *testing.T) {
	t.Run("valid token authenticates the user", func(t *testing.T) {
		tokens := NewTokenService(randomSecret(t), time.Hour)
		sec := NewSecurityHandler(tokens, WithTokenVersionChecker(fakeVersionChecker{version: 1}))
		userID := uuid.New()
		token, err := tokens.Issue(userID, 1)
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

	t.Run("mismatched token version is rejected", func(t *testing.T) {
		tokens := NewTokenService(randomSecret(t), time.Hour)
		sec := NewSecurityHandler(tokens, WithTokenVersionChecker(fakeVersionChecker{version: 2}))
		token, err := tokens.Issue(uuid.New(), 1)
		if err != nil {
			t.Fatalf("Issue: %v", err)
		}

		if _, err := sec.HandleCookieAuth(context.Background(), "getMe", api.CookieAuth{APIKey: token}); err == nil {
			t.Fatal("HandleCookieAuth with mismatched token version succeeded, want error")
		}
	})

	t.Run("deleted user or checker error fails closed", func(t *testing.T) {
		tokens := NewTokenService(randomSecret(t), time.Hour)
		token, err := tokens.Issue(uuid.New(), 1)
		if err != nil {
			t.Fatalf("Issue: %v", err)
		}

		for name, checkerErr := range map[string]error{
			"not found": pgx.ErrNoRows,
			"db error":  errors.New("db down"),
		} {
			t.Run(name, func(t *testing.T) {
				sec := NewSecurityHandler(tokens, WithTokenVersionChecker(fakeVersionChecker{err: checkerErr}))
				if _, err := sec.HandleCookieAuth(context.Background(), "getMe", api.CookieAuth{APIKey: token}); err == nil {
					t.Fatalf("HandleCookieAuth with %s succeeded, want error", name)
				}
			})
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
