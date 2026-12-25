package mcpserver_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
	"github.com/thedataflows/keycloak-cli/v2/pkg/mcpserver"
)

// The spec versions differ only in the admin prefix of their paths. The raw
// tools show the prefix in the kc_operations paths. The manifest tools show
// it in the request paths of kc_fetch.
const (
	audit0078Old  = "/admin/realms"
	audit0078New  = "/mgmt/tenants"
	audit0078Late = "/late/realms"
)

// audit0078Env is one MCP server whose raw client and manifest builder read
// the same spec file on disk, as cmd/mcp.go wires them.
type audit0078Env struct {
	specFile string
	spec     []byte // the vendored spec, the base of every version
	session  *mcp.ClientSession

	mu        sync.Mutex
	reqs      []string
	block     func() // runs inside a users request of the fake; nil does nothing
	onRebuild func() error
}

// write replaces the spec file with the version that has prefix. It writes
// a new file and renames it, as an editor or deploy step does.
func (e *audit0078Env) write(prefix string) error {
	raw := bytes.ReplaceAll(e.spec, []byte(`"`+audit0078Old), []byte(`"`+prefix))
	tmp := e.specFile + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, e.specFile)
}

func newAudit0078Env(t *testing.T) *audit0078Env {
	t.Helper()
	spec, err := os.ReadFile(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
	env := &audit0078Env{specFile: filepath.Join(t.TempDir(), "spec.json"), spec: spec}
	require.NoError(t, env.write(audit0078Old))
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		env.mu.Lock()
		env.reqs = append(env.reqs, r.URL.Path)
		block := env.block
		env.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/demo"):
			_, _ = w.Write([]byte(`{"realm":"demo","id":"demo","enabled":true}`))
		case strings.HasSuffix(r.URL.Path, "/demo/users"):
			if block != nil {
				block()
			}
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
	srv, err := mcpserver.New(client, func() (manifest.Service, error) {
		builds++
		if builds > 1 && env.onRebuild != nil {
			if err := env.onRebuild(); err != nil {
				return nil, err
			}
		}
		// Like cmd/mcp.go: the manifest service reads the spec file again.
		return manifest.NewService(manifest.Config{
			BaseURL:  fake.URL,
			SpecPath: env.specFile,
			Timeout:  5 * time.Second,
			Auth:     staticTokenProvider("test-token"),
		})
	})
	require.NoError(t, err)
	env.session = newSession(t, srv)
	return env
}

func (e *audit0078Env) requests() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.reqs...)
}

// rawPrefix returns the admin prefix of the spec that kc_operations serves.
func (e *audit0078Env) rawPrefix(t *testing.T) string {
	t.Helper()
	res, err := e.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "kc_operations", Arguments: map[string]any{
		"search": "/users",
		"method": "GET",
	}})
	require.NoError(t, err)
	require.False(t, res.IsError, toolText(t, res))
	var ops []struct{ Path string }
	require.NoError(t, json.Unmarshal([]byte(toolText(t, res)), &ops))
	for _, op := range ops {
		if prefix, ok := strings.CutSuffix(op.Path, "/{realm}/users"); ok {
			return prefix
		}
	}
	require.Failf(t, "no users collection", "kc_operations paths: %v", ops)
	return ""
}

// audit0078Prefix returns the admin prefix of the users collection request
// in reqs.
func audit0078Prefix(t *testing.T, reqs []string) string {
	t.Helper()
	for _, path := range reqs {
		if prefix, ok := strings.CutSuffix(path, "/demo/users"); ok {
			return prefix
		}
	}
	require.Failf(t, "no users collection request", "requests: %v", reqs)
	return ""
}

// manifestPrefix returns the admin prefix of the spec that kc_fetch uses.
func (e *audit0078Env) manifestPrefix(t *testing.T) string {
	t.Helper()
	before := len(e.requests())
	res, err := e.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "kc_fetch", Arguments: map[string]any{
		"realm":     "demo",
		"resources": "user",
	}})
	require.NoError(t, err)
	require.NotNil(t, res)
	return audit0078Prefix(t, e.requests()[before:])
}

func (e *audit0078Env) reload(t *testing.T) *mcp.CallToolResult {
	t.Helper()
	res, err := e.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "kc_reload"})
	require.NoError(t, err, "a failed reload is a tool error, not a transport failure")
	return res
}

// TestAudit0078PublishOneSpecificationToAllMCPTools (ISSUE 0078): kc_reload
// loads the spec once and gives it to the raw tools and the manifest tools
// together. A file replaced between the two stages does not split them. A
// failed rebuild keeps the previous spec in both tool families. An in-flight
// call keeps its original spec.
func TestAudit0078PublishOneSpecificationToAllMCPTools(t *testing.T) {
	tests := []struct {
		name string
		// rebuild runs when kc_reload rebuilds the manifest service, before
		// the manifest service is built.
		rebuild   func(env *audit0078Env) error
		wantError bool
		want      string // admin prefix that both tool families serve after kc_reload
	}{
		{
			// Positive control: the file does not change between the stages.
			name: "successful reload publishes the new spec to both tool families",
			want: audit0078New,
		},
		{
			name: "file replaced between stages does not split the tool families",
			rebuild: func(env *audit0078Env) error {
				return env.write(audit0078Late)
			},
			want: audit0078New,
		},
		{
			name: "failed rebuild keeps the previous spec in both tool families",
			rebuild: func(*audit0078Env) error {
				return errors.New("audit 0078: manifest rebuild fails")
			},
			wantError: true,
			want:      audit0078Old,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newAudit0078Env(t)
			// Negative control: before the reload, both serve the startup spec.
			require.Equal(t, audit0078Old, env.rawPrefix(t))
			require.Equal(t, audit0078Old, env.manifestPrefix(t))

			if tc.rebuild != nil {
				env.onRebuild = func() error { return tc.rebuild(env) }
			}
			require.NoError(t, env.write(audit0078New))
			res := env.reload(t)
			assert.Equal(t, tc.wantError, res.IsError, "kc_reload result: %v", res.Content)

			raw, man := env.rawPrefix(t), env.manifestPrefix(t)
			assert.Equal(t, raw, man, "raw tools and manifest tools must serve one spec")
			assert.Equal(t, tc.want, raw, "raw tools after kc_reload")
			assert.Equal(t, tc.want, man, "manifest tools after kc_reload")
		})
	}

	t.Run("in-flight fetch keeps its spec and reload publishes nothing early", func(t *testing.T) {
		env := newAudit0078Env(t)
		require.Equal(t, audit0078Old, env.rawPrefix(t))

		fetchEntered, fetchRelease := make(chan struct{}), make(chan struct{})
		var enterFetch, releaseFetch sync.Once
		env.mu.Lock()
		env.block = func() {
			enterFetch.Do(func() { close(fetchEntered) })
			<-fetchRelease
		}
		env.mu.Unlock()
		rebuildEntered, rebuildRelease := make(chan struct{}), make(chan struct{})
		var enterRebuild, releaseRebuild sync.Once
		env.onRebuild = func() error {
			enterRebuild.Do(func() { close(rebuildEntered) })
			<-rebuildRelease
			return nil
		}
		unblockFetch := func() { releaseFetch.Do(func() { close(fetchRelease) }) }
		unblockRebuild := func() { releaseRebuild.Do(func() { close(rebuildRelease) }) }
		t.Cleanup(unblockFetch)
		t.Cleanup(unblockRebuild)

		type result struct {
			res *mcp.CallToolResult
			err error
		}
		fetchDone := make(chan result, 1)
		go func() {
			res, err := env.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "kc_fetch", Arguments: map[string]any{
				"realm":     "demo",
				"resources": "user",
			}})
			fetchDone <- result{res, err}
		}()
		select {
		case <-fetchEntered:
		case <-time.After(5 * time.Second):
			require.FailNow(t, "kc_fetch did not reach the users collection")
		}

		require.NoError(t, env.write(audit0078New))
		reloadDone := make(chan result, 1)
		go func() {
			res, err := env.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "kc_reload"})
			reloadDone <- result{res, err}
		}()

		// The manifest rebuild is held, so the new spec is not ready for both
		// tool families. The raw tools must keep the old spec until then.
		early := ""
		deadline := time.After(5 * time.Second)
	wait:
		for {
			select {
			case <-rebuildEntered:
				break wait
			case <-deadline:
				break wait
			default:
			}
			if prefix := env.rawPrefix(t); prefix != audit0078Old {
				early = prefix
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		assert.Empty(t, early, "kc_reload published a spec to the raw tools before the manifest service was ready")
		assert.Equal(t, audit0078Old, env.rawPrefix(t), "raw tools while the manifest rebuild is held")

		unblockFetch()
		fetched := <-fetchDone
		require.NoError(t, fetched.err)
		require.NotNil(t, fetched.res)
		for _, path := range env.requests() {
			assert.True(t, strings.HasPrefix(path, audit0078Old), "in-flight kc_fetch must keep its spec, sent %s", path)
		}

		unblockRebuild()
		var reloaded result
		select {
		case reloaded = <-reloadDone:
		case <-time.After(10 * time.Second):
			require.FailNow(t, "kc_reload did not finish")
		}
		require.NoError(t, reloaded.err)
		assert.False(t, reloaded.res.IsError, "kc_reload result: %v", reloaded.res.Content)
		assert.Equal(t, audit0078New, env.rawPrefix(t), "raw tools after kc_reload")
		assert.Equal(t, audit0078New, env.manifestPrefix(t), "manifest tools after kc_reload")
	})
}
