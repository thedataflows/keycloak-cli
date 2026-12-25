package mcpserver_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
	"github.com/thedataflows/keycloak-cli/v2/pkg/mcpserver"
)

// audit0078Wrapped is a custom manifest service of a public builder. It
// delegates to a manifest.Service and has no WithSpec method, so the server
// cannot bind it to the reloaded spec.
type audit0078Wrapped struct{ manifest.Service }

// newAudit0078CustomEnv is newAudit0078Env with a public builder that
// opens the spec file again on each build. When wrap is true, the builder
// returns the service inside audit0078Wrapped.
func newAudit0078CustomEnv(t *testing.T, wrap bool) *audit0078Env {
	t.Helper()
	env, client, build := audit0078CustomInputs(t, wrap)
	srv, err := mcpserver.New(client, build)
	require.NoError(t, err, "a custom builder must start the server")
	env.session = newSession(t, srv)
	return env
}

func audit0078CustomInputs(t *testing.T, wrap bool) (*audit0078Env, *kcapi.Client, func() (manifest.Service, error)) {
	t.Helper()
	spec, err := os.ReadFile(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
	env := &audit0078Env{specFile: filepath.Join(t.TempDir(), "spec.json"), spec: spec}
	require.NoError(t, env.write(audit0078Old))
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		env.mu.Lock()
		env.reqs = append(env.reqs, r.URL.Path)
		env.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/demo"):
			_, _ = w.Write([]byte(`{"realm":"demo","id":"demo","enabled":true}`))
		case strings.HasSuffix(r.URL.Path, "/demo/users"):
			_, _ = w.Write([]byte(`[{"id":"u1","username":"alice"}]`))
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	t.Cleanup(fake.Close)
	client, err := kcapi.New(kcapi.Config{
		BaseURL: fake.URL,
		Spec:    kcapi.SpecSource{Path: env.specFile},
		Timeout: 5 * time.Second,
		Auth:    staticTokenProvider("test-token"),
	})
	require.NoError(t, err)
	builds := 0
	return env, client, func() (manifest.Service, error) {
		builds++
		if builds > 1 && env.onRebuild != nil {
			if err := env.onRebuild(); err != nil {
				return nil, err
			}
		}
		svc, err := manifest.NewService(manifest.Config{
			BaseURL:  fake.URL,
			SpecPath: env.specFile,
			Timeout:  5 * time.Second,
			Auth:     staticTokenProvider("test-token"),
		})
		if err != nil || !wrap {
			return svc, err
		}
		return audit0078Wrapped{svc}, nil
	}
}

func TestAudit0078CustomBuilderStartupKeepsOneSpecification(t *testing.T) {
	for _, tc := range []struct {
		name   string
		prefix string
	}{
		{"same document", audit0078Old},
		{"replaced document", audit0078New},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, client, build := audit0078CustomInputs(t, true)
			require.NoError(t, env.write(tc.prefix))
			wrapped, err := build()
			require.NoError(t, err)
			srv, err := mcpserver.New(client, func() (manifest.Service, error) { return wrapped, nil })
			if tc.prefix != audit0078Old && err != nil {
				return // Rejecting a mismatched pair is safe.
			}
			require.NoError(t, err)
			env.session = newSession(t, srv)
			raw := env.rawPrefix(t)
			if tc.prefix == audit0078Old {
				assert.Equal(t, audit0078Old, raw)
			}
			assert.Equal(t, raw, env.manifestPrefix(t), "kc_operations and kc_fetch must start with one spec")
		})
	}
}

// TestAudit0078CustomBuilderReloadKeepsOneSpecification (ISSUE 0078): a
// public builder can return a custom service that the server cannot bind
// to the reloaded spec. When that service reads the same spec version as
// the raw tools, kc_reload succeeds and both tool families serve the new
// spec. When it reads a different version, kc_reload publishes no split
// pair: a failed reload keeps the previous pair in both tool families.
func TestAudit0078CustomBuilderReloadKeepsOneSpecification(t *testing.T) {
	tests := []struct {
		name    string
		wrap    bool
		rebuild func(env *audit0078Env) error
		// exact is true when the result is fixed: wantError and want apply.
		// Otherwise only the consistency rules apply.
		exact     bool
		wantError bool
		want      string
	}{
		{
			// Positive control: the built-in service binds to the reloaded spec.
			name:  "built-in service reloads the new spec",
			exact: true,
			want:  audit0078New,
		},
		{
			name:  "wrapped service that reads the same spec version reloads",
			wrap:  true,
			exact: true,
			want:  audit0078New,
		},
		{
			name: "wrapped service that reads a later spec version does not split the tool families",
			wrap: true,
			rebuild: func(env *audit0078Env) error {
				return env.write(audit0078Late)
			},
		},
		{
			name: "failed rebuild of a wrapped service keeps the previous spec",
			wrap: true,
			rebuild: func(*audit0078Env) error {
				return errors.New("audit 0078: custom manifest rebuild fails")
			},
			exact:     true,
			wantError: true,
			want:      audit0078Old,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newAudit0078CustomEnv(t, tc.wrap)
			// Negative control: before the reload, both serve the startup spec.
			require.Equal(t, audit0078Old, env.rawPrefix(t))
			require.Equal(t, audit0078Old, env.manifestPrefix(t))

			if tc.rebuild != nil {
				env.onRebuild = func() error { return tc.rebuild(env) }
			}
			require.NoError(t, env.write(audit0078New))
			res := env.reload(t)
			raw, man := env.rawPrefix(t), env.manifestPrefix(t)

			assert.Equal(t, raw, man, "raw tools and manifest tools must serve one spec")
			if res.IsError {
				assert.Equal(t, audit0078Old, raw, "a failed kc_reload must keep the previous raw spec")
				assert.Equal(t, audit0078Old, man, "a failed kc_reload must keep the previous manifest spec")
			}
			if tc.exact {
				assert.Equal(t, tc.wantError, res.IsError, "kc_reload result: %v", res.Content)
				assert.Equal(t, tc.want, raw, "raw tools after kc_reload")
				assert.Equal(t, tc.want, man, "manifest tools after kc_reload")
			}
		})
	}
}
