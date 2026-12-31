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
	"github.com/travail/vellichor/backend/internal/crypto"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

func seedAccountPasswordUser(t *testing.T, h *testHandler, password string) (db.User, string) {
	t.Helper()
	email := uniqueEmail()
	cleanupUserByEmail(t, h, email)
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("GenerateFromPassword: %v", err)
	}
	u, err := h.queries.CreateUser(context.Background(), db.CreateUserParams{
		ID:           uuid.New(),
		Name:         uniqueName(),
		Email:        email,
		PasswordHash: pgtype.Text{String: string(hash), Valid: true},
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	return u, password
}

func seedGoogleOnlyUser(t *testing.T, h *testHandler) db.User {
	t.Helper()
	email := uniqueEmail()
	cleanupUserByEmail(t, h, email)
	u, err := h.queries.CreateUser(context.Background(), db.CreateUserParams{
		ID:        uuid.New(),
		Name:      uniqueName(),
		Email:     email,
		GoogleSub: pgtype.Text{String: "google-" + uuid.New().String(), Valid: true},
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	return u
}

func seedUserRefreshToken(t *testing.T, h *testHandler, userID uuid.UUID) db.RefreshToken {
	t.Helper()
	raw, err := auth.GenerateRefreshToken()
	if err != nil {
		t.Fatalf("GenerateRefreshToken: %v", err)
	}
	rt, err := h.queries.CreateRefreshToken(context.Background(), db.CreateRefreshTokenParams{
		ID:        uuid.New(),
		FamilyID:  uuid.New(),
		UserID:    userID,
		TokenHash: crypto.HashToken(raw),
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
	})
	if err != nil {
		t.Fatalf("CreateRefreshToken: %v", err)
	}
	return rt
}

func seedUserVerificationToken(t *testing.T, h *testHandler, userID uuid.UUID, purpose, rawToken string, expiresAt time.Time) db.VerificationToken {
	t.Helper()
	vt, err := h.queries.CreateVerificationToken(context.Background(), db.CreateVerificationTokenParams{
		ID:        uuid.New(),
		TokenHash: crypto.HashToken(rawToken),
		Purpose:   purpose,
		UserID:    pgtype.UUID{Bytes: userID, Valid: true},
		EmailHash: pgtype.Text{},
		ExpiresAt: pgtype.Timestamptz{Time: expiresAt, Valid: true},
	})
	if err != nil {
		t.Fatalf("CreateVerificationToken: %v", err)
	}
	return vt
}

func authedWithJar(t *testing.T, h *testHandler, userID uuid.UUID, op api.OperationName) (context.Context, *auth.CookieJar) {
	t.Helper()
	token, err := h.tokens.Issue(userID, 1)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	ctx, err := auth.NewSecurityHandler(h.tokens).HandleCookieAuth(context.Background(), op, api.CookieAuth{APIKey: token})
	if err != nil {
		t.Fatalf("HandleCookieAuth: %v", err)
	}
	return auth.WithCookieJarContext(ctx)
}

func TestGetMyAccountAndUpdateMe(t *testing.T) {
	h := newTestHandler(t)
	ctx := context.Background()

	u, _ := seedAccountPasswordUser(t, h, "correct-password-123")
	other, _ := seedAccountPasswordUser(t, h, "other-password-123")

	accCtx, _ := authedWithJar(t, h, u.ID, api.GetMyAccountOperation)
	accRes, err := h.GetMyAccount(accCtx)
	if err != nil {
		t.Fatalf("GetMyAccount: %v", err)
	}
	acc, ok := accRes.(*api.Account)
	if !ok {
		t.Fatalf("GetMyAccount = %#v, want *api.Account", accRes)
	}
	if acc.Email != u.Email || !acc.HasPassword || acc.HasGoogle {
		t.Errorf("account = %+v, want email=%q hasPassword=true hasGoogle=false", acc, u.Email)
	}

	// Idempotent update with current name succeeds.
	updCtx, _ := authedWithJar(t, h, u.ID, api.UpdateMeOperation)
	sameRes, err := h.UpdateMe(updCtx, &api.UpdateUsernameInput{Name: u.Name})
	if err != nil {
		t.Fatalf("UpdateMe same: %v", err)
	}
	if got, ok := sameRes.(*api.User); !ok || got.Name != u.Name {
		t.Fatalf("UpdateMe same = %#v, want *api.User(%q)", sameRes, u.Name)
	}

	// Conflict with another user's name returns 409.
	conflictRes, err := h.UpdateMe(updCtx, &api.UpdateUsernameInput{Name: other.Name})
	if err != nil {
		t.Fatalf("UpdateMe conflict: %v", err)
	}
	conflictGot, ok := conflictRes.(*api.UpdateMeConflict)
	if !ok {
		t.Fatalf("UpdateMe conflict = %#v, want *api.UpdateMeConflict", conflictRes)
	}
	if !conflictGot.Code.Set || conflictGot.Code.Value != errCodeConflict {
		t.Errorf("UpdateMe conflict code = %+v, want %q", conflictGot.Code, errCodeConflict)
	}

	// Valid new name updates DB and updatedAt.
	newName := uniqueName()
	okRes, err := h.UpdateMe(updCtx, &api.UpdateUsernameInput{Name: newName})
	if err != nil {
		t.Fatalf("UpdateMe ok: %v", err)
	}
	got, ok := okRes.(*api.User)
	if !ok || got.Name != newName {
		t.Fatalf("UpdateMe ok = %#v, want *api.User(%q)", okRes, newName)
	}
	reloaded, err := h.queries.GetUserByID(ctx, u.ID)
	if err != nil || reloaded.Name != newName {
		t.Fatalf("reloaded user = (%v, %v), want name %q", reloaded, err, newName)
	}
}

func TestEmailChangeFlowAndCrossPurposeProtection(t *testing.T) {
	h := newTestHandler(t)
	ctx := context.Background()

	u, pw := seedAccountPasswordUser(t, h, "correct-password-123")
	other, _ := seedAccountPasswordUser(t, h, "other-password-123")
	rt := seedUserRefreshToken(t, h, u.ID)

	// Wrong password returns 403 (not 401).
	reqCtx, _ := authedWithJar(t, h, u.ID, api.RequestEmailChangeOperation)
	forbRes, err := h.RequestEmailChange(reqCtx, &api.EmailChangeRequestInput{
		NewEmail: uniqueEmail(),
		Password: api.NewOptString("wrong-password"),
	})
	if err != nil {
		t.Fatalf("RequestEmailChange wrong pw: %v", err)
	}
	if _, ok := forbRes.(*api.RequestEmailChangeForbidden); !ok {
		t.Fatalf("got %#v, want *api.RequestEmailChangeForbidden", forbRes)
	}

	// Requesting an already-used email returns 204 without creating a token to prevent enumeration.
	dupRes, err := h.RequestEmailChange(reqCtx, &api.EmailChangeRequestInput{
		NewEmail: other.Email,
		Password: api.NewOptString(pw),
	})
	if err != nil {
		t.Fatalf("RequestEmailChange existing email: %v", err)
	}
	if _, ok := dupRes.(*api.RequestEmailChangeNoContent); !ok {
		t.Fatalf("got %#v, want *api.RequestEmailChangeNoContent", dupRes)
	}
	var afterDupCount int
	if err := h.pool.QueryRow(ctx, "SELECT COUNT(*) FROM verification_tokens WHERE user_id = $1 AND purpose = 'email_change'", u.ID).Scan(&afterDupCount); err != nil {
		t.Fatalf("count email_change tokens after duplicate: %v", err)
	}
	if afterDupCount != 0 {
		t.Errorf("expected 0 email_change tokens before non-duplicate request, got %d", afterDupCount)
	}

	// Request email change twice and verify the earlier email_change token is replaced.
	newEmail := uniqueEmail()
	cleanupUserByEmail(t, h, newEmail)
	for i := 0; i < 2; i++ {
		okReq, err := h.RequestEmailChange(reqCtx, &api.EmailChangeRequestInput{
			NewEmail: newEmail,
			Password: api.NewOptString(pw),
		})
		if err != nil {
			t.Fatalf("RequestEmailChange %d: %v", i+1, err)
		}
		if _, ok := okReq.(*api.RequestEmailChangeNoContent); !ok {
			t.Fatalf("got %#v, want *api.RequestEmailChangeNoContent", okReq)
		}
	}
	var emailChangeCount int
	if err := h.pool.QueryRow(ctx, "SELECT COUNT(*) FROM verification_tokens WHERE user_id = $1 AND purpose = 'email_change'", u.ID).Scan(&emailChangeCount); err != nil {
		t.Fatalf("count email_change tokens: %v", err)
	}
	if emailChangeCount != 1 {
		t.Errorf("expected 1 replaced email_change token, got %d", emailChangeCount)
	}

	// Also seed a pending password_reset token to verify confirm deletes all user tokens.
	resetToken := "pending-reset-" + uuid.New().String()
	seedUserVerificationToken(t, h, u.ID, "password_reset", resetToken, time.Now().Add(time.Hour))

	// Seed a known email_change token so we can redeem it.
	changeToken, err := h.emailCipher.Encrypt(newEmail, crypto.PurposeEmailChange)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	seedUserVerificationToken(t, h, u.ID, "email_change", changeToken, time.Now().Add(time.Hour))

	// Another user cannot confirm this user's token.
	otherCtx, _ := authedWithJar(t, h, other.ID, api.ConfirmEmailChangeOperation)
	otherRes, err := h.ConfirmEmailChange(otherCtx, &api.EmailChangeConfirmInput{Token: changeToken})
	if err != nil {
		t.Fatalf("ConfirmEmailChange other: %v", err)
	}
	if _, ok := otherRes.(*api.ConfirmEmailChangeBadRequest); !ok {
		t.Fatalf("got %#v, want *api.ConfirmEmailChangeBadRequest", otherRes)
	}

	// Password reset token cannot be used for email change.
	confirmCtx, jar := authedWithJar(t, h, u.ID, api.ConfirmEmailChangeOperation)
	wrongPurpose, err := h.ConfirmEmailChange(confirmCtx, &api.EmailChangeConfirmInput{Token: resetToken})
	if err != nil {
		t.Fatalf("ConfirmEmailChange wrong purpose: %v", err)
	}
	if _, ok := wrongPurpose.(*api.ConfirmEmailChangeBadRequest); !ok {
		t.Fatalf("got %#v, want *api.ConfirmEmailChangeBadRequest", wrongPurpose)
	}

	// Confirm email change updates email, deletes all user verification tokens, revokes refresh tokens, and clears cookies.
	confRes, err := h.ConfirmEmailChange(confirmCtx, &api.EmailChangeConfirmInput{Token: changeToken})
	if err != nil {
		t.Fatalf("ConfirmEmailChange: %v", err)
	}
	if _, ok := confRes.(*api.ConfirmEmailChangeNoContent); !ok {
		t.Fatalf("got %#v, want *api.ConfirmEmailChangeNoContent", confRes)
	}

	reloaded, err := h.queries.GetUserByID(ctx, u.ID)
	if err != nil || reloaded.Email != newEmail {
		t.Fatalf("reloaded email = %q (err=%v), want %q", reloaded.Email, err, newEmail)
	}
	if reloaded.TokenVersion != u.TokenVersion+1 {
		t.Errorf("token_version after email change = %d, want %d", reloaded.TokenVersion, u.TokenVersion+1)
	}
	oldJWT, err := h.tokens.Issue(u.ID, u.TokenVersion)
	if err != nil {
		t.Fatalf("Issue old JWT: %v", err)
	}
	sec := auth.NewSecurityHandler(h.tokens, auth.WithTokenVersionChecker(h.store))
	if _, err := sec.HandleCookieAuth(ctx, api.GetMeOperation, api.CookieAuth{APIKey: oldJWT}); err == nil {
		t.Error("HandleCookieAuth with pre-email-change JWT succeeded, want error")
	}
	var tokenCount int
	if err := h.pool.QueryRow(ctx, "SELECT COUNT(*) FROM verification_tokens WHERE user_id = $1", u.ID).Scan(&tokenCount); err != nil {
		t.Fatalf("count tokens: %v", err)
	}
	if tokenCount != 0 {
		t.Errorf("remaining user verification_tokens = %d, want 0", tokenCount)
	}
	var revoked bool
	if err := h.pool.QueryRow(ctx, "SELECT revoked_at IS NOT NULL FROM refresh_tokens WHERE id = $1", rt.ID).Scan(&revoked); err != nil {
		t.Fatalf("check revoked: %v", err)
	}
	if !revoked {
		t.Errorf("refresh token %s should be revoked after email change", rt.ID)
	}
	if val, ok := cookieValueByName(jar, auth.AccessCookieName); !ok || val != "" {
		t.Errorf("expected cleared %s cookie, got (%q, %v)", auth.AccessCookieName, val, ok)
	}
}

func TestPasswordResetFlow(t *testing.T) {
	h := newTestHandler(t)
	ctx := context.Background()

	u, _ := seedAccountPasswordUser(t, h, "old-password-123")
	googleUser := seedGoogleOnlyUser(t, h)
	rt := seedUserRefreshToken(t, h, u.ID)

	// Unknown and Google-only emails return 204 without creating tokens.
	for _, email := range []string{uniqueEmail(), googleUser.Email} {
		res, err := h.RequestPasswordReset(ctx, &api.PasswordResetRequestInput{Email: email})
		if err != nil {
			t.Fatalf("RequestPasswordReset: %v", err)
		}
		if _, ok := res.(*api.RequestPasswordResetNoContent); !ok {
			t.Fatalf("got %#v, want *api.RequestPasswordResetNoContent", res)
		}
	}
	var googleTokens int
	if err := h.pool.QueryRow(ctx, "SELECT COUNT(*) FROM verification_tokens WHERE user_id = $1", googleUser.ID).Scan(&googleTokens); err != nil {
		t.Fatalf("count google tokens: %v", err)
	}
	if googleTokens != 0 {
		t.Errorf("google-only user should have 0 reset tokens, got %d", googleTokens)
	}

	// Request reset for password user creates token; second request replaces it.
	if _, err := h.RequestPasswordReset(ctx, &api.PasswordResetRequestInput{Email: u.Email}); err != nil {
		t.Fatalf("RequestPasswordReset 1: %v", err)
	}
	if _, err := h.RequestPasswordReset(ctx, &api.PasswordResetRequestInput{Email: u.Email}); err != nil {
		t.Fatalf("RequestPasswordReset 2: %v", err)
	}
	var resetCount int
	if err := h.pool.QueryRow(ctx, "SELECT COUNT(*) FROM verification_tokens WHERE user_id = $1 AND purpose = 'password_reset'", u.ID).Scan(&resetCount); err != nil {
		t.Fatalf("count reset tokens: %v", err)
	}
	if resetCount != 1 {
		t.Errorf("expected 1 replaced password_reset token, got %d", resetCount)
	}

	// Seed a pending email_change token and a known password_reset token.
	emailChangeToken, err := h.emailCipher.Encrypt(uniqueEmail(), crypto.PurposeEmailChange)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	seedUserVerificationToken(t, h, u.ID, "email_change", emailChangeToken, time.Now().Add(time.Hour))
	resetToken := "reset-" + uuid.New().String()
	seedUserVerificationToken(t, h, u.ID, "password_reset", resetToken, time.Now().Add(time.Hour))

	// Confirm reset updates password, deletes all user verification tokens, revokes refresh tokens, and clears cookies.
	confCtx, jar := auth.WithCookieJarContext(ctx)
	confRes, err := h.ConfirmPasswordReset(confCtx, &api.PasswordResetConfirmInput{
		Token:    resetToken,
		Password: "brand-new-password-456",
	})
	if err != nil {
		t.Fatalf("ConfirmPasswordReset: %v", err)
	}
	if _, ok := confRes.(*api.ConfirmPasswordResetNoContent); !ok {
		t.Fatalf("got %#v, want *api.ConfirmPasswordResetNoContent", confRes)
	}

	reloaded, err := h.queries.GetUserByID(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(reloaded.PasswordHash.String), []byte("brand-new-password-456")); err != nil {
		t.Errorf("new password did not match stored hash: %v", err)
	}
	if reloaded.TokenVersion != u.TokenVersion+1 {
		t.Errorf("token_version after password reset = %d, want %d", reloaded.TokenVersion, u.TokenVersion+1)
	}
	oldJWT, err := h.tokens.Issue(u.ID, u.TokenVersion)
	if err != nil {
		t.Fatalf("Issue old JWT: %v", err)
	}
	sec := auth.NewSecurityHandler(h.tokens, auth.WithTokenVersionChecker(h.store))
	if _, err := sec.HandleCookieAuth(ctx, api.GetMeOperation, api.CookieAuth{APIKey: oldJWT}); err == nil {
		t.Error("HandleCookieAuth with pre-password-reset JWT succeeded, want error")
	}
	var remaining int
	if err := h.pool.QueryRow(ctx, "SELECT COUNT(*) FROM verification_tokens WHERE user_id = $1", u.ID).Scan(&remaining); err != nil {
		t.Fatalf("count remaining: %v", err)
	}
	if remaining != 0 {
		t.Errorf("expected 0 remaining verification tokens, got %d", remaining)
	}
	var revoked bool
	if err := h.pool.QueryRow(ctx, "SELECT revoked_at IS NOT NULL FROM refresh_tokens WHERE id = $1", rt.ID).Scan(&revoked); err != nil {
		t.Fatalf("check revoked: %v", err)
	}
	if !revoked {
		t.Errorf("refresh token %s should be revoked after password reset", rt.ID)
	}
	if val, ok := cookieValueByName(jar, auth.AccessCookieName); !ok || val != "" {
		t.Errorf("expected cleared %s cookie, got (%q, %v)", auth.AccessCookieName, val, ok)
	}
}

func TestDeleteMeCascadesAndGuards(t *testing.T) {
	h := newTestHandler(t)
	ctx := context.Background()

	// Register shared page and tag cleanups BEFORE creating users so LIFO order
	// deletes users (and their bookmarks/bookmark_tags) before deleting shared rows.
	sharedPage := seedPageWithMeta(t, h.queries, "https://example.com/"+uuid.New().String(), pgtype.Text{String: "Shared", Valid: true}, pgtype.Text{})
	t.Cleanup(func() {
		if _, err := h.pool.Exec(ctx, "DELETE FROM pages WHERE id = $1", sharedPage.ID); err != nil {
			t.Logf("cleanup page %s: %v", sharedPage.ID, err)
		}
	})
	sharedTag, err := h.queries.GetOrCreateTag(ctx, db.GetOrCreateTagParams{
		ID:   uuid.New(),
		Name: "tag-" + uuid.New().String()[:12],
	})
	if err != nil {
		t.Fatalf("GetOrCreateTag: %v", err)
	}
	t.Cleanup(func() {
		if _, err := h.pool.Exec(ctx, "DELETE FROM tags WHERE id = $1", sharedTag.ID); err != nil {
			t.Logf("cleanup tag %s: %v", sharedTag.ID, err)
		}
	})

	u, pw := seedAccountPasswordUser(t, h, "delete-password-123")
	googleUser := seedGoogleOnlyUser(t, h)
	other, _ := seedAccountPasswordUser(t, h, "other-password-123")

	bm, err := h.queries.CreateBookmark(ctx, db.CreateBookmarkParams{
		ID:       uuid.New(),
		UserID:   u.ID,
		PageID:   sharedPage.ID,
		IsPublic: false,
	})
	if err != nil {
		t.Fatalf("CreateBookmark u: %v", err)
	}
	if err := h.queries.CreateBookmarkTag(ctx, db.CreateBookmarkTagParams{
		BookmarkID: bm.ID,
		TagID:      sharedTag.ID,
	}); err != nil {
		t.Fatalf("CreateBookmarkTag u: %v", err)
	}
	otherBm, err := h.queries.CreateBookmark(ctx, db.CreateBookmarkParams{
		ID:       uuid.New(),
		UserID:   other.ID,
		PageID:   sharedPage.ID,
		IsPublic: true,
	})
	if err != nil {
		t.Fatalf("CreateBookmark other: %v", err)
	}
	if err := h.queries.CreateBookmarkTag(ctx, db.CreateBookmarkTagParams{
		BookmarkID: otherBm.ID,
		TagID:      sharedTag.ID,
	}); err != nil {
		t.Fatalf("CreateBookmarkTag other: %v", err)
	}
	seedUserRefreshToken(t, h, u.ID)
	seedUserVerificationToken(t, h, u.ID, "password_reset", "del-reset-"+uuid.New().String(), time.Now().Add(time.Hour))

	// Wrong password returns 403 and preserves user.
	delCtx, jar := authedWithJar(t, h, u.ID, api.DeleteMeOperation)
	forbRes, err := h.DeleteMe(delCtx, &api.DeleteAccountInput{Password: api.NewOptString("wrong")})
	if err != nil {
		t.Fatalf("DeleteMe wrong pw: %v", err)
	}
	forbGot, ok := forbRes.(*api.DeleteMeForbidden)
	if !ok {
		t.Fatalf("got %#v, want *api.DeleteMeForbidden", forbRes)
	}
	if !forbGot.Code.Set || forbGot.Code.Value != errCodeForbidden {
		t.Errorf("DeleteMe forbidden code = %+v, want %q", forbGot.Code, errCodeForbidden)
	}

	// Valid password deletes user and cascades related records; shared page and other user's bookmark remain.
	okRes, err := h.DeleteMe(delCtx, &api.DeleteAccountInput{Password: api.NewOptString(pw)})
	if err != nil {
		t.Fatalf("DeleteMe ok: %v", err)
	}
	if _, ok := okRes.(*api.DeleteMeNoContent); !ok {
		t.Fatalf("got %#v, want *api.DeleteMeNoContent", okRes)
	}
	if _, err := h.queries.GetUserByID(ctx, u.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("user should be deleted, got err=%v", err)
	}
	var userBmCount, otherBmCount int
	_ = h.pool.QueryRow(ctx, "SELECT COUNT(*) FROM bookmarks WHERE id = $1 AND user_id = $2", bm.ID, u.ID).Scan(&userBmCount)
	_ = h.pool.QueryRow(ctx, "SELECT COUNT(*) FROM bookmarks WHERE id = $1 AND user_id = $2", otherBm.ID, other.ID).Scan(&otherBmCount)
	if userBmCount != 0 {
		t.Errorf("user bookmark should be cascade deleted, count = %d", userBmCount)
	}
	if otherBmCount != 1 {
		t.Errorf("other user bookmark should remain, count = %d", otherBmCount)
	}
	var userBmTagCount, sharedTagCount int
	_ = h.pool.QueryRow(ctx, "SELECT COUNT(*) FROM bookmark_tags WHERE bookmark_id = $1", bm.ID).Scan(&userBmTagCount)
	_ = h.pool.QueryRow(ctx, "SELECT COUNT(*) FROM tags WHERE id = $1", sharedTag.ID).Scan(&sharedTagCount)
	if userBmTagCount != 0 {
		t.Errorf("user bookmark_tags should be cascade deleted, count = %d", userBmTagCount)
	}
	if sharedTagCount != 1 {
		t.Errorf("shared tag should remain, count = %d", sharedTagCount)
	}
	var vtCount, rtCount int
	_ = h.pool.QueryRow(ctx, "SELECT COUNT(*) FROM verification_tokens WHERE user_id = $1", u.ID).Scan(&vtCount)
	_ = h.pool.QueryRow(ctx, "SELECT COUNT(*) FROM refresh_tokens WHERE user_id = $1", u.ID).Scan(&rtCount)
	if vtCount != 0 || rtCount != 0 {
		t.Errorf("expected cascaded token cleanup, got vt=%d rt=%d", vtCount, rtCount)
	}
	if val, ok := cookieValueByName(jar, auth.AccessCookieName); !ok || val != "" {
		t.Errorf("expected cleared %s cookie, got (%q, %v)", auth.AccessCookieName, val, ok)
	}

	// Google-only user requires matching confirmName.
	gCtx, _ := authedWithJar(t, h, googleUser.ID, api.DeleteMeOperation)
	badRes, err := h.DeleteMe(gCtx, &api.DeleteAccountInput{ConfirmName: api.NewOptString("wrong-name")})
	if err != nil {
		t.Fatalf("DeleteMe google bad confirmName: %v", err)
	}
	if _, ok := badRes.(*api.DeleteMeBadRequest); !ok {
		t.Fatalf("got %#v, want *api.DeleteMeBadRequest", badRes)
	}
	gOkRes, err := h.DeleteMe(gCtx, &api.DeleteAccountInput{ConfirmName: api.NewOptString(googleUser.Name)})
	if err != nil {
		t.Fatalf("DeleteMe google ok: %v", err)
	}
	if _, ok := gOkRes.(*api.DeleteMeNoContent); !ok {
		t.Fatalf("got %#v, want *api.DeleteMeNoContent", gOkRes)
	}
}
