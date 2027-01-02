package service

import (
	"net/url"
	"time"

	"github.com/google/uuid"
)

// Page is a bookmarked web page with optional fetched metadata.
type Page struct {
	ID          uuid.UUID
	URL         url.URL
	Title       *string
	Description *string
	FaviconURL  *url.URL
	MetaStatus  string
}

// Tag is a bookmark tag.
type Tag struct {
	ID        uuid.UUID
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ManagedTag is a tag paired with the number of the caller's bookmarks using it.
type ManagedTag struct {
	ID            uuid.UUID
	Name          string
	BookmarkCount int64
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// TagSort controls ordering for managed tag lists.
type TagSort string

const (
	// TagSortName sorts tags by name ascending.
	TagSortName TagSort = "name"
	// TagSortCount sorts tags by bookmark count descending, then name ascending.
	TagSortCount TagSort = "count"
)

// Bookmark is a user's bookmark joined with its page and tags.
type Bookmark struct {
	ID                uuid.UUID
	Page              Page
	Tags              []Tag
	Rate              *int
	Note              *string
	CustomTitle       *string
	CustomDescription *string
	IsPublic          bool
	ReadAt            *time.Time
	ArchivedAt        *time.Time
	IsPinned          bool
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// BookmarkList is a single page of bookmarks with the total matching count.
type BookmarkList struct {
	Items []Bookmark
	Total int
}

// BookmarkInput represents the fields for creating or updating a bookmark.
type BookmarkInput struct {
	URL               url.URL
	Tags              []string
	Rate              *int
	Note              *string
	CustomTitle       *string
	CustomDescription *string
	IsPublic          bool
}

// BookmarkStatusInput holds optional partial updates for a bookmark's reading
// queue status. At least one field must be non-nil.
type BookmarkStatusInput struct {
	IsRead     *bool
	IsArchived *bool
	IsPinned   *bool
}

// ListBookmarksParams holds optional filters and pagination for listing a
// user's own bookmarks. It uses a struct so cursor fields can be added later
// without breaking callers.
type ListBookmarksParams struct {
	Q          *string
	Tag        *string
	Tags       []string
	TagMode    string
	Untagged   *bool
	MinRate    *int
	IsPublic   *bool
	IsRead     *bool
	IsArchived *bool
	IsPinned   *bool
	MetaStatus *string
	Domain     *string
	Sort       string
	Page       int
	Limit      int
}

// ListPublicBookmarksParams holds pagination for listing a user's public
// bookmarks.
type ListPublicBookmarksParams struct {
	Username string
	Page     int
	Limit    int
}

// User is the public representation of an authenticated user.
type User struct {
	ID        uuid.UUID
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Account carries private account details for the authenticated user.
type Account struct {
	ID          uuid.UUID
	Name        string
	Email       string
	HasPassword bool
	HasGoogle   bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// SessionTokens carries the freshly issued access and refresh tokens for the
// handler layer to write into HttpOnly cookies.
type SessionTokens struct {
	AccessToken  string
	RefreshToken string
}

// SessionResult pairs the authenticated user with newly issued session tokens.
type SessionResult struct {
	User   User
	Tokens SessionTokens
}

// RefreshOutcome distinguishes whether the handler should clear session cookies
// when a refresh attempt is unauthorized.
type RefreshOutcome int

const (
	// RefreshRotated means the refresh token was rotated successfully.
	RefreshRotated RefreshOutcome = iota
	// RefreshUnauthorizedClear means the refresh failed (missing, expired,
	// revoked, reused, or user deleted) and session cookies must be cleared.
	RefreshUnauthorizedClear
	// RefreshUnauthorizedKeep means a concurrent request won the rotation, so
	// session cookies must not be overwritten or cleared.
	RefreshUnauthorizedKeep
)

// RefreshResult is returned by AuthService.RefreshSession.
type RefreshResult struct {
	Outcome RefreshOutcome
	User    User
	Tokens  SessionTokens
}

// Session represents an active login session (refresh token family).
type Session struct {
	ID           uuid.UUID
	UserAgent    string
	IPAddress    string
	CreatedAt    time.Time
	LastActiveAt time.Time
	ExpiresAt    time.Time
	IsCurrent    bool
}

// SessionUpdateResult describes how the handler should update session cookies
// after an action that bumps token_version or revokes sessions.
type SessionUpdateResult struct {
	NewAccessToken string
	ClearCookies   bool
}
