package googleauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/endpoints"
)

// userInfoURL is Google's OpenID Connect userinfo endpoint, taken from
// https://accounts.google.com/.well-known/openid-configuration.
const userInfoURL = "https://openidconnect.googleapis.com/v1/userinfo"

const (
	// requestTimeout bounds each call to Google when NewProvider builds its
	// own HTTP client, so an unresponsive Google cannot hold a request open.
	requestTimeout = 10 * time.Second
	// maxUserInfoBytes bounds how much of the userinfo response is read.
	maxUserInfoBytes = 1 << 20
)

// ErrInvalidCode means Google rejected the authorization code (expired, already
// used, or not issued for this client).
var ErrInvalidCode = errors.New("googleauth: invalid authorization code")

// Profile is the part of a Google account the sign-in flow uses.
type Profile struct {
	// Sub is Google's stable, never reused account identifier.
	Sub string
	// Email may change over time; Sub is the identity.
	Email string
	// EmailVerified is whether Google has verified Email.
	EmailVerified bool
	Name          string
}

// Provider is the boundary to Google, so tests can replace it with a stub.
type Provider interface {
	// AuthCodeURL returns the Google authorization URL carrying state.
	AuthCodeURL(state string) string
	// Exchange trades an authorization code for the user's profile. It returns
	// ErrInvalidCode when Google rejects the code; any other error is a failure
	// to reach or understand Google.
	Exchange(ctx context.Context, code string) (Profile, error)
}

// Config is what NewProvider needs.
type Config struct {
	ClientID     string
	ClientSecret string
	RedirectURL  string
}

type oauthProvider struct {
	cfg    *oauth2.Config
	client *http.Client
}

// NewProvider returns the Provider that talks to Google. client is used for
// the token exchange and the userinfo request; nil means http.DefaultClient.
func NewProvider(c Config, client *http.Client) Provider {
	if client == nil {
		client = &http.Client{Timeout: requestTimeout}
	}
	return &oauthProvider{
		cfg: &oauth2.Config{
			ClientID:     c.ClientID,
			ClientSecret: c.ClientSecret,
			RedirectURL:  c.RedirectURL,
			// endpoints.Google has the same URLs as the google package's
			// Endpoint but does not pull in that package's cloud dependencies.
			Endpoint: endpoints.Google,
			Scopes:   []string{"openid", "email", "profile"},
		},
		client: client,
	}
}

func (p *oauthProvider) AuthCodeURL(state string) string {
	return p.cfg.AuthCodeURL(state)
}

func (p *oauthProvider) Exchange(ctx context.Context, code string) (Profile, error) {
	ctx = context.WithValue(ctx, oauth2.HTTPClient, p.client)
	token, err := p.cfg.Exchange(ctx, code)
	if err != nil {
		var rerr *oauth2.RetrieveError
		if errors.As(err, &rerr) && rerr.Response != nil && rerr.Response.StatusCode == http.StatusBadRequest {
			// Google answers 400 for a bad code but also for a misconfigured
			// client (for example redirect_uri_mismatch). Callers only see
			// "invalid code", so log the reason for the operator. ErrorCode is
			// Google's short error name, never a secret.
			slog.WarnContext(ctx, "googleauth: token exchange rejected", "error_code", rerr.ErrorCode)
			return Profile{}, ErrInvalidCode
		}
		return Profile{}, fmt.Errorf("googleauth: exchange code: %w", err)
	}

	resp, err := p.cfg.Client(ctx, token).Get(userInfoURL)
	if err != nil {
		return Profile{}, fmt.Errorf("googleauth: userinfo: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return Profile{}, fmt.Errorf("googleauth: userinfo: unexpected status %d", resp.StatusCode)
	}

	var info struct {
		Sub           string   `json:"sub"`
		Email         string   `json:"email"`
		EmailVerified flexBool `json:"email_verified"`
		Name          string   `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxUserInfoBytes)).Decode(&info); err != nil {
		return Profile{}, fmt.Errorf("googleauth: decode userinfo: %w", err)
	}
	if info.Sub == "" {
		return Profile{}, errors.New("googleauth: userinfo has no sub")
	}
	return Profile{Sub: info.Sub, Email: info.Email, EmailVerified: bool(info.EmailVerified), Name: info.Name}, nil
}

// flexBool decodes email_verified, which Google's documentation shows as a
// JSON boolean in some places and as the string "true" in others. Anything
// that is not clearly true is false, which is the safe direction.
type flexBool bool

func (b *flexBool) UnmarshalJSON(data []byte) error {
	switch string(data) {
	case "true", `"true"`:
		*b = true
	default:
		*b = false
	}
	return nil
}
