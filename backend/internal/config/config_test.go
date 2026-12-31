package config

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
	"time"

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
	if cfg.PageMetaDisabled {
		t.Error("PageMetaDisabled = true, want default false")
	}
	if cfg.JWTKeyID != "default" {
		t.Errorf("JWTKeyID = %q, want default", cfg.JWTKeyID)
	}
}

func TestFromEnv_JWTKeyRotationSettings(t *testing.T) {
	m := validEnv()
	old1 := keyB64(32)
	old2 := keyB64(48)
	m[EnvJWTKeyID] = "  k3  "
	m[EnvJWTPreviousSecrets] = " k1:" + old1 + " , k2:" + old2 + " "

	cfg, err := FromEnv(env(m))
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	if cfg.JWTKeyID != "k3" {
		t.Errorf("JWTKeyID = %q, want k3", cfg.JWTKeyID)
	}
	if len(cfg.JWTPreviousKeys) != 2 {
		t.Fatalf("len(JWTPreviousKeys) = %d, want 2", len(cfg.JWTPreviousKeys))
	}
	if len(cfg.JWTPreviousKeys["k1"]) != 32 || len(cfg.JWTPreviousKeys["k2"]) != 48 {
		t.Errorf("unexpected decoded key lengths: k1=%d k2=%d", len(cfg.JWTPreviousKeys["k1"]), len(cfg.JWTPreviousKeys["k2"]))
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
	m[EnvPageMetaDisabled] = "true"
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
	if !cfg.PageMetaDisabled {
		t.Error("PageMetaDisabled = false, want true")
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
		{"invalid PAGEMETA_DISABLED", func(m map[string]string) { m[EnvPageMetaDisabled] = "maybe" }, "PAGEMETA_DISABLED: must be a boolean"},
		{"TRUSTED_PROXY_HOPS zero", func(m map[string]string) { m[EnvTrustedProxyHops] = "0" }, "TRUSTED_PROXY_HOPS: must be a positive integer"},
		{"TRUSTED_PROXY_HOPS negative", func(m map[string]string) { m[EnvTrustedProxyHops] = "-1" }, "TRUSTED_PROXY_HOPS: must be a positive integer"},
		{"TRUSTED_PROXY_HOPS non-numeric", func(m map[string]string) { m[EnvTrustedProxyHops] = "abc" }, "TRUSTED_PROXY_HOPS: must be a positive integer"},
		{"JWT_KEY_ID contains colon", func(m map[string]string) { m[EnvJWTKeyID] = "k:1" }, "JWT_KEY_ID: key id must not contain ':'"},
		{"JWT_KEY_ID contains space", func(m map[string]string) { m[EnvJWTKeyID] = "k 1" }, "JWT_KEY_ID: key id must not contain whitespace"},
		{"JWT_PREVIOUS_SECRETS empty trailing entry", func(m map[string]string) { m[EnvJWTPreviousSecrets] = "old:" + keyB64(32) + "," }, "JWT_PREVIOUS_SECRETS[1]: entry must not be empty"},
		{"JWT_PREVIOUS_SECRETS missing colon", func(m map[string]string) { m[EnvJWTPreviousSecrets] = keyB64(32) }, "JWT_PREVIOUS_SECRETS[0]: must be in kid:base64secret format"},
		{"JWT_PREVIOUS_SECRETS empty kid", func(m map[string]string) { m[EnvJWTPreviousSecrets] = ":" + keyB64(32) }, "JWT_PREVIOUS_SECRETS[0]: key id must not be empty"},
		{"JWT_PREVIOUS_SECRETS space in kid", func(m map[string]string) { m[EnvJWTPreviousSecrets] = "old key:" + keyB64(32) }, "JWT_PREVIOUS_SECRETS[0]: key id must not contain whitespace"},
		{"JWT_PREVIOUS_SECRETS empty secret", func(m map[string]string) { m[EnvJWTPreviousSecrets] = "old:" }, "JWT_PREVIOUS_SECRETS[0] is required"},
		{"JWT_PREVIOUS_SECRETS invalid base64", func(m map[string]string) { m[EnvJWTPreviousSecrets] = "old:not-base64!" }, "JWT_PREVIOUS_SECRETS[0]: not valid base64"},
		{"JWT_PREVIOUS_SECRETS too short", func(m map[string]string) { m[EnvJWTPreviousSecrets] = "old:" + keyB64(16) }, "JWT_PREVIOUS_SECRETS[0]: must decode to at least 32 bytes, got 16"},
		{"JWT_PREVIOUS_SECRETS duplicate kid", func(m map[string]string) { m[EnvJWTPreviousSecrets] = "old:" + keyB64(32) + ",old:" + keyB64(32) }, "JWT_PREVIOUS_SECRETS[1]: duplicate key id"},
		{"JWT_PREVIOUS_SECRETS conflicts with active default kid", func(m map[string]string) { m[EnvJWTPreviousSecrets] = "default:" + keyB64(32) }, "JWT_PREVIOUS_SECRETS[0]: key id conflicts with JWT_KEY_ID"},
		{"JWT_PREVIOUS_SECRETS conflicts with active custom kid", func(m map[string]string) {
			m[EnvJWTKeyID] = "k2"
			m[EnvJWTPreviousSecrets] = "k2:" + keyB64(32)
		}, "JWT_PREVIOUS_SECRETS[0]: key id conflicts with JWT_KEY_ID"},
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
		{"JWT_PREVIOUS_SECRETS missing colon secret", EnvJWTPreviousSecrets, "super-secret-jwt-value", "super-secret-jwt-value"},
		{"JWT_PREVIOUS_SECRETS invalid base64 secret", EnvJWTPreviousSecrets, "oldkid:not-base64-secret-value", "not-base64-secret-value"},
		{"JWT_PREVIOUS_SECRETS kid not echoed", EnvJWTPreviousSecrets, "secretkid:not-base64!", "secretkid"},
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

func TestFromEnv_DBPoolAndMetricsAddr(t *testing.T) {
	t.Run("valid settings", func(t *testing.T) {
		m := validEnv()
		m[EnvMetricsAddr] = "127.0.0.1:9090"
		m[EnvDBMaxConns] = "20"
		m[EnvDBMinConns] = "2"
		m[EnvDBMaxConnLifetime] = "1h"
		m[EnvDBMaxConnIdleTime] = "30m"
		m[EnvDBHealthCheckPeriod] = "1m"

		cfg, err := FromEnv(env(m))
		if err != nil {
			t.Fatalf("FromEnv() error = %v", err)
		}
		if cfg.MetricsAddr != "127.0.0.1:9090" {
			t.Errorf("MetricsAddr = %q, want 127.0.0.1:9090", cfg.MetricsAddr)
		}
		if cfg.DBPool.MaxConns != 20 || cfg.DBPool.MinConns != 2 {
			t.Errorf("DBPool conns = %+v", cfg.DBPool)
		}
		if cfg.DBPool.MaxConnLifetime != time.Hour || cfg.DBPool.MaxConnIdleTime != 30*time.Minute || cfg.DBPool.HealthCheckPeriod != time.Minute {
			t.Errorf("DBPool durations = %+v", cfg.DBPool)
		}
	})

	cases := []struct {
		name string
		key  string
		val  string
	}{
		{"invalid METRICS_ADDR", EnvMetricsAddr, "9090"},
		{"DB_MAX_CONNS zero", EnvDBMaxConns, "0"},
		{"DB_MAX_CONNS overflow int32", EnvDBMaxConns, "2147483648"},
		{"DB_MIN_CONNS negative", EnvDBMinConns, "-1"},
		{"DB_MIN_CONNS overflow int32", EnvDBMinConns, "2147483648"},
		{"DB_MAX_CONN_LIFETIME zero", EnvDBMaxConnLifetime, "0s"},
		{"DB_MAX_CONN_IDLE_TIME negative", EnvDBMaxConnIdleTime, "-5m"},
		{"DB_HEALTH_CHECK_PERIOD invalid", EnvDBHealthCheckPeriod, "abc"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := validEnv()
			m[tc.key] = tc.val
			if _, err := FromEnv(env(m)); err == nil {
				t.Fatalf("FromEnv() error = nil for %s=%q, want error", tc.key, tc.val)
			}
		})
	}

	t.Run("DB_MIN_CONNS greater than DB_MAX_CONNS", func(t *testing.T) {
		m := validEnv()
		m[EnvDBMaxConns] = "5"
		m[EnvDBMinConns] = "6"
		if _, err := FromEnv(env(m)); err == nil {
			t.Fatal("FromEnv() error = nil, want error")
		}
	})
}
