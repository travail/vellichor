// Package config reads the server's configuration from the environment.
//
// FromEnv returns the configuration as a value for main to pass on; nothing
// here is stored in a package variable or read in init.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"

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
)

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
}

// FromEnv reads the configuration through getenv, which is os.Getenv in the
// command and a map lookup in tests.
//
// Every fault found is reported, not just the first, so that an environment
// wrong in several places can be fixed in one pass. Messages name the
// variable but never include its value, since JWT_SECRET and
// EMAIL_CIPHER_KEY are secrets.
func FromEnv(getenv func(string) string) (Config, error) {
	cfg := Config{ServerAddr: getenv(EnvServerAddr)}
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

	return cfg, errors.Join(errs...)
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
