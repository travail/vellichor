package config

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/travail/vellichor/backend/internal/crypto"
)

// env returns a getenv backed by m.
func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func keyB64(n int) string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{'k'}, n))
}

// validEnv returns a complete, valid environment.
func validEnv() map[string]string {
	return map[string]string{
		EnvDatabaseURL:    "postgres://u:p@localhost:5432/db",
		EnvJWTSecret:      keyB64(MinSecretKeySize),
		EnvEmailCipherKey: keyB64(crypto.KeySize),
		EnvServerAddr:     ":9000",
		EnvStaticDir:      "/app/dist",
	}
}

func TestFromEnv_ReadsAllVariables(t *testing.T) {
	cfg, err := FromEnv(env(validEnv()))
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	if cfg.DatabaseURL != "postgres://u:p@localhost:5432/db" {
		t.Errorf("DatabaseURL = %q", cfg.DatabaseURL)
	}
	if !bytes.Equal(cfg.JWTSecret, bytes.Repeat([]byte{'k'}, MinSecretKeySize)) {
		t.Errorf("JWTSecret = %q, want the decoded key", cfg.JWTSecret)
	}
	if !bytes.Equal(cfg.EmailCipherKey, bytes.Repeat([]byte{'k'}, crypto.KeySize)) {
		t.Errorf("EmailCipherKey = %q, want the decoded key", cfg.EmailCipherKey)
	}
	if cfg.ServerAddr != ":9000" {
		t.Errorf("ServerAddr = %q, want %q", cfg.ServerAddr, ":9000")
	}
	if cfg.StaticDir != "/app/dist" {
		t.Errorf("StaticDir = %q, want %q", cfg.StaticDir, "/app/dist")
	}
	if !cfg.CookieSecure {
		t.Error("CookieSecure = false, want default true")
	}
	if cfg.TrustProxy {
		t.Error("TrustProxy = true, want default false")
	}
	if cfg.TrustedProxyHops != 1 {
		t.Errorf("TrustedProxyHops = %d, want default 1", cfg.TrustedProxyHops)
	}
}

func TestFromEnv_JWTSecretIsBase64Decoded(t *testing.T) {
	m := validEnv()
	m[EnvJWTSecret] = keyB64(48)

	cfg, err := FromEnv(env(m))
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	if len(cfg.JWTSecret) != 48 {
		t.Errorf("len(JWTSecret) = %d, want 48", len(cfg.JWTSecret))
	}
}

func TestFromEnv_OptionalSecuritySettings(t *testing.T) {
	m := validEnv()
	m[EnvCookieSecure] = "false"
	m[EnvTrustProxy] = "true"
	m[EnvTrustedProxyHops] = "2"
	m[EnvAllowedOrigins] = " https://a.example , https://b.example "

	cfg, err := FromEnv(env(m))
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	if cfg.CookieSecure {
		t.Error("CookieSecure = true, want false")
	}
	if !cfg.TrustProxy {
		t.Error("TrustProxy = false, want true")
	}
	if cfg.TrustedProxyHops != 2 {
		t.Errorf("TrustedProxyHops = %d, want 2", cfg.TrustedProxyHops)
	}
	if len(cfg.AllowedOrigins) != 2 || cfg.AllowedOrigins[0] != "https://a.example" || cfg.AllowedOrigins[1] != "https://b.example" {
		t.Errorf("AllowedOrigins = %v", cfg.AllowedOrigins)
	}
}

func TestFromEnv_ServerAddrDefaultsWhenUnset(t *testing.T) {
	m := validEnv()
	delete(m, EnvServerAddr)

	cfg, err := FromEnv(env(m))
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	if cfg.ServerAddr != ":8080" {
		t.Errorf("ServerAddr = %q, want %q", cfg.ServerAddr, ":8080")
	}
}

func TestFromEnv_StaticDirOptional(t *testing.T) {
	m := validEnv()
	delete(m, EnvStaticDir)

	cfg, err := FromEnv(env(m))
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	if cfg.StaticDir != "" {
		t.Errorf("StaticDir = %q, want empty", cfg.StaticDir)
	}
}

func TestFromEnv_Faults(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(m map[string]string)
		wantMsg string
	}{
		{"missing DATABASE_URL", func(m map[string]string) { delete(m, EnvDatabaseURL) }, "DATABASE_URL is required"},
		{"empty DATABASE_URL", func(m map[string]string) { m[EnvDatabaseURL] = "" }, "DATABASE_URL is required"},
		{"missing JWT_SECRET", func(m map[string]string) { delete(m, EnvJWTSecret) }, "JWT_SECRET is required"},
		{"JWT_SECRET not base64", func(m map[string]string) { m[EnvJWTSecret] = "not base64!" }, "JWT_SECRET: not valid base64"},
		{"JWT_SECRET 31 bytes", func(m map[string]string) { m[EnvJWTSecret] = keyB64(31) }, "JWT_SECRET: must decode to at least 32 bytes, got 31"},
		{"missing EMAIL_CIPHER_KEY", func(m map[string]string) { delete(m, EnvEmailCipherKey) }, "EMAIL_CIPHER_KEY is required"},
		{"EMAIL_CIPHER_KEY not base64", func(m map[string]string) { m[EnvEmailCipherKey] = "not base64!" }, "EMAIL_CIPHER_KEY: not valid base64"},
		{"EMAIL_CIPHER_KEY 31 bytes", func(m map[string]string) { m[EnvEmailCipherKey] = keyB64(31) }, "EMAIL_CIPHER_KEY: must decode to 32 bytes, got 31"},
		{"EMAIL_CIPHER_KEY 33 bytes", func(m map[string]string) { m[EnvEmailCipherKey] = keyB64(33) }, "EMAIL_CIPHER_KEY: must decode to 32 bytes, got 33"},
		{"invalid COOKIE_SECURE", func(m map[string]string) { m[EnvCookieSecure] = "maybe" }, "COOKIE_SECURE: must be a boolean"},
		{"invalid TRUST_PROXY", func(m map[string]string) { m[EnvTrustProxy] = "nope" }, "TRUST_PROXY: must be a boolean"},
		{"TRUSTED_PROXY_HOPS zero", func(m map[string]string) { m[EnvTrustedProxyHops] = "0" }, "TRUSTED_PROXY_HOPS: must be a positive integer"},
		{"TRUSTED_PROXY_HOPS negative", func(m map[string]string) { m[EnvTrustedProxyHops] = "-1" }, "TRUSTED_PROXY_HOPS: must be a positive integer"},
		{"TRUSTED_PROXY_HOPS non-numeric", func(m map[string]string) { m[EnvTrustedProxyHops] = "abc" }, "TRUSTED_PROXY_HOPS: must be a positive integer"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := validEnv()
			tt.mutate(m)

			_, err := FromEnv(env(m))
			if err == nil {
				t.Fatal("FromEnv() error = nil, want error")
			}
			if !strings.Contains(err.Error(), tt.wantMsg) {
				t.Errorf("FromEnv() error = %q, want it to contain %q", err, tt.wantMsg)
			}
		})
	}
}

func TestFromEnv_ReportsEveryFaultAtOnce(t *testing.T) {
	_, err := FromEnv(env(map[string]string{}))
	if err == nil {
		t.Fatal("FromEnv() error = nil, want error")
	}
	for _, name := range []string{EnvDatabaseURL, EnvJWTSecret, EnvEmailCipherKey} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("FromEnv() error = %q, want it to name %s", err, name)
		}
	}
}

// TestFromEnv_ErrorsDoNotLeakKey checks that a faulty EMAIL_CIPHER_KEY is
// never echoed back, not even in part. JWT_SECRET is not covered: its only
// fault is being empty, so there is no value that could reach an error.
func TestFromEnv_ErrorsDoNotLeakKey(t *testing.T) {
	tests := []struct {
		name   string
		envVar string
		value  string
		marker string // a part of value that must not appear in the error
	}{
		{"EMAIL_CIPHER_KEY not base64", EnvEmailCipherKey, "not base64! super-secret-key", "super-secret-key"},
		{"EMAIL_CIPHER_KEY wrong length", EnvEmailCipherKey, keyB64(31), keyB64(31)[:8]},
		{"JWT_SECRET not base64", EnvJWTSecret, "not base64! super-secret-jwt", "super-secret-jwt"},
		{"JWT_SECRET too short", EnvJWTSecret, keyB64(16), keyB64(16)[:8]},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := validEnv()
			m[tt.envVar] = tt.value

			_, err := FromEnv(env(m))
			if err == nil {
				t.Fatal("FromEnv() error = nil, want error")
			}
			if strings.Contains(err.Error(), tt.marker) {
				t.Errorf("FromEnv() error = %q, must not contain %q", err, tt.marker)
			}
		})
	}
}
