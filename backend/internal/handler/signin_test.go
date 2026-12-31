package handler

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/service"
)

// fakeUserQuerier embeds db.Querier so only GetUserByEmail needs to be
// written; any other method call panics on the nil embedded interface, which
// surfaces unintended queries.
type fakeUserQuerier struct {
	db.Querier
	getUserByEmail func(ctx context.Context, email string) (db.User, error)
}

func (f fakeUserQuerier) GetUserByEmail(ctx context.Context, email string) (db.User, error) {
	return f.getUserByEmail(ctx, email)
}

func (f fakeUserQuerier) WithinTx(ctx context.Context, fn func(q db.Querier) error) error {
	return fn(f)
}

// newFakeHandler builds a Handler that needs no database.
func newFakeHandler(t *testing.T, getUserByEmail func(ctx context.Context, email string) (db.User, error)) *testHandler {
	t.Helper()
	tokens := auth.NewTokenService(randomBytes(t, 32), time.Hour)
	q := fakeUserQuerier{getUserByEmail: getUserByEmail}
	authSvc := service.NewAuthService(q, nil, tokens, time.Hour)
	return &testHandler{
		Handler: New(nil, authSvc, nil),
		queries: q,
		tokens:  tokens,
	}
}

// seedPasswordUser creates a user with a bcrypt password hash and registers
// cleanup.
func seedPasswordUser(t *testing.T, h *testHandler, email, password string) db.User {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("GenerateFromPassword: %v", err)
	}
	user, err := h.queries.CreateUser(context.Background(), db.CreateUserParams{
		ID:           uuid.New(),
		Name:         uniqueName(),
		Email:        email,
		PasswordHash: pgtype.Text{String: string(hash), Valid: true},
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	cleanupUserByEmail(t, h, email)
	return user
}

func wantSignInFailure(t *testing.T, res api.SignInRes, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("SignIn returned error: %v", err)
	}
	failure, ok := res.(*api.SignInUnauthorized)
	if !ok {
		t.Fatalf("response = %T, want *api.SignInUnauthorized", res)
	}
	if failure.Message != service.ErrInvalidCredentials.Error() {
		t.Fatalf("message = %q, want %q", failure.Message, service.ErrInvalidCredentials.Error())
	}
}

func cookieValueByName(jar *auth.CookieJar, name string) (string, bool) {
	for _, c := range jar.Cookies() {
		if c.Name == name {
			return c.Value, true
		}
	}
	return "", false
}

func TestSignIn(t *testing.T) {
	h := newTestHandler(t)
	ctx := context.Background()

	t.Run("correct credentials issue session cookies and return the user", func(t *testing.T) {
		email := uniqueEmail()
		user := seedPasswordUser(t, h, email, "correct-password")

		callCtx, jar := auth.WithCookieJarContext(ctx)
		res, err := h.SignIn(callCtx, &api.SignInInput{Email: email, Password: "correct-password"})
		if err != nil {
			t.Fatalf("SignIn: %v", err)
		}
		gotUser, ok := res.(*api.User)
		if !ok {
			t.Fatalf("response = %T, want *api.User", res)
		}
		if gotUser.ID != user.ID {
			t.Fatalf("user.ID = %s, want %s", gotUser.ID, user.ID)
		}
		acc, ok := cookieValueByName(jar, auth.AccessCookieName)
		if !ok {
			t.Fatalf("missing %s cookie", auth.AccessCookieName)
		}
		got, err := h.tokens.Parse(acc)
		if err != nil {
			t.Fatalf("Parse access cookie: %v", err)
		}
		if got.UserID != user.ID {
			t.Fatalf("token subject = %s, want %s", got.UserID, user.ID)
		}
		if ref, ok := cookieValueByName(jar, auth.RefreshCookieName); !ok || ref == "" {
			t.Fatalf("missing %s cookie", auth.RefreshCookieName)
		}
	})

	t.Run("a password shorter than the sign-up minimum still signs in", func(t *testing.T) {
		email := uniqueEmail()
		seedPasswordUser(t, h, email, "pw")

		callCtx, _ := auth.WithCookieJarContext(ctx)
		res, err := h.SignIn(callCtx, &api.SignInInput{Email: email, Password: "pw"})
		if err != nil {
			t.Fatalf("SignIn: %v", err)
		}
		if _, ok := res.(*api.User); !ok {
			t.Fatalf("response = %T, want *api.User", res)
		}
	})

	t.Run("wrong password is rejected", func(t *testing.T) {
		email := uniqueEmail()
		seedPasswordUser(t, h, email, "correct-password")

		res, err := h.SignIn(ctx, &api.SignInInput{Email: email, Password: "wrong-password"})
		wantSignInFailure(t, res, err)
	})

	t.Run("unknown email gets the same failure", func(t *testing.T) {
		res, err := h.SignIn(ctx, &api.SignInInput{Email: uniqueEmail(), Password: "whatever"})
		wantSignInFailure(t, res, err)
	})

	t.Run("user without a password (Google only) gets the same failure", func(t *testing.T) {
		email := uniqueEmail()
		_, err := h.queries.CreateUser(ctx, db.CreateUserParams{
			ID:        uuid.New(),
			Name:      uniqueName(),
			Email:     email,
			GoogleSub: pgtype.Text{String: "google-" + uuid.New().String(), Valid: true},
		})
		if err != nil {
			t.Fatalf("CreateUser: %v", err)
		}
		cleanupUserByEmail(t, h, email)

		res, err := h.SignIn(ctx, &api.SignInInput{Email: email, Password: "whatever"})
		wantSignInFailure(t, res, err)
	})

	t.Run("email matching is case-insensitive", func(t *testing.T) {
		base := uniqueEmail()
		lower := "alice." + base
		upper := "ALICE." + base
		user := seedPasswordUser(t, h, lower, "correct-password")

		callCtx, jar := auth.WithCookieJarContext(ctx)
		res, err := h.SignIn(callCtx, &api.SignInInput{Email: "  " + upper + " ", Password: "correct-password"})
		if err != nil {
			t.Fatalf("SignIn: %v", err)
		}
		gotUser, ok := res.(*api.User)
		if !ok {
			t.Fatalf("SignIn result = %#v, want *api.User", res)
		}
		if gotUser.ID != user.ID {
			t.Fatalf("user.ID = %s, want %s", gotUser.ID, user.ID)
		}
		acc, _ := cookieValueByName(jar, auth.AccessCookieName)
		gotClaims, err := h.tokens.Parse(acc)
		if err != nil || gotClaims.UserID != user.ID {
			t.Fatalf("token user = %v (err %v), want %s", gotClaims.UserID, err, user.ID)
		}
	})
}

// The tests below use a fake querier and do not need TEST_DATABASE_URL.

func TestSignInLookupErrors(t *testing.T) {
	ctx := context.Background()

	t.Run("pgx.ErrNoRows is a 401", func(t *testing.T) {
		h := newFakeHandler(t, func(context.Context, string) (db.User, error) {
			return db.User{}, pgx.ErrNoRows
		})
		res, err := h.SignIn(ctx, &api.SignInInput{Email: "a@example.com", Password: "pw"})
		wantSignInFailure(t, res, err)
	})

	t.Run("any other lookup error is returned", func(t *testing.T) {
		boom := errors.New("connection reset")
		h := newFakeHandler(t, func(context.Context, string) (db.User, error) {
			return db.User{}, boom
		})
		res, err := h.SignIn(ctx, &api.SignInInput{Email: "a@example.com", Password: "pw"})
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v, want %v", err, boom)
		}
		if res != nil {
			t.Fatalf("response = %v, want nil", res)
		}
	})
	t.Run("NUL or invalid UTF-8 email returns 401 without querying DB", func(t *testing.T) {
		called := false
		h := newFakeHandler(t, func(context.Context, string) (db.User, error) {
			called = true
			return db.User{}, pgx.ErrNoRows
		})
		for _, email := range []string{"a@example.com\x00", "a@example.com\xff"} {
			res, err := h.SignIn(ctx, &api.SignInInput{Email: email, Password: "pw"})
			wantSignInFailure(t, res, err)
		}
		if called {
			t.Errorf("GetUserByEmail was called for invalid email input")
		}
	})
}

func TestSignInMalformedStoredHash(t *testing.T) {
	h := newFakeHandler(t, func(context.Context, string) (db.User, error) {
		return db.User{
			ID:           uuid.New(),
			PasswordHash: pgtype.Text{String: "not-a-bcrypt-hash", Valid: true},
		}, nil
	})

	res, err := h.SignIn(context.Background(), &api.SignInInput{Email: "a@example.com", Password: "pw"})
	if err == nil {
		t.Fatalf("err = nil, want an error (response %v)", res)
	}
	if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		t.Fatalf("err = %v, must not be a password mismatch", err)
	}
	if res != nil {
		t.Fatalf("response = %v, want nil", res)
	}
}
