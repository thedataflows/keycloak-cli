package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/alecthomas/kong"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
)

// runBinary runs the built CLI in an empty directory with a clean environment,
// so no local .env file and no inherited variable changes the result.
func runBinary(t *testing.T, dir string, env []string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(mcpBinary, args...)
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestAdminToken_DebugLogDoesNotPrintPassword(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"access_token": "tok", "refresh_token": "ref", "token_type": "Bearer", "expires_in": 60})
	}))
	defer server.Close()

	out, err := runBinary(t, t.TempDir(), []string{},
		"--log-level", "debug", "--keycloak-base-url", server.URL, "--spec-path", testutil.KeycloakSpecPath(t),
		"admin-token", "--password", "hunter2-secret", "--set-env=false")
	require.NoError(t, err, out)
	assert.NotContains(t, out, "hunter2-secret")
}
func TestEffectiveTimeout_SubSecondIsUsedAsGiven(t *testing.T) {
	tests := []struct {
		name string
		in   time.Duration
		want time.Duration
	}{
		{"sub-second", 300 * time.Millisecond, 300 * time.Millisecond},
		{"seconds", 7 * time.Second, 7 * time.Second},
		{"zero falls back to default", 0, 5 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := Globals{Timeout: tt.in}
			assert.Equal(t, tt.want, g.effectiveTimeout())
		})
	}
}

// The timeout applies to each request. A command that makes many requests can
// run longer than the timeout in total.
func TestGraphNeighborsCmdRun_TimeoutIsPerRequest(t *testing.T) {
	var mu sync.Mutex
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		mu.Unlock()
		time.Sleep(150 * time.Millisecond)
		if r.URL.Path == "/admin/realms/demo/users" {
			writeCompareJSON(t, w, []map[string]interface{}{{"id": "alice-id", "username": "alice"}})
			return
		}
		writeCompareJSON(t, w, []map[string]interface{}{})
	}))
	defer server.Close()

	setValidAdminTokens(t)
	cmd := &GraphNeighborsCmd{Type: "users", Name: "alice", Realm: "demo"}
	cli := &CLI{Globals: Globals{KeycloakBaseURL: server.URL, SpecPath: testutil.KeycloakSpecPath(t), Timeout: 400 * time.Millisecond}}

	require.NoError(t, cmd.Run(nil, cli))
	assert.GreaterOrEqual(t, requests, 4)
}

// Bare environment names must not set flags that delete or overwrite.
func TestDangerousFlagsIgnoreBareEnv(t *testing.T) {
	for _, name := range []string{"DELETE", "FORCE", "OVERWRITE", "DRY_RUN", "RECONCILE"} {
		t.Setenv(name, "true")
	}
	parse := func(args ...string) CLI {
		var cli CLI
		parser, err := kong.New(&cli, kong.Name("keycloak-cli"), kong.Exit(func(int) {}), kong.DefaultEnvars(""))
		require.NoError(t, err)
		_, err = parser.Parse(append([]string{"--spec-path", "spec.json"}, args...))
		require.NoError(t, err)
		return cli
	}

	upload := parse("upload", "x.json").Upload
	assert.False(t, upload.Delete, "upload --delete")
	assert.False(t, upload.Force, "upload --force")
	assert.False(t, upload.DryRun, "upload --dry-run")
	assert.False(t, upload.Reconcile, "upload --reconcile")
	assert.False(t, parse("compare", "x.json").Compare.Force, "compare --force")
	assert.False(t, parse("fetch").Fetch.Force, "fetch --force")
	assert.False(t, parse("generate").Generate.Overwrite, "generate --overwrite")
}

// A variable from the process environment wins over the same name in .env.
func TestRun_EnvironmentWinsOverDotEnvFile(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".env"), []byte("LOG_LEVEL=not-a-level\n"), 0o644))

	out, err := runBinary(t, dir, []string{"LOG_LEVEL=info"},
		"--spec-path", testutil.KeycloakSpecPath(t), "invoke", "--list", "no-such-operation")
	require.NoError(t, err, out)
}
