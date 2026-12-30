package config

import (
	"strings"
	"testing"
)

func TestFromEnv_GoogleUnsetIsDisabled(t *testing.T) {
	cfg, err := FromEnv(env(validEnv()))
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	if cfg.Google.Enabled() {
		t.Errorf("Google.Enabled() = true, want false when no GOOGLE_* variable is set")
	}
}

func TestFromEnv_GoogleFullyConfigured(t *testing.T) {
	m := validEnv()
	m[EnvGoogleClientID] = "client-id"
	m[EnvGoogleClientSecret] = "client-secret"
	m[EnvGoogleRedirectURL] = "http://localhost:5173/auth/google/callback"
	m[EnvOAuthStateSecret] = keyB64(MinSecretKeySize)

	cfg, err := FromEnv(env(m))
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	want := Google{ClientID: "client-id", ClientSecret: "client-secret", RedirectURL: "http://localhost:5173/auth/google/callback"}
	if cfg.Google != want {
		t.Errorf("Google = %+v, want %+v", cfg.Google, want)
	}
	if !cfg.Google.Enabled() {
		t.Errorf("Google.Enabled() = false, want true")
	}
	if len(cfg.OAuthStateSecret) != MinSecretKeySize {
		t.Errorf("len(OAuthStateSecret) = %d, want %d", len(cfg.OAuthStateSecret), MinSecretKeySize)
	}
}

func TestFromEnv_GoogleRequiresOAuthStateSecret(t *testing.T) {
	m := validEnv()
	m[EnvGoogleClientID] = "client-id"
	m[EnvGoogleClientSecret] = "client-secret"
	m[EnvGoogleRedirectURL] = "http://localhost:5173/auth/google/callback"

	_, err := FromEnv(env(m))
	if err == nil {
		t.Fatal("FromEnv() error = nil, want error when OAUTH_STATE_SECRET is missing")
	}
	if !strings.Contains(err.Error(), EnvOAuthStateSecret) {
		t.Errorf("error %q does not name %s", err, EnvOAuthStateSecret)
	}
}

func TestFromEnv_GooglePartialIsAnError(t *testing.T) {
	m := validEnv()
	m[EnvGoogleClientID] = "client-id"
	m[EnvGoogleClientSecret] = "super-secret-value"

	_, err := FromEnv(env(m))
	if err == nil {
		t.Fatal("FromEnv() error = nil, want an error for a partial GOOGLE_* set")
	}
	if !strings.Contains(err.Error(), EnvGoogleRedirectURL) {
		t.Errorf("error %q does not name %s", err, EnvGoogleRedirectURL)
	}
	if strings.Contains(err.Error(), "super-secret-value") {
		t.Errorf("error %q contains a secret value", err)
	}
}

func TestFromEnv_GoogleRedirectURLMustBeAbsolute(t *testing.T) {
	for _, redirect := range []string{"/auth/google/callback", "localhost:5173/cb", "not a url %"} {
		m := validEnv()
		m[EnvGoogleClientID] = "client-id"
		m[EnvGoogleClientSecret] = "client-secret"
		m[EnvGoogleRedirectURL] = redirect

		_, err := FromEnv(env(m))
		if err == nil {
			t.Errorf("redirect %q: error = nil, want an error", redirect)
			continue
		}
		if !strings.Contains(err.Error(), EnvGoogleRedirectURL) {
			t.Errorf("redirect %q: error %q does not name %s", redirect, err, EnvGoogleRedirectURL)
		}
	}
}
