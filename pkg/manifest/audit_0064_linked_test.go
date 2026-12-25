package manifest_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/auth"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// Request a fresh token before each GET without reading or writing the token cache.
type audit0064Auth struct{ auth.Service }

func (a audit0064Auth) AccessToken(ctx context.Context, baseURL, _, _ string) (string, error) {
	token, err := a.PasswordToken(ctx, baseURL, "demo", "user", "password")
	return token.AccessToken, err
}

func TestAudit0064LinkedReadTimeout(t *testing.T) {
	const timeout = 400 * time.Millisecond
	const base = "/admin/realms/demo/authentication/"
	spec := bundledSpec(t)
	for _, tc := range []struct {
		name                  string
		tokenDelay, readDelay time.Duration
		wantTimeout           bool
	}{
		{"fresh budget after token", 250 * time.Millisecond, 250 * time.Millisecond, false},
		{"slow linked GET", 0, 500 * time.Millisecond, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				linkedReads := 0
				transport := audit0044Transport(func(req *http.Request) (*http.Response, error) {
					if req.Body != nil {
						defer req.Body.Close()
					}
					deadline, ok := req.Context().Deadline()
					require.True(t, ok, "no deadline for %s", req.URL)
					assert.Equal(t, timeout, time.Until(deadline), "budget for %s", req.URL)
					var body string
					var delay time.Duration
					switch req.Method + " " + req.URL.Path {
					case "POST /realms/demo/protocol/openid-connect/token":
						delay = tc.tokenDelay
						body = `{"access_token":"fresh","refresh_token":"refresh"}`
					case "GET " + base + "flows":
						body = `[{"id":"flow-id","alias":"browser"}]`
					case "GET " + base + "flows/browser/executions":
						body = `[{"id":"exec-id","alias":"check-cert","authenticationConfig":"config-id"}]`
					case "GET " + base + "config/config-id":
						linkedReads++
						assert.Equal(t, "Bearer fresh", req.Header.Get("Authorization"))
						delay = tc.readDelay
						body = `{"id":"config-id","alias":"cert-policy","config":{}}`
					default:
						t.Fatalf("unexpected %s %s", req.Method, req.URL)
					}
					select {
					case <-req.Context().Done():
						return nil, req.Context().Err()
					case <-time.After(delay):
					}
					return &http.Response{
						StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
						Body: io.NopCloser(strings.NewReader(body)),
					}, nil
				})
				svc, err := manifest.NewService(manifest.Config{
					BaseURL: "http://keycloak.invalid", Spec: spec, Timeout: timeout,
					Auth: audit0064Auth{auth.New()}, HTTP: &http.Client{Transport: transport},
				})
				require.NoError(t, err)
				report, err := svc.Fetch(t.Context(), manifest.FetchQuery{
					Realm: "demo", Resources: "authenticationexecutioninfo,authenticatorconfig",
				})
				require.NoError(t, err)
				require.Equal(t, 1, linkedReads, "failures: %v", report.Failures)
				if tc.wantTimeout {
					require.Len(t, report.Failures, 1)
					assert.ErrorIs(t, report.Failures[0].Err, context.DeadlineExceeded)
					assert.NotContains(t, resourceTypes(report.Resources), "authenticatorconfig")
					return
				}
				require.Empty(t, report.Failures)
				assert.Contains(t, resourceTypes(report.Resources), "authenticatorconfig")
			})
		})
	}
}
