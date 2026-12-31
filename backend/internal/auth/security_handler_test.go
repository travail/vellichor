package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/httpmw"
)

type fakeVersionChecker struct {
	version int32
	err     error
}

func (f fakeVersionChecker) GetUserTokenVersion(context.Context, uuid.UUID) (int32, error) {
	return f.version, f.err
}

type fakeAPITokenChecker struct {
	userID    uuid.UUID
	wantScope string
	err       error
}

func (f fakeAPITokenChecker) AuthenticateAPIToken(_ context.Context, _, requiredScope string) (uuid.UUID, error) {
	if f.err != nil {
		return uuid.Nil, f.err
	}
	if f.wantScope != "" && requiredScope != f.wantScope {
		return uuid.Nil, httpmw.ErrInsufficientScope
	}
	return f.userID, nil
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

func TestSecurityHandlerHandleBearerAuth(t *testing.T) {
	tokens := NewTokenService(randomSecret(t), time.Hour)
	userID := uuid.New()

	t.Run("nil checker fails closed", func(t *testing.T) {
		sec := NewSecurityHandler(tokens)
		if _, err := sec.HandleBearerAuth(context.Background(), api.ListBookmarksOperation, api.BearerAuth{Token: "vlch_test"}); err == nil {
			t.Fatal("HandleBearerAuth with nil checker succeeded, want error")
		}
	})

	t.Run("disallowed operation fails closed", func(t *testing.T) {
		sec := NewSecurityHandler(tokens, WithAPITokenChecker(fakeAPITokenChecker{userID: userID}))
		if _, err := sec.HandleBearerAuth(context.Background(), api.ListAPITokensOperation, api.BearerAuth{Token: "vlch_test"}); err == nil {
			t.Fatal("HandleBearerAuth on cookie-only operation succeeded, want error")
		}
	})

	t.Run("missing scope returns ErrInsufficientScope", func(t *testing.T) {
		sec := NewSecurityHandler(tokens, WithAPITokenChecker(fakeAPITokenChecker{userID: userID, wantScope: ScopeBookmarksRead}))
		_, err := sec.HandleBearerAuth(context.Background(), api.CreateBookmarkOperation, api.BearerAuth{Token: "vlch_test"})
		if !errors.Is(err, httpmw.ErrInsufficientScope) {
			t.Fatalf("err = %v, want ErrInsufficientScope", err)
		}
	})

	t.Run("valid token authenticates user with required scope", func(t *testing.T) {
		sec := NewSecurityHandler(tokens, WithAPITokenChecker(fakeAPITokenChecker{userID: userID, wantScope: ScopeBookmarksWrite}))
		gotCtx, err := sec.HandleBearerAuth(context.Background(), api.CreateBookmarkOperation, api.BearerAuth{Token: "vlch_test"})
		if err != nil {
			t.Fatalf("HandleBearerAuth: %v", err)
		}
		gotUserID, ok := UserIDFromContext(gotCtx)
		if !ok || gotUserID != userID {
			t.Errorf("UserIDFromContext = (%v, %v), want (%v, true)", gotUserID, ok, userID)
		}
	})
}
