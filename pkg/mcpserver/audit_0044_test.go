package mcpserver_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
	"github.com/thedataflows/keycloak-cli/v2/pkg/mcpserver"
)

type audit0044Service struct {
	manifest.Service
	entered, release chan struct{}
}

func (s *audit0044Service) Fetch(ctx context.Context, _ manifest.FetchQuery) (manifest.FetchReport, error) {
	close(s.entered)
	select {
	case <-s.release:
		return manifest.FetchReport{}, nil
	case <-ctx.Done():
		return manifest.FetchReport{}, ctx.Err()
	}
}

func TestAudit0044QueuedApplyCancellation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cancel bool
	}{
		{"active", false},
		{"cancelled", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, fake := newTestClient(t)
			svc := &audit0044Service{newManifestService(t, fake), make(chan struct{}), make(chan struct{})}
			srv, err := mcpserver.New(client, func() (manifest.Service, error) { return svc, nil })
			require.NoError(t, err)

			// The client can return before the server receives cancellation.
			queued := make(chan context.Context, 1)
			handled := make(chan struct{})
			srv.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
				return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
					if call, ok := req.(*mcp.CallToolRequest); ok && call.Params.Name == "kc_apply" {
						queued <- ctx
						defer close(handled)
					}
					return next(ctx, method, req)
				}
			})
			session := newSession(t, srv)
			ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
			defer stop()
			wait := func(done <-chan struct{}, failure string) {
				t.Helper()
				select {
				case <-done:
				case <-ctx.Done():
					t.Fatal(failure)
				}
			}
			release := sync.OnceFunc(func() { close(svc.release) })
			defer release()
			fetched := make(chan error, 1)
			go func() {
				_, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "kc_fetch", Arguments: map[string]any{"realm": "master"}})
				fetched <- err
			}()
			wait(svc.entered, "kc_fetch did not acquire the service")

			applyCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			applied := make(chan error, 1)
			go func() {
				_, err := session.CallTool(applyCtx, &mcp.CallToolParams{Name: "kc_apply", Arguments: map[string]any{
					"resources": []map[string]any{{"type": "user", "realm": "master", "data": map[string]any{"username": "bob"}}},
					"confirm":   true,
				}})
				applied <- err
			}()
			select {
			case serverCtx := <-queued:
				if tc.cancel {
					cancel()
					wait(serverCtx.Done(), "server did not receive cancellation")
					require.ErrorIs(t, serverCtx.Err(), context.Canceled)
				}
			case <-ctx.Done():
				t.Fatal("kc_apply did not reach the server")
			}
			release()
			require.NoError(t, <-fetched)
			wait(handled, "kc_apply did not finish after release")
			const write = "POST /admin/realms/master/users"
			if tc.cancel {
				assert.ErrorIs(t, <-applied, context.Canceled)
				assert.NotContains(t, fake.requests(), write)
			} else {
				assert.NoError(t, <-applied)
				assert.Contains(t, fake.requests(), write)
			}
		})
	}
}
