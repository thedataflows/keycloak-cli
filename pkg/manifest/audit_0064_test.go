package manifest_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestAudit0064RequestTimeout(t *testing.T) {
	const timeout = 400 * time.Millisecond
	const realm = "/admin/realms/demo"
	spec := bundledSpec(t)
	page := func(first int) string {
		users := make([]string, kcapi.DefaultPageSize)
		for i := range users {
			users[i] = fmt.Sprintf(`{"username":"user-%d"}`, first+i)
		}
		return "[" + strings.Join(users, ",") + "]"
	}
	type reply struct {
		request string
		body    string
	}
	pages := []reply{
		{"GET " + realm + "/users", page(0)},
		{"GET " + realm + "/users", page(kcapi.DefaultPageSize)},
		{"GET " + realm + "/users", `[{"username":"last"}]`},
	}
	locales := []reply{
		{"GET " + realm + "/localization", `["en","fr"]`},
		{"GET " + realm + "/localization/en", `{"loginTitle":"Welcome"}`},
		{"GET " + realm + "/localization/fr", `{"loginTitle":"Bienvenue"}`},
	}
	update := []reply{
		{"GET " + realm, `{"realm":"demo","enabled":false}`},
		{"PUT " + realm, ""},
	}
	for _, tc := range []struct {
		name      string
		resource  string
		replies   []reply
		delay     time.Duration
		wantCount int
		wantErr   error
	}{
		{"pages", "user", pages, 150 * time.Millisecond, 2*kcapi.DefaultPageSize + 1, nil},
		{"keyed reads", "localization", locales, 150 * time.Millisecond, 2, nil},
		{"lookup and update", "realm", update, 250 * time.Millisecond, 1, nil},
		{"slow page", "user", pages[:1], 500 * time.Millisecond, 0, context.DeadlineExceeded},
		{"cancel before next page", "user", pages[:1], 150 * time.Millisecond, 0, context.Canceled},
		{"cancel before write", "realm", update[:1], 150 * time.Millisecond, 0, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				calls := 0
				transport := audit0044Transport(func(req *http.Request) (*http.Response, error) {
					if req.Body != nil {
						defer req.Body.Close()
					}
					if err := req.Context().Err(); err != nil {
						return nil, err
					}
					require.Less(t, calls, len(tc.replies), "unexpected %s %s", req.Method, req.URL)
					next := tc.replies[calls]
					calls++
					assert.Equal(t, next.request, req.Method+" "+req.URL.Path)
					deadline, ok := req.Context().Deadline()
					require.True(t, ok, "request %d has no deadline", calls)
					assert.Equal(t, timeout, time.Until(deadline), "request %d: %s", calls, req.URL)
					select {
					case <-req.Context().Done():
						return nil, req.Context().Err()
					case <-time.After(tc.delay):
					}
					if tc.wantErr == context.Canceled {
						cancel()
						synctest.Wait()
					}
					if req.Method == http.MethodPut {
						return &http.Response{StatusCode: http.StatusNoContent, Body: http.NoBody}, nil
					}
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(next.body))}, nil
				})
				svc, err := manifest.NewService(manifest.Config{
					BaseURL: "http://keycloak.invalid", Spec: spec, Timeout: timeout,
					Auth: &recordingAuth{}, HTTP: &http.Client{Transport: transport},
				})
				require.NoError(t, err)
				if tc.resource == "realm" {
					report, err := svc.Apply(ctx, []manifest.Resource{{
						Type: "realm", Realm: "demo", Data: map[string]any{"realm": "demo", "enabled": true},
					}}, nil, manifest.ApplyOptions{})
					assert.ErrorIs(t, err, tc.wantErr)
					assert.Equal(t, tc.wantCount, conformanceActions(report)["updated"])
				} else {
					report, err := svc.Fetch(ctx, manifest.FetchQuery{Realm: "demo", Resources: tc.resource})
					if err == nil && len(report.Failures) != 0 {
						require.Len(t, report.Failures, 1)
						err = report.Failures[0].Err
					}
					assert.ErrorIs(t, err, tc.wantErr)
					assert.Len(t, report.Resources, tc.wantCount)
				}
				assert.Equal(t, len(tc.replies), calls)
			})
		})
	}
}
