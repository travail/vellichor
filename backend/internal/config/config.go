// Package config reads the server's configuration from the environment.
//
// FromEnv returns the configuration as a value for main to pass on; nothing
// here is stored in a package variable or read in init.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/crypto"
)

// MinSecretKeySize is the minimum decoded byte length for HMAC signing keys
// (JWT_SECRET and OAUTH_STATE_SECRET).
const MinSecretKeySize = 32

// DefaultServerAddr is the listen address used when SERVER_ADDR is unset.
const DefaultServerAddr = ":8080"

// DefaultTrustedProxyHops is the default number of trusted reverse proxy hops
// when TRUSTED_PROXY_HOPS is unset.
const DefaultTrustedProxyHops = 1

// Environment variables read by FromEnv.
const (
	EnvDatabaseURL        = "DATABASE_URL"
	EnvJWTSecret          = "JWT_SECRET"
	EnvJWTKeyID           = "JWT_KEY_ID"
	EnvJWTPreviousSecrets = "JWT_PREVIOUS_SECRETS"
	EnvOAuthStateSecret   = "OAUTH_STATE_SECRET"
	EnvEmailCipherKey     = "EMAIL_CIPHER_KEY"
	EnvServerAddr         = "SERVER_ADDR"
	EnvMetricsAddr        = "METRICS_ADDR"
	EnvStaticDir          = "STATIC_DIR"
	EnvCookieSecure       = "COOKIE_SECURE"
	EnvAllowedOrigins     = "ALLOWED_ORIGINS"
	EnvTrustProxy         = "TRUST_PROXY"
	EnvTrustedProxyHops   = "TRUSTED_PROXY_HOPS"
	EnvPageMetaDisabled   = "PAGEMETA_DISABLED"

	EnvDBMaxConns          = "DB_MAX_CONNS"
	EnvDBMinConns          = "DB_MIN_CONNS"
	EnvDBMaxConnLifetime   = "DB_MAX_CONN_LIFETIME"
	EnvDBMaxConnIdleTime   = "DB_MAX_CONN_IDLE_TIME"
	EnvDBHealthCheckPeriod = "DB_HEALTH_CHECK_PERIOD"

	EnvGoogleClientID     = "GOOGLE_CLIENT_ID"
	EnvGoogleClientSecret = "GOOGLE_CLIENT_SECRET"
	EnvGoogleRedirectURL  = "GOOGLE_REDIRECT_URL"
)

// DBPool holds optional pgxpool tuning parameters. Zero values leave the
// corresponding pgxpool defaults unchanged.
type DBPool struct {
	MaxConns          int32
	MinConns          int32
	MaxConnLifetime   time.Duration
	MaxConnIdleTime   time.Duration
	HealthCheckPeriod time.Duration
}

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

	// JWTSecret is JWT_SECRET after base64 decoding. It is at least
	// MinSecretKeySize bytes long.
	JWTSecret []byte

	// JWTKeyID is the kid header value for newly issued access JWTs.
	// It defaults to auth.DefaultKeyID when JWT_KEY_ID is unset.
	JWTKeyID string

	// JWTPreviousKeys maps retired kid values to their decoded HMAC secrets
	// for verification-only key rotation.
	JWTPreviousKeys map[string][]byte

	// OAuthStateSecret is OAUTH_STATE_SECRET after base64 decoding. It is
	// required (at least MinSecretKeySize bytes) when Google sign-in is enabled.
	OAuthStateSecret []byte

	// EmailCipherKey is EMAIL_CIPHER_KEY after base64 decoding. It is always
	// crypto.KeySize bytes long.
	EmailCipherKey []byte

	ServerAddr string

	// MetricsAddr is the optional listen address for the Prometheus /metrics
	// server (for example "127.0.0.1:9090"). Empty disables the listener.
	MetricsAddr string

	// DBPool holds optional pgxpool tuning parameters.
	DBPool DBPool

	// StaticDir is the optional directory of built frontend assets to serve.
	// When empty, only the /api/ routes are served.
	StaticDir string

	// CookieSecure controls the Secure attribute on session cookies. It
	// defaults to true so misconfigured production deployments fail closed.
	CookieSecure bool

	// AllowedOrigins is an optional list of allowed origins for CSRF checks.
	// When empty, only same-origin requests matching the request's origin are allowed.
	AllowedOrigins []string

	// TrustProxy allows reading client IP from X-Forwarded-For and scheme from
	// X-Forwarded-Proto. Defaults to false.
	TrustProxy bool

	// TrustedProxyHops is the number of trusted reverse proxy hops counted from
	// the right side of X-Forwarded-For when TrustProxy is true. Defaults to 1.
	TrustedProxyHops int

	// PageMetaDisabled disables the background page metadata fetcher worker.
	// Defaults to false.
	PageMetaDisabled bool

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

	jwtSecret, err := parseBase64KeyMin(EnvJWTSecret, getenv(EnvJWTSecret), MinSecretKeySize)
	if err != nil {
		errs = append(errs, err)
	}
	cfg.JWTSecret = jwtSecret

	jwtKeyID, err := parseJWTKeyID(EnvJWTKeyID, getenv(EnvJWTKeyID), auth.DefaultKeyID)
	if err != nil {
		errs = append(errs, err)
	}
	cfg.JWTKeyID = jwtKeyID

	jwtPreviousKeys, err := parseJWTPreviousSecrets(EnvJWTPreviousSecrets, getenv(EnvJWTPreviousSecrets), cfg.JWTKeyID, MinSecretKeySize)
	if err != nil {
		errs = append(errs, err)
	}
	cfg.JWTPreviousKeys = jwtPreviousKeys

	key, err := parseBase64KeyExact(EnvEmailCipherKey, getenv(EnvEmailCipherKey), crypto.KeySize)
	if err != nil {
		errs = append(errs, err)
	}
	cfg.EmailCipherKey = key

	cookieSecure, err := parseBoolDefault(EnvCookieSecure, getenv(EnvCookieSecure), true)
	if err != nil {
		errs = append(errs, err)
	}
	cfg.CookieSecure = cookieSecure

	trustProxy, err := parseBoolDefault(EnvTrustProxy, getenv(EnvTrustProxy), false)
	if err != nil {
		errs = append(errs, err)
	}
	cfg.TrustProxy = trustProxy

	trustedProxyHops, err := parsePositiveIntDefault(EnvTrustedProxyHops, getenv(EnvTrustedProxyHops), DefaultTrustedProxyHops)
	if err != nil {
		errs = append(errs, err)
	}
	cfg.TrustedProxyHops = trustedProxyHops

	pageMetaDisabled, err := parseBoolDefault(EnvPageMetaDisabled, getenv(EnvPageMetaDisabled), false)
	if err != nil {
		errs = append(errs, err)
	}
	cfg.PageMetaDisabled = pageMetaDisabled

	cfg.AllowedOrigins = parseOrigins(getenv(EnvAllowedOrigins))

	if metricsAddr := strings.TrimSpace(getenv(EnvMetricsAddr)); metricsAddr != "" {
		if _, _, err := net.SplitHostPort(metricsAddr); err != nil {
			errs = append(errs, fmt.Errorf("%s: must be a valid host:port address", EnvMetricsAddr))
		} else {
			cfg.MetricsAddr = metricsAddr
		}
	}

	dbPool, err := parseDBPool(getenv)
	if err != nil {
		errs = append(errs, err)
	}
	cfg.DBPool = dbPool

	google, err := parseGoogle(getenv)
	if err != nil {
		errs = append(errs, err)
	}
	cfg.Google = google

	if google.Enabled() {
		stateSecret, err := parseBase64KeyMin(EnvOAuthStateSecret, getenv(EnvOAuthStateSecret), MinSecretKeySize)
		if err != nil {
			errs = append(errs, err)
		}
		cfg.OAuthStateSecret = stateSecret
	}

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

// parseBase64KeyExact decodes a base64 key and checks its exact byte length.
// The error never contains the input.
func parseBase64KeyExact(name, s string, exactLen int) ([]byte, error) {
	if s == "" {
		return nil, required(name)
	}
	key, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("%s: not valid base64", name)
	}
	if len(key) != exactLen {
		return nil, fmt.Errorf("%s: must decode to %d bytes, got %d", name, exactLen, len(key))
	}
	return key, nil
}

// parseBase64KeyMin decodes a base64 key and checks its minimum byte length.
// The error never contains the input.
func parseBase64KeyMin(name, s string, minLen int) ([]byte, error) {
	if s == "" {
		return nil, required(name)
	}
	key, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("%s: not valid base64", name)
	}
	if len(key) < minLen {
		return nil, fmt.Errorf("%s: must decode to at least %d bytes, got %d", name, minLen, len(key))
	}
	return key, nil
}

func parseBoolDefault(name, s string, defaultVal bool) (bool, error) {
	if s == "" {
		return defaultVal, nil
	}
	v, err := strconv.ParseBool(strings.TrimSpace(s))
	if err != nil {
		return false, fmt.Errorf("%s: must be a boolean", name)
	}
	return v, nil
}

func parsePositiveIntDefault(name, s string, defaultVal int) (int, error) {
	if strings.TrimSpace(s) == "" {
		return defaultVal, nil
	}
	v, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("%s: must be a positive integer", name)
	}
	return v, nil
}

func parseDBPool(getenv func(string) string) (DBPool, error) {
	var (
		pool DBPool
		errs []error
	)

	if s := strings.TrimSpace(getenv(EnvDBMaxConns)); s != "" {
		v, err := strconv.ParseInt(s, 10, 32)
		if err != nil || v <= 0 {
			errs = append(errs, fmt.Errorf("%s: must be a positive 32-bit integer", EnvDBMaxConns))
		} else {
			pool.MaxConns = int32(v)
		}
	}

	if s := strings.TrimSpace(getenv(EnvDBMinConns)); s != "" {
		v, err := strconv.ParseInt(s, 10, 32)
		if err != nil || v < 0 {
			errs = append(errs, fmt.Errorf("%s: must be a non-negative 32-bit integer", EnvDBMinConns))
		} else {
			pool.MinConns = int32(v)
		}
	}

	if pool.MaxConns > 0 && pool.MinConns > pool.MaxConns {
		errs = append(errs, fmt.Errorf("%s: must not exceed %s", EnvDBMinConns, EnvDBMaxConns))
	}

	for _, item := range []struct {
		name string
		dst  *time.Duration
	}{
		{EnvDBMaxConnLifetime, &pool.MaxConnLifetime},
		{EnvDBMaxConnIdleTime, &pool.MaxConnIdleTime},
		{EnvDBHealthCheckPeriod, &pool.HealthCheckPeriod},
	} {
		s := strings.TrimSpace(getenv(item.name))
		if s == "" {
			continue
		}
		d, err := time.ParseDuration(s)
		if err != nil || d <= 0 {
			errs = append(errs, fmt.Errorf("%s: must be a positive duration", item.name))
			continue
		}
		*item.dst = d
	}

	if len(errs) > 0 {
		return DBPool{}, errors.Join(errs...)
	}
	return pool, nil
}

func parseOrigins(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(s, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func parseJWTKeyID(name, s, defaultVal string) (string, error) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return defaultVal, nil
	}
	if err := validateKeyID(trimmed); err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return trimmed, nil
}

func validateKeyID(kid string) error {
	if kid == "" {
		return errors.New("key id must not be empty")
	}
	if strings.Contains(kid, ":") {
		return errors.New("key id must not contain ':'")
	}
	if strings.ContainsFunc(kid, unicode.IsSpace) {
		return errors.New("key id must not contain whitespace")
	}
	return nil
}

func parseJWTPreviousSecrets(name, raw, activeKID string, minLen int) (map[string][]byte, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	parts := strings.Split(trimmed, ",")
	keys := make(map[string][]byte, len(parts))
	var errs []error
	for i, part := range parts {
		entry := strings.TrimSpace(part)
		entryName := fmt.Sprintf("%s[%d]", name, i)
		if entry == "" {
			errs = append(errs, fmt.Errorf("%s: entry must not be empty", entryName))
			continue
		}
		kid, b64Secret, ok := strings.Cut(entry, ":")
		if !ok {
			errs = append(errs, fmt.Errorf("%s: must be in kid:base64secret format", entryName))
			continue
		}
		if err := validateKeyID(kid); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", entryName, err))
			continue
		}
		if activeKID != "" && kid == activeKID {
			errs = append(errs, fmt.Errorf("%s: key id conflicts with %s", entryName, EnvJWTKeyID))
			continue
		}
		if _, dup := keys[kid]; dup {
			errs = append(errs, fmt.Errorf("%s: duplicate key id", entryName))
			continue
		}
		key, err := parseBase64KeyMin(entryName, b64Secret, minLen)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		keys[kid] = key
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return keys, nil
}

func required(name string) error {
	return fmt.Errorf("%s is required", name)
}
