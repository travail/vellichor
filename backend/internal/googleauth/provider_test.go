package googleauth

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const tokenURL = "https://oauth2.googleapis.com/token"

// roundTripFunc is an http.RoundTripper made of a function.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

const okToken = `{"access_token":"at","token_type":"Bearer","expires_in":3600}`

// fakeGoogle answers the token endpoint with tokenStatus/tokenBody and the
// userinfo endpoint with userStatus/userBody. Any other URL fails the test.
func fakeGoogle(t *testing.T, tokenStatus int, tokenBody string, userStatus int, userBody string) *http.Client {
	t.Helper()
	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case tokenURL:
			return jsonResponse(tokenStatus, tokenBody), nil
		case userInfoURL:
			if got := r.Header.Get("Authorization"); got != "Bearer at" {
				t.Errorf("userinfo Authorization = %q, want %q", got, "Bearer at")
			}
			return jsonResponse(userStatus, userBody), nil
		}
		t.Errorf("unexpected request to %s", r.URL)
		return nil, errors.New("unexpected request")
	})}
}

func testProvider(client *http.Client) Provider {
	return NewProvider(Config{ClientID: "cid", ClientSecret: "secret", RedirectURL: "https://app.example/cb"}, client)
}

func TestProvider_AuthCodeURL(t *testing.T) {
	u, err := url.Parse(testProvider(nil).AuthCodeURL("the-state"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	q := u.Query()
	if u.Host != "accounts.google.com" {
		t.Errorf("host = %q, want accounts.google.com", u.Host)
	}
	for key, want := range map[string]string{
		"state":         "the-state",
		"client_id":     "cid",
		"redirect_uri":  "https://app.example/cb",
		"response_type": "code",
		"scope":         "openid email profile",
	} {
		if got := q.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

func TestNewProvider_DefaultClientHasTimeout(t *testing.T) {
	p := testProvider(nil).(*oauthProvider)
	if p.client.Timeout != requestTimeout {
		t.Errorf("default client Timeout = %v, want %v", p.client.Timeout, requestTimeout)
	}
}

func TestProvider_ExchangeSuccess(t *testing.T) {
	client := fakeGoogle(t, 200, okToken, 200,
		`{"sub":"123","email":"a@example.com","email_verified":true,"name":"Alice"}`)

	got, err := testProvider(client).Exchange(context.Background(), "code")
	if err != nil {
		t.Fatalf("Exchange() error = %v", err)
	}
	want := Profile{Sub: "123", Email: "a@example.com", EmailVerified: true, Name: "Alice"}
	if got != want {
		t.Errorf("Exchange() = %+v, want %+v", got, want)
	}
}

func TestProvider_ExchangeTokenEndpointErrors(t *testing.T) {
	t.Run("400 is an invalid code", func(t *testing.T) {
		client := fakeGoogle(t, 400, `{"error":"invalid_grant","error_description":"Bad Request"}`, 200, "")
		_, err := testProvider(client).Exchange(context.Background(), "code")
		if !errors.Is(err, ErrInvalidCode) {
			t.Errorf("error = %v, want ErrInvalidCode", err)
		}
	})

	t.Run("401 is an ordinary error", func(t *testing.T) {
		client := fakeGoogle(t, 401, `{"error":"invalid_client"}`, 200, "")
		_, err := testProvider(client).Exchange(context.Background(), "code")
		if err == nil || errors.Is(err, ErrInvalidCode) {
			t.Errorf("error = %v, want an error other than ErrInvalidCode", err)
		}
	})

	t.Run("500 is an ordinary error", func(t *testing.T) {
		client := fakeGoogle(t, 500, `{}`, 200, "")
		_, err := testProvider(client).Exchange(context.Background(), "code")
		if err == nil || errors.Is(err, ErrInvalidCode) {
			t.Errorf("error = %v, want an error other than ErrInvalidCode", err)
		}
	})

	t.Run("a transport failure is an ordinary error", func(t *testing.T) {
		client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("network down")
		})}
		_, err := testProvider(client).Exchange(context.Background(), "code")
		if err == nil || errors.Is(err, ErrInvalidCode) {
			t.Errorf("error = %v, want an error other than ErrInvalidCode", err)
		}
	})
}

func TestProvider_ExchangeUserInfoErrors(t *testing.T) {
	tests := map[string]struct {
		status int
		body   string
	}{
		"non-200 status":  {500, `{"sub":"123"}`},
		"unauthorized":    {401, `{"error":"invalid_token"}`},
		"missing sub":     {200, `{"email":"a@example.com","email_verified":true}`},
		"empty sub":       {200, `{"sub":"","email":"a@example.com"}`},
		"malformed JSON":  {200, `{"sub":`},
		"not a JSON body": {200, `<html></html>`},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			client := fakeGoogle(t, 200, okToken, tt.status, tt.body)
			_, err := testProvider(client).Exchange(context.Background(), "code")
			if err == nil || errors.Is(err, ErrInvalidCode) {
				t.Errorf("error = %v, want an error other than ErrInvalidCode", err)
			}
		})
	}
}

func TestProvider_EmailVerifiedValues(t *testing.T) {
	tests := []struct {
		value string // the JSON for email_verified; empty means the field is absent
		want  bool
	}{
		{`true`, true},
		{`"true"`, true},
		{`false`, false},
		{`"false"`, false},
		{`null`, false},
		{`1`, false},
		{`"yes"`, false},
		{``, false},
	}
	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			body := `{"sub":"123","email":"a@example.com"`
			if tt.value != "" {
				body += `,"email_verified":` + tt.value
			}
			body += `}`

			got, err := testProvider(fakeGoogle(t, 200, okToken, 200, body)).Exchange(context.Background(), "code")
			if err != nil {
				t.Fatalf("Exchange() error = %v", err)
			}
			if got.EmailVerified != tt.want {
				t.Errorf("EmailVerified = %v, want %v", got.EmailVerified, tt.want)
			}
		})
	}
}

func TestProvider_UserInfoBodyIsBounded(t *testing.T) {
	huge := `{"sub":"123","name":"` + strings.Repeat("x", maxUserInfoBytes) + `"}`
	client := fakeGoogle(t, 200, okToken, 200, huge)

	_, err := testProvider(client).Exchange(context.Background(), "code")
	if err == nil {
		t.Error("Exchange() error = nil, want an error for a response larger than the limit")
	}
}
