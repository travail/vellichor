// Package config reads the server's configuration from the environment.
//
// FromEnv returns the configuration as a value for main to pass on; nothing
// here is stored in a package variable or read in init.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"

	"github.com/travail/vellichor/backend/internal/crypto"
)

// DefaultServerAddr is the listen address used when SERVER_ADDR is unset.
const DefaultServerAddr = ":8080"

// Environment variables read by FromEnv.
const (
	EnvDatabaseURL    = "DATABASE_URL"
	EnvJWTSecret      = "JWT_SECRET"
	EnvEmailCipherKey = "EMAIL_CIPHER_KEY"
	EnvServerAddr     = "SERVER_ADDR"
	EnvStaticDir      = "STATIC_DIR"

	EnvGoogleClientID     = "GOOGLE_CLIENT_ID"
	EnvGoogleClientSecret = "GOOGLE_CLIENT_SECRET"
	EnvGoogleRedirectURL  = "GOOGLE_REDIRECT_URL"
)

// Google is the Google sign-in client configuration. The three variables are
// optional as a group: all unset means Google sign-in is disabled.
type Google struct {
	ClientID     string
	ClientSecret string
	RedirectURL  string
}

// Enabled reports whether Google sign-in is configured.
func (g Google) Enabled() bool {
	return g.ClientID != ""
}

// Config is everything the server reads from its environment.
type Config struct {
	DatabaseURL string

	// JWTSecret is the value of JWT_SECRET taken as-is: its characters are
	// the key bytes, and it is not base64-decoded, although .env.example
	// describes it as base64-encoded.
	JWTSecret []byte

	// EmailCipherKey is EMAIL_CIPHER_KEY after base64 decoding. It is always
	// crypto.KeySize bytes long.
	EmailCipherKey []byte

	ServerAddr string

	// StaticDir is the optional directory of built frontend assets to serve.
	// When empty, only the /api/ routes are served.
	StaticDir string

	// Google is zero when Google sign-in is not configured.
	Google Google
}

// FromEnv reads the configuration through getenv, which is os.Getenv in the
// command and a map lookup in tests.
//
// Every fault found is reported, not just the first, so that an environment
// wrong in several places can be fixed in one pass. Messages name the
// variable but never include its value, since JWT_SECRET and
// EMAIL_CIPHER_KEY are secrets.
func FromEnv(getenv func(string) string) (Config, error) {
	cfg := Config{
		ServerAddr: getenv(EnvServerAddr),
		StaticDir:  getenv(EnvStaticDir),
	}
	if cfg.ServerAddr == "" {
		cfg.ServerAddr = DefaultServerAddr
	}

	var errs []error

	// Whether the string names a reachable database is left to pgxpool.New,
	// which accepts both URL and key=value DSNs.
	if cfg.DatabaseURL = getenv(EnvDatabaseURL); cfg.DatabaseURL == "" {
		errs = append(errs, required(EnvDatabaseURL))
	}

	if secret := getenv(EnvJWTSecret); secret == "" {
		errs = append(errs, required(EnvJWTSecret))
	} else {
		cfg.JWTSecret = []byte(secret)
	}

	key, err := parseEmailCipherKey(getenv(EnvEmailCipherKey))
	if err != nil {
		errs = append(errs, err)
	}
	cfg.EmailCipherKey = key

	google, err := parseGoogle(getenv)
	if err != nil {
		errs = append(errs, err)
	}
	cfg.Google = google

	return cfg, errors.Join(errs...)
}

// parseGoogle reads the optional Google variables. All three unset disables
// Google sign-in; a partial set is a configuration mistake and is reported.
// The error never contains a value.
func parseGoogle(getenv func(string) string) (Google, error) {
	g := Google{
		ClientID:     getenv(EnvGoogleClientID),
		ClientSecret: getenv(EnvGoogleClientSecret),
		RedirectURL:  getenv(EnvGoogleRedirectURL),
	}
	if g == (Google{}) {
		return Google{}, nil
	}

	var errs []error
	for _, v := range []struct{ name, value string }{
		{EnvGoogleClientID, g.ClientID},
		{EnvGoogleClientSecret, g.ClientSecret},
		{EnvGoogleRedirectURL, g.RedirectURL},
	} {
		if v.value == "" {
			errs = append(errs, fmt.Errorf("%s is required when other GOOGLE_* variables are set", v.name))
		}
	}
	if g.RedirectURL != "" {
		if u, err := url.Parse(g.RedirectURL); err != nil || u.Scheme == "" || u.Host == "" {
			errs = append(errs, fmt.Errorf("%s: must be an absolute URL with a scheme and host", EnvGoogleRedirectURL))
		}
	}
	if len(errs) > 0 {
		return Google{}, errors.Join(errs...)
	}
	return g, nil
}

// parseEmailCipherKey decodes the base64 key and checks its length. The
// error never contains the input.
func parseEmailCipherKey(s string) ([]byte, error) {
	if s == "" {
		return nil, required(EnvEmailCipherKey)
	}
	key, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("%s: not valid base64: %w", EnvEmailCipherKey, err)
	}
	if len(key) != crypto.KeySize {
		return nil, fmt.Errorf("%s: must decode to %d bytes, got %d", EnvEmailCipherKey, crypto.KeySize, len(key))
	}
	return key, nil
}

func required(name string) error {
	return fmt.Errorf("%s is required", name)
}
