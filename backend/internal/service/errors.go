// Package service implements the application business logic, validation, and
// transaction boundaries independently from HTTP/OpenAPI transport types.
package service

import (
	"errors"

	"github.com/google/uuid"
)

var (
	// ErrInvalidInput indicates a request failed domain validation.
	ErrInvalidInput = errors.New("invalid input")
	// ErrConflict indicates a uniqueness conflict.
	ErrConflict = errors.New("conflict")
	// ErrBookmarkNotFound indicates the bookmark does not exist or belongs to another user.
	ErrBookmarkNotFound = errors.New("bookmark not found")
	// ErrTagNotFound indicates the tag does not exist or is not used by the caller.
	ErrTagNotFound = errors.New("tag not found")
	// ErrBookmarkAlreadyExists indicates the user already bookmarked the URL.
	ErrBookmarkAlreadyExists = errors.New("url already bookmarked")
	// ErrURLImmutable indicates an update tried to change a bookmark's URL.
	ErrURLImmutable = errors.New("url cannot be changed")
	// ErrUserNotFound indicates the requested user does not exist.
	ErrUserNotFound = errors.New("user not found")
	// ErrInvalidToken indicates a signup verification token is missing or expired.
	ErrInvalidToken = errors.New("invalid or expired token")
	// ErrInvalidCredentials indicates email/password sign-in failed.
	ErrInvalidCredentials = errors.New("invalid email or password")
	// ErrInvalidPassword indicates password re-authentication failed for an authenticated user.
	ErrInvalidPassword = errors.New("invalid password")
	// ErrGoogleNotEnabled indicates Google sign-in has not been configured.
	ErrGoogleNotEnabled = errors.New("google sign-in not enabled")
	// ErrInvalidOAuthState indicates the OAuth2 state token is invalid or already consumed.
	ErrInvalidOAuthState = errors.New("invalid state")
	// ErrInvalidOAuthCode indicates the OAuth2 authorization code was rejected.
	ErrInvalidOAuthCode = errors.New("invalid authorization code")
	// ErrGoogleRejected indicates the Google account cannot sign in.
	ErrGoogleRejected = errors.New("unable to sign in with this Google account")
	// ErrSessionNotFound indicates the active session does not exist or belongs to another user.
	ErrSessionNotFound = errors.New("session not found")
)

// MessageError carries a user-facing message while matching a sentinel error
// via errors.Is.
type MessageError struct {
	Sentinel error
	Message  string
}

func (e *MessageError) Error() string { return e.Message }

func (e *MessageError) Unwrap() error { return e.Sentinel }

// BookmarkAlreadyExistsError wraps ErrBookmarkAlreadyExists and carries the
// existing bookmark ID when it could be looked up after the conflict.
type BookmarkAlreadyExistsError struct {
	ExistingBookmarkID uuid.UUID
}

func (e *BookmarkAlreadyExistsError) Error() string { return ErrBookmarkAlreadyExists.Error() }

func (e *BookmarkAlreadyExistsError) Unwrap() error { return ErrBookmarkAlreadyExists }

func invalidInput(msg string) error {
	return &MessageError{Sentinel: ErrInvalidInput, Message: msg}
}

func conflict(msg string) error {
	return &MessageError{Sentinel: ErrConflict, Message: msg}
}
