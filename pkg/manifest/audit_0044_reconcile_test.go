package manifest_test

import (
	"context"
	"errors"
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

// audit0044CancelOnRead cancels the caller context when the client reads
// the response body, then waits for the request context to stop. The guard
// ends the wait when the request ignores the cancellation.
type audit0044CancelOnRead struct {
	ctx     context.Context
	cancel  context.CancelFunc
	expired *bool
}

func (r audit0044CancelOnRead) Read([]byte) (int, error) {
	r.cancel()
	select {
	case <-r.ctx.Done():
		return 0, r.ctx.Err()
	case <-time.After(5 * time.Second):
		*r.expired = true
		return 0, errors.New("request ignored cancellation")
	}
}

func (audit0044CancelOnRead) Close() error { return nil }

// TestAudit0044ReconcileMembershipGetCancellation: a caller cancels while
// reconciliation reads group memberships. The returned error must match
// context.Canceled, with and without ContinueOnError, and no write starts.
func TestAudit0044ReconcileMembershipGetCancellation(t *testing.T) {
	const alice = "/admin/realms/demo/users/alice/groups"
	const bob = "/admin/realms/demo/users/bob/groups"
	spec := bundledSpec(t)
	for _, tc := range []struct {
		name            string
		cancelGET       int
		continueOnError bool
	}{
		{name: "no cancellation"},
		{name: "no cancellation with continue on error", continueOnError: true},
		{name: "cancel during second requested membership GET", cancelGET: 2},
		{name: "cancel during second requested membership GET with continue on error", cancelGET: 2, continueOnError: true},
		{name: "cancel during requested membership GET", cancelGET: 1},
		{name: "cancel during requested membership GET with continue on error", cancelGET: 1, continueOnError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()

				var writes []string
				var membershipGETs []string
				var sawCancelGET, expired bool
				jsonBody := func(body string) (*http.Response, error) {
					return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
				}
				transport := audit0044Transport(func(req *http.Request) (*http.Response, error) {
					if req.Body != nil {
						defer req.Body.Close()
					}
					if req.Method != http.MethodGet {
						writes = append(writes, req.Method+" "+req.URL.Path)
					}
					if err := req.Context().Err(); err != nil {
						return nil, err
					}
					if req.Method != http.MethodGet {
						return &http.Response{StatusCode: http.StatusNoContent, Body: http.NoBody}, nil
					}
					switch path := req.URL.Path; {
					case path == alice || path == bob:
						membershipGETs = append(membershipGETs, path)
						if len(membershipGETs) != tc.cancelGET {
							return jsonBody(`[{"id":"g1","name":"g1"}]`)
						}
						sawCancelGET = true
						return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
							Body: audit0044CancelOnRead{ctx: req.Context(), cancel: cancel, expired: &expired}}, nil
					case path == "/admin/realms/demo/users":
						return jsonBody(`[{"id":"alice","username":"alice"},{"id":"bob","username":"bob"}]`)
					case path == "/admin/realms/demo/groups":
						return jsonBody(`[{"id":"g1","name":"g1"}]`)
					case strings.HasPrefix(path, "/admin/realms/demo/"):
						return jsonBody(`[]`)
					}
					return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, nil
				})
				svc, err := manifest.NewService(manifest.Config{
					BaseURL: "http://keycloak.invalid", Spec: spec, Timeout: time.Second,
					Auth: &recordingAuth{}, HTTP: &http.Client{Transport: transport},
				})
				require.NoError(t, err)

				// Both users are already in g1, so either can be read first without a write.
				desired := []manifest.RelationshipOperation{{
					Kind: "user-group-membership", Path: "demo/users/alice/groups/g1", Method: http.MethodPut,
				}}
				wantGETs := []string{alice}
				if tc.cancelGET == 2 {
					desired = append(desired, manifest.RelationshipOperation{
						Kind: "user-group-membership", Path: "demo/users/bob/groups/g1", Method: http.MethodPut,
					})
					wantGETs = append(wantGETs, bob)
				}
				report, err := svc.Apply(ctx, nil, desired, manifest.ApplyOptions{Reconcile: true, ContinueOnError: tc.continueOnError})

				assert.Empty(t, writes)
				assert.False(t, expired, "request ignored cancellation")
				assert.ElementsMatch(t, wantGETs, membershipGETs)
				if tc.cancelGET == 0 {
					require.NoError(t, err)
					assert.Zero(t, report.Failed)
					return
				}
				assert.True(t, sawCancelGET, "membership GET %d", tc.cancelGET)
				assert.ErrorIs(t, err, context.Canceled)
			})
		})
	}
}
