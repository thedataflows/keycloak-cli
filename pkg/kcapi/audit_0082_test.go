package kcapi

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type audit0082Transport func(*http.Request) (*http.Response, error)

func (f audit0082Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestAudit0082AutomaticPasswordGrant(t *testing.T) {
	const primary = "  primary-secret "
	const bootstrap = " bootstrap-secret  "
	for _, tc := range []struct {
		name         string
		password     string
		wantPassword string
		status       int
		wantKind     ErrorKind
	}{
		{"primary_precedes_bootstrap", primary, primary, http.StatusOK, ""},
		{"bootstrap_fallback", "", bootstrap, http.StatusOK, ""},
		{"invalid_grant", "rejected-secret", "rejected-secret", http.StatusBadRequest, KindAuth},
		{"unauthorized", "rejected-secret", "rejected-secret", http.StatusUnauthorized, KindAuth},
		{"connection_refused", "rejected-secret", "rejected-secret", 0, KindNetwork},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			t.Setenv("KEYCLOAK_ACCESS_TOKEN", "")
			t.Setenv("KEYCLOAK_REFRESH_TOKEN", "")
			t.Setenv("KEYCLOAK_REALM", "master")
			t.Setenv("KEYCLOAK_USERNAME", "fixture-user")
			t.Setenv("KEYCLOAK_PASSWORD", tc.password)
			t.Setenv("KC_BOOTSTRAP_ADMIN_PASSWORD", bootstrap)

			var grant, apiCalled bool
			transport := audit0082Transport(func(req *http.Request) (*http.Response, error) {
				status, body := http.StatusOK, `{}`
				if req.URL.Path == "/realms/master/protocol/openid-connect/token" {
					defer req.Body.Close()
					grant = true
					assert.Equal(t, "password", req.PostFormValue("grant_type"))
					if req.PostFormValue("password") != tc.wantPassword {
						t.Error("automatic grant did not send the selected password byte for byte")
					}
					status = tc.status
					switch status {
					case 0:
						return nil, syscall.ECONNREFUSED
					case http.StatusOK:
						body = `{"access_token":"fixture-access","refresh_token":"fixture-refresh"}`
					default:
						body = `{"error":"invalid_grant","error_description":"fixture-user rejected-secret"}`
					}
				} else {
					apiCalled = true
					if req.Header.Get("Authorization") != "Bearer fixture-access" {
						t.Error("API request did not use the granted token")
					}
				}
				return &http.Response{
					StatusCode: status,
					Header:     http.Header{"Content-Type": {"application/json"}},
					Body:       io.NopCloser(strings.NewReader(body)),
				}, nil
			})
			client, err := New(Config{
				BaseURL: "https://login.invalid",
				Spec:    SpecSource{Raw: []byte(syntheticSpec)},
				HTTP:    &http.Client{Transport: transport},
			})
			require.NoError(t, err)

			_, err = client.Invoke(t.Context(), Call{Op: "getUser", Realm: "demo", Params: P{"id": "u-1"}})
			require.True(t, grant, "expected automatic password grant")
			assert.Equal(t, tc.status == http.StatusOK, apiCalled, "API call after grant")
			if tc.status == http.StatusOK {
				require.NoError(t, err)
				return
			}

			var failure *Error
			require.True(t, errors.As(err, &failure), "expected a typed API error")
			assert.Equal(t, tc.wantKind, failure.Kind)
			assert.Equal(t, tc.status, failure.Status)
			assert.Equal(t, tc.wantKind == KindAuth, errors.Is(err, ErrAuth), "ErrAuth match")
			for _, secret := range []string{"fixture-user", "rejected-secret", "bootstrap-secret"} {
				if strings.Contains(err.Error(), secret) || strings.Contains(failure.Body, secret) {
					t.Error("grant error disclosed credentials")
				}
			}
		})
	}
}
