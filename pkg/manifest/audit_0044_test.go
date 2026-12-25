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
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

type audit0044Transport func(*http.Request) (*http.Response, error)

func (f audit0044Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestAudit0044ApplyCancellation(t *testing.T) {
	spec := bundledSpec(t)
	for _, tc := range []struct {
		name            string
		expired         bool
		before          bool
		waiting         bool
		continueOnError bool
		wantWrites      int
	}{
		{name: "expired parent deadline", expired: true, wantWrites: 2},
		{name: "cancel before apply", before: true},
		{name: "cancel after first write", wantWrites: 1},
		{name: "cancel overrides continue on error", continueOnError: true, wantWrites: 1},
		{name: "cancel waiting write", waiting: true, wantWrites: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				type traceKey struct{}
				parent := context.WithValue(t.Context(), traceKey{}, "upload")
				if tc.expired {
					expired, stop := context.WithDeadline(parent, time.Now().Add(-time.Second))
					defer stop()
					parent = expired
				}
				ctx, cancel := context.WithCancel(parent)
				defer cancel()
				if tc.before {
					cancel()
				}

				writes := 0
				transport := audit0044Transport(func(req *http.Request) (*http.Response, error) {
					if req.Body != nil {
						defer req.Body.Close()
					}
					if err := req.Context().Err(); err != nil {
						return nil, err
					}
					if req.Method == http.MethodGet {
						if req.URL.Path != "/admin/realms/demo/users" {
							return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, nil
						}
						return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("[]"))}, nil
					}
					writes++
					assert.Equal(t, http.MethodPost, req.Method)
					assert.Equal(t, "/admin/realms/demo/users", req.URL.Path)
					assert.Equal(t, "upload", req.Context().Value(traceKey{}))
					if tc.expired {
						// Two writes exceed one timeout but each has its own budget.
						deadline, ok := req.Context().Deadline()
						assert.True(t, ok)
						assert.Equal(t, time.Second, time.Until(deadline))
						synctest.Sleep(750 * time.Millisecond)
						assert.NoError(t, req.Context().Err())
					} else {
						cancel()
						if tc.waiting {
							select {
							case <-req.Context().Done():
							case <-time.After(2 * time.Second):
								t.Fatal("request ignored cancellation and timeout")
							}
							assert.ErrorIs(t, req.Context().Err(), context.Canceled)
							return nil, req.Context().Err()
						}
					}
					return &http.Response{StatusCode: http.StatusCreated, Body: http.NoBody}, nil
				})
				svc, err := manifest.NewService(manifest.Config{
					BaseURL: "http://keycloak.invalid", Spec: spec, Timeout: time.Second,
					Auth: &recordingAuth{}, HTTP: &http.Client{Transport: transport},
				})
				require.NoError(t, err)
				report, err := svc.Apply(ctx, []manifest.Resource{
					{Type: "user", Realm: "demo", Data: map[string]any{"username": "alice"}},
					{Type: "user", Realm: "demo", Data: map[string]any{"username": "bob"}},
				}, nil, manifest.ApplyOptions{ContinueOnError: tc.continueOnError})
				assert.Equal(t, tc.wantWrites, writes)
				if tc.expired {
					assert.NoError(t, err)
					assert.Zero(t, report.Failed)
				} else {
					assert.ErrorIs(t, err, context.Canceled)
				}
			})
		})
	}
}
