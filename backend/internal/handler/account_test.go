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
	"github.com/travail/vellichor/backend/internal/googleauth"
	"github.com/travail/vellichor/backend/internal/httpmw"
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

func authedSessionWithJar(t *testing.T, h *testHandler, userID uuid.UUID, version int32, sessionID uuid.UUID, op api.OperationName) (context.Context, *auth.CookieJar) {
	t.Helper()
	token, err := h.tokens.IssueSession(userID, version, sessionID)
	if err != nil {
		t.Fatalf("IssueSession: %v", err)
	}
	sec := auth.NewSecurityHandler(h.tokens, auth.WithTokenVersionChecker(h.store))
	ctx, err := sec.HandleCookieAuth(context.Background(), op, api.CookieAuth{APIKey: token})
	if err != nil {
		t.Fatalf("HandleCookieAuth: %v", err)
	}
	return auth.WithCookieJarContext(ctx)
}

func TestLinkAndUnlinkGoogle(t *testing.T) {
	h := newTestHandler(t)
	ctx := context.Background()

	u, pw := seedAccountPasswordUser(t, h, "link-google-password-123")
	other := seedGoogleOnlyUser(t, h)

	// 501 when Google is not enabled.
	lCtx, _ := authedWithJar(t, h, u.ID, api.LinkGoogleOperation)
	res501, err := h.LinkGoogle(lCtx, &api.GoogleCallbackInput{Code: "c", State: api.NewOptString("s")})
	if err != nil {
		t.Fatalf("LinkGoogle 501: %v", err)
	}
	if _, ok := res501.(*api.LinkGoogleNotImplemented); !ok {
		t.Fatalf("got %#v, want *api.LinkGoogleNotImplemented", res501)
	}

	sub := "sub-" + uuid.New().String()
	enableGoogle(t, h, profileProvider(googleauth.Profile{
		Sub:           sub,
		Email:         "different-" + u.Email,
		EmailVerified: true,
	}))

	// Link with verified different email succeeds and clears OAuth state cookie.
	state, nonce := validState(t, h)
	lCtx, jar := authedWithJar(t, h, u.ID, api.LinkGoogleOperation)
	lCtx = auth.WithRequestCookieContext(lCtx, map[string]string{auth.OAuthStateCookieName: nonce})
	okRes, err := h.LinkGoogle(lCtx, &api.GoogleCallbackInput{Code: "code-1", State: api.NewOptString(state)})
	if err != nil {
		t.Fatalf("LinkGoogle ok: %v", err)
	}
	acc, ok := okRes.(*api.Account)
	if !ok {
		t.Fatalf("got %#v, want *api.Account", okRes)
	}
	if !acc.HasGoogle || acc.Email != u.Email {
		t.Errorf("linked account = %+v, want hasGoogle=true email=%q", acc, u.Email)
	}
	if val, ok := cookieValueByName(jar, auth.OAuthStateCookieName); !ok || val != "" {
		t.Errorf("expected cleared oauth state cookie, got (%q, %v)", val, ok)
	}

	// Idempotent re-link with same sub returns 200.
	state2, nonce2 := validState(t, h)
	lCtx2, _ := authedWithJar(t, h, u.ID, api.LinkGoogleOperation)
	lCtx2 = auth.WithRequestCookieContext(lCtx2, map[string]string{auth.OAuthStateCookieName: nonce2})
	idemRes, err := h.LinkGoogle(lCtx2, &api.GoogleCallbackInput{Code: "code-2", State: api.NewOptString(state2)})
	if err != nil {
		t.Fatalf("LinkGoogle idempotent: %v", err)
	}
	if _, ok := idemRes.(*api.Account); !ok {
		t.Fatalf("got %#v, want *api.Account", idemRes)
	}

	// Linking another user's sub fails with 409.
	enableGoogle(t, h, profileProvider(googleauth.Profile{
		Sub:           other.GoogleSub.String,
		Email:         other.Email,
		EmailVerified: true,
	}))
	u2, _ := seedAccountPasswordUser(t, h, "link-conflict-pw-123")
	state3, nonce3 := validState(t, h)
	lCtx3, jar3 := authedWithJar(t, h, u2.ID, api.LinkGoogleOperation)
	lCtx3 = auth.WithRequestCookieContext(lCtx3, map[string]string{auth.OAuthStateCookieName: nonce3})
	confRes, err := h.LinkGoogle(lCtx3, &api.GoogleCallbackInput{Code: "code-3", State: api.NewOptString(state3)})
	if err != nil {
		t.Fatalf("LinkGoogle conflict: %v", err)
	}
	if _, ok := confRes.(*api.LinkGoogleConflict); !ok {
		t.Fatalf("got %#v, want *api.LinkGoogleConflict", confRes)
	}
	if val, ok := cookieValueByName(jar3, auth.OAuthStateCookieName); !ok || val != "" {
		t.Errorf("expected cleared oauth state cookie on 409, got (%q, %v)", val, ok)
	}

	// Unverified email fails with 400.
	enableGoogle(t, h, profileProvider(googleauth.Profile{
		Sub:           "unverified-" + uuid.New().String(),
		Email:         "unverified@example.com",
		EmailVerified: false,
	}))
	state4, nonce4 := validState(t, h)
	lCtx4, _ := authedWithJar(t, h, u2.ID, api.LinkGoogleOperation)
	lCtx4 = auth.WithRequestCookieContext(lCtx4, map[string]string{auth.OAuthStateCookieName: nonce4})
	badRes, err := h.LinkGoogle(lCtx4, &api.GoogleCallbackInput{Code: "code-4", State: api.NewOptString(state4)})
	if err != nil {
		t.Fatalf("LinkGoogle unverified: %v", err)
	}
	if _, ok := badRes.(*api.LinkGoogleBadRequest); !ok {
		t.Fatalf("got %#v, want *api.LinkGoogleBadRequest", badRes)
	}

	// Google-only user cannot unlink (409).
	gCtx, _ := authedWithJar(t, h, other.ID, api.UnlinkGoogleOperation)
	gUnlinkRes, err := h.UnlinkGoogle(gCtx, &api.DeleteGoogleLinkInput{Password: "anything"})
	if err != nil {
		t.Fatalf("UnlinkGoogle google-only: %v", err)
	}
	if _, ok := gUnlinkRes.(*api.UnlinkGoogleConflict); !ok {
		t.Fatalf("got %#v, want *api.UnlinkGoogleConflict", gUnlinkRes)
	}

	// Wrong password returns 403.
	uCtx, _ := authedWithJar(t, h, u.ID, api.UnlinkGoogleOperation)
	forbRes, err := h.UnlinkGoogle(uCtx, &api.DeleteGoogleLinkInput{Password: "wrong"})
	if err != nil {
		t.Fatalf("UnlinkGoogle wrong pw: %v", err)
	}
	if _, ok := forbRes.(*api.UnlinkGoogleForbidden); !ok {
		t.Fatalf("got %#v, want *api.UnlinkGoogleForbidden", forbRes)
	}

	// Valid password unlinks Google and is idempotent.
	unlinkOK, err := h.UnlinkGoogle(uCtx, &api.DeleteGoogleLinkInput{Password: pw})
	if err != nil {
		t.Fatalf("UnlinkGoogle ok: %v", err)
	}
	if _, ok := unlinkOK.(*api.UnlinkGoogleNoContent); !ok {
		t.Fatalf("got %#v, want *api.UnlinkGoogleNoContent", unlinkOK)
	}
	updated, err := h.queries.GetUserByID(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	if updated.GoogleSub.Valid {
		t.Errorf("expected google_sub to be NULL, got %q", updated.GoogleSub.String)
	}
	unlinkIdem, err := h.UnlinkGoogle(uCtx, &api.DeleteGoogleLinkInput{Password: pw})
	if err != nil {
		t.Fatalf("UnlinkGoogle idempotent: %v", err)
	}
	if _, ok := unlinkIdem.(*api.UnlinkGoogleNoContent); !ok {
		t.Fatalf("got %#v, want *api.UnlinkGoogleNoContent", unlinkIdem)
	}
}

func TestSetPasswordAndSessions(t *testing.T) {
	h := newTestHandler(t)
	ctx := context.Background()

	// 1. Google-only user sets initial password.
	gUser := seedGoogleOnlyUser(t, h)
	seedUserVerificationToken(t, h, gUser.ID, "password_reset", "pending-reset-"+uuid.New().String(), time.Now().Add(time.Hour))
	s1 := seedUserRefreshToken(t, h, gUser.ID)
	s2 := seedUserRefreshToken(t, h, gUser.ID)

	setCtx, jar := authedSessionWithJar(t, h, gUser.ID, gUser.TokenVersion, s1.FamilyID, api.SetPasswordOperation)
	setRes, err := h.SetPassword(setCtx, &api.SetPasswordInput{NewPassword: "initial-strong-password-123"})
	if err != nil {
		t.Fatalf("SetPassword initial: %v", err)
	}
	if _, ok := setRes.(*api.SetPasswordNoContent); !ok {
		t.Fatalf("got %#v, want *api.SetPasswordNoContent", setRes)
	}
	if val, ok := cookieValueByName(jar, auth.AccessCookieName); !ok || val == "" {
		t.Errorf("expected refreshed %s cookie, got (%q, %v)", auth.AccessCookieName, val, ok)
	}
	var vtCount int
	_ = h.pool.QueryRow(ctx, "SELECT COUNT(*) FROM verification_tokens WHERE user_id = $1", gUser.ID).Scan(&vtCount)
	if vtCount != 0 {
		t.Errorf("expected pending verification tokens cleared, got %d", vtCount)
	}
	// s2 should be revoked, s1 should remain active.
	var s1Revoked, s2Revoked int
	_ = h.pool.QueryRow(ctx, "SELECT COUNT(*) FROM refresh_tokens WHERE family_id = $1 AND revoked_at IS NULL", s1.FamilyID).Scan(&s1Revoked)
	_ = h.pool.QueryRow(ctx, "SELECT COUNT(*) FROM refresh_tokens WHERE family_id = $1 AND revoked_at IS NULL", s2.FamilyID).Scan(&s2Revoked)
	if s1Revoked != 1 || s2Revoked != 0 {
		t.Errorf("unexpected active counts after SetPassword: s1=%d s2=%d", s1Revoked, s2Revoked)
	}

	// Wrong currentPassword returns 403.
	uAfter, _ := h.queries.GetUserByID(ctx, gUser.ID)
	chgCtx, _ := authedSessionWithJar(t, h, uAfter.ID, uAfter.TokenVersion, s1.FamilyID, api.SetPasswordOperation)
	forbRes, err := h.SetPassword(chgCtx, &api.SetPasswordInput{
		CurrentPassword: api.NewOptString("wrong-password"),
		NewPassword:     "another-strong-password-123",
	})
	if err != nil {
		t.Fatalf("SetPassword wrong current: %v", err)
	}
	if _, ok := forbRes.(*api.SetPasswordForbidden); !ok {
		t.Fatalf("got %#v, want *api.SetPasswordForbidden", forbRes)
	}

	// 2. Sessions management: seed rotated session s3 and active session s4.
	u, _ := seedAccountPasswordUser(t, h, "sessions-password-123")
	metaCtx := httpmw.WithRequestMetadata(ctx, httpmw.RequestMetadata{
		IPAddress: "198.51.100.10",
		UserAgent: "BrowserA/1.0",
	})
	s3Family := uuid.New()
	firstAt := time.Now().Add(-2 * time.Hour)
	_, err = h.pool.Exec(metaCtx,
		"INSERT INTO refresh_tokens (id, family_id, user_id, token_hash, expires_at, consumed_at, created_at, user_agent, ip_address) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)",
		uuid.New(), s3Family, u.ID, crypto.HashToken("old-tok-"+uuid.New().String()), time.Now().Add(time.Hour), time.Now().Add(-time.Hour), firstAt, "OldAgent", "198.51.100.1",
	)
	if err != nil {
		t.Fatalf("insert consumed refresh token: %v", err)
	}
	_, err = h.queries.CreateRefreshToken(metaCtx, db.CreateRefreshTokenParams{
		ID:        uuid.New(),
		FamilyID:  s3Family,
		UserID:    u.ID,
		TokenHash: crypto.HashToken("cur-tok-" + uuid.New().String()),
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
		UserAgent: "BrowserA/2.0",
		IpAddress: "198.51.100.10",
	})
	if err != nil {
		t.Fatalf("CreateRefreshToken s3: %v", err)
	}
	s4 := seedUserRefreshToken(t, h, u.ID)
	s5 := seedUserRefreshToken(t, h, u.ID)

	listCtx, _ := authedSessionWithJar(t, h, u.ID, u.TokenVersion, s3Family, api.ListSessionsOperation)
	listRes, err := h.ListSessions(listCtx)
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	sessions, ok := listRes.(*api.SessionList)
	if !ok {
		t.Fatalf("got %#v, want *api.SessionList", listRes)
	}
	if len(sessions.Sessions) != 3 {
		t.Fatalf("len(sessions) = %d, want 3", len(sessions.Sessions))
	}
	var foundS3 bool
	for _, sess := range sessions.Sessions {
		if sess.ID == s3Family {
			foundS3 = true
			if !sess.IsCurrent || sess.UserAgent != "BrowserA/2.0" || sess.IpAddress != "198.51.100.10" {
				t.Errorf("s3 session = %+v", sess)
			}
			if sess.CreatedAt.After(firstAt.Add(time.Minute)) {
				t.Errorf("s3 CreatedAt = %v, want ~%v (initial login time)", sess.CreatedAt, firstAt)
			}
		}
	}
	if !foundS3 {
		t.Fatal("s3 session not found in ListSessions")
	}

	// Revoke s4 (other session) re-issues access cookie for s3.
	revCtx, revJar := authedSessionWithJar(t, h, u.ID, u.TokenVersion, s3Family, api.RevokeSessionOperation)
	revRes, err := h.RevokeSession(revCtx, api.RevokeSessionParams{ID: s4.FamilyID})
	if err != nil {
		t.Fatalf("RevokeSession s4: %v", err)
	}
	if _, ok := revRes.(*api.RevokeSessionNoContent); !ok {
		t.Fatalf("got %#v, want *api.RevokeSessionNoContent", revRes)
	}
	if val, ok := cookieValueByName(revJar, auth.AccessCookieName); !ok || val == "" {
		t.Errorf("expected re-issued access cookie, got (%q, %v)", val, ok)
	}

	// Revoking already revoked s4 returns 404.
	u2, _ := h.queries.GetUserByID(ctx, u.ID)
	revAgainCtx, _ := authedSessionWithJar(t, h, u2.ID, u2.TokenVersion, s3Family, api.RevokeSessionOperation)
	notFoundRes, err := h.RevokeSession(revAgainCtx, api.RevokeSessionParams{ID: s4.FamilyID})
	if err != nil {
		t.Fatalf("RevokeSession s4 again: %v", err)
	}
	if _, ok := notFoundRes.(*api.RevokeSessionNotFound); !ok {
		t.Fatalf("got %#v, want *api.RevokeSessionNotFound", notFoundRes)
	}

	// RevokeOtherSessions revokes s5 and keeps s3.
	revOtherCtx, revOtherJar := authedSessionWithJar(t, h, u2.ID, u2.TokenVersion, s3Family, api.RevokeOtherSessionsOperation)
	revOtherRes, err := h.RevokeOtherSessions(revOtherCtx)
	if err != nil {
		t.Fatalf("RevokeOtherSessions: %v", err)
	}
	if _, ok := revOtherRes.(*api.RevokeOtherSessionsNoContent); !ok {
		t.Fatalf("got %#v, want *api.RevokeOtherSessionsNoContent", revOtherRes)
	}
	if val, ok := cookieValueByName(revOtherJar, auth.AccessCookieName); !ok || val == "" {
		t.Errorf("expected re-issued access cookie after RevokeOtherSessions, got (%q, %v)", val, ok)
	}
	var s5Active int
	_ = h.pool.QueryRow(ctx, "SELECT COUNT(*) FROM refresh_tokens WHERE family_id = $1 AND revoked_at IS NULL", s5.FamilyID).Scan(&s5Active)
	if s5Active != 0 {
		t.Errorf("expected s5 revoked, active count = %d", s5Active)
	}

	// Revoking current session s3 clears session cookies.
	u3, _ := h.queries.GetUserByID(ctx, u.ID)
	revSelfCtx, revSelfJar := authedSessionWithJar(t, h, u3.ID, u3.TokenVersion, s3Family, api.RevokeSessionOperation)
	revSelfRes, err := h.RevokeSession(revSelfCtx, api.RevokeSessionParams{ID: s3Family})
	if err != nil {
		t.Fatalf("RevokeSession self: %v", err)
	}
	if _, ok := revSelfRes.(*api.RevokeSessionNoContent); !ok {
		t.Fatalf("got %#v, want *api.RevokeSessionNoContent", revSelfRes)
	}
	if val, ok := cookieValueByName(revSelfJar, auth.AccessCookieName); !ok || val != "" {
		t.Errorf("expected cleared access cookie on self revoke, got (%q, %v)", val, ok)
	}
}
