package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/httpmw"
)

// seedMeUser inserts a user directly and registers its cleanup.
func seedMeUser(t *testing.T, h *testHandler) db.User {
	t.Helper()
	email := uniqueEmail()
	cleanupUserByEmail(t, h, email)

	u, err := h.queries.CreateUser(context.Background(), db.CreateUserParams{
		ID:           uuid.New(),
		Name:         uniqueName(),
		Email:        email,
		PasswordHash: pgtype.Text{String: "x", Valid: true},
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	return u
}

// meAuthedContext issues a JWT for userID with h.tokens and runs it through
// the real security handler, returning the context ogen would hand to GetMe.
func meAuthedContext(t *testing.T, h *testHandler, userID uuid.UUID) context.Context {
	t.Helper()
	token, err := h.tokens.Issue(userID, 1)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	ctx, err := auth.NewSecurityHandler(h.tokens).HandleCookieAuth(
		context.Background(), api.GetMeOperation, api.CookieAuth{APIKey: token})
	if err != nil {
		t.Fatalf("HandleCookieAuth: %v", err)
	}
	return ctx
}

func TestGetMe(t *testing.T) {
	h := newTestHandler(t)

	t.Run("existing user is returned", func(t *testing.T) {
		u := seedMeUser(t, h)

		res, err := h.GetMe(meAuthedContext(t, h, u.ID))
		if err != nil {
			t.Fatalf("GetMe: %v", err)
		}
		got, ok := res.(*api.User)
		if !ok {
			t.Fatalf("GetMe result = %#v, want *api.User", res)
		}
		if got.ID != u.ID || got.Name != u.Name {
			t.Errorf("user = {%v %q}, want {%v %q}", got.ID, got.Name, u.ID, u.Name)
		}
		if !got.CreatedAt.Equal(u.CreatedAt.Time) {
			t.Errorf("CreatedAt = %v, want %v", got.CreatedAt, u.CreatedAt.Time)
		}
		if !got.UpdatedAt.Equal(u.UpdatedAt.Time) {
			t.Errorf("UpdatedAt = %v, want %v", got.UpdatedAt, u.UpdatedAt.Time)
		}
	})

	t.Run("unknown user is unauthorized", func(t *testing.T) {
		res, err := h.GetMe(meAuthedContext(t, h, uuid.New()))
		if err != nil {
			t.Fatalf("GetMe: %v", err)
		}
		if _, ok := res.(*api.Error); !ok {
			t.Fatalf("GetMe result = %#v, want *api.Error", res)
		}
	})

	t.Run("no user ID in context returns an error", func(t *testing.T) {
		if _, err := h.GetMe(context.Background()); err == nil {
			t.Fatal("GetMe succeeded without user ID in context, want error")
		}
	})
}

func TestGetMeThroughServer(t *testing.T) {
	h := newTestHandler(t)

	srv, err := api.NewServer(h, auth.NewSecurityHandler(h.tokens))
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ts := httptest.NewServer(httpmw.RequestID(srv))
	t.Cleanup(ts.Close)

	get := func(t *testing.T, token string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, ts.URL+"/users/me", nil)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		if token != "" {
			req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: token})
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("Do: %v", err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		return resp
	}

	t.Run("valid token returns the user", func(t *testing.T) {
		u := seedMeUser(t, h)
		token, err := h.tokens.Issue(u.ID, 1)
		if err != nil {
			t.Fatalf("Issue: %v", err)
		}

		resp := get(t, token)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		var body map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		keys := make([]string, 0, len(body))
		for k := range body {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if want := []string{"createdAt", "id", "name", "updatedAt"}; !reflect.DeepEqual(keys, want) {
			t.Errorf("keys = %v, want %v", keys, want)
		}
		if body["id"] != u.ID.String() || body["name"] != u.Name {
			t.Errorf("body = %v, want id %v name %q", body, u.ID, u.Name)
		}
	})

	t.Run("missing access cookie is 401", func(t *testing.T) {
		if got := get(t, "").StatusCode; got != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", got)
		}
	})

	t.Run("invalid token is 401", func(t *testing.T) {
		if got := get(t, "not-a-jwt").StatusCode; got != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", got)
		}
	})

	t.Run("valid token for a deleted user is 401", func(t *testing.T) {
		token, err := h.tokens.Issue(uuid.New(), 1)
		if err != nil {
			t.Fatalf("Issue: %v", err)
		}
		resp := get(t, token)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", resp.StatusCode)
		}
		var body map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		wantReqID := resp.Header.Get(httpmw.RequestIDHeader)
		if wantReqID == "" {
			t.Fatalf("missing %s header", httpmw.RequestIDHeader)
		}
		if body["message"] != meUnauthorizedMessage || body["code"] != errCodeUnauthorized || body["requestId"] != wantReqID {
			t.Errorf("body = %v, want message=%q code=%q requestId=%q", body, meUnauthorizedMessage, errCodeUnauthorized, wantReqID)
		}
	})
}
