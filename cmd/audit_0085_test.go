package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/alecthomas/kong"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
)

// TestAudit0085InvokeAcceptsVerbsDeclaredInExtendedSpec (ISSUE 0085): a copy
// of the bundled spec declares HEAD and OPTIONS without an operationId at an
// existing path. The real CLI parser and the invoke command must list both
// verbs and invoke them by --path. A verb that the loaded spec does not
// declare at the path fails without a request. GET as default verb and an
// existing verb keep their current behavior.
func TestAudit0085InvokeAcceptsVerbsDeclaredInExtendedSpec(t *testing.T) {
	const groupsCount = "/admin/realms/{realm}/groups/count"
	specPath := audit0085ExtendedSpec(t, groupsCount)

	tests := []struct {
		name       string
		args       []string // after the global flags
		wantMethod string   // empty: the command must fail without a request
		wantOut    string
	}{
		// RED: declared in the extended spec, rejected by the fixed --verb enum.
		{name: "declared HEAD by path", args: []string{"invoke", "--path", groupsCount, "--verb", "HEAD", "--realm", "demo"}, wantMethod: http.MethodHead, wantOut: "null\n"},
		{name: "declared OPTIONS by path", args: []string{"invoke", "--path", groupsCount, "--verb", "OPTIONS", "--realm", "demo"}, wantMethod: http.MethodOptions, wantOut: "null\n"},
		// Controls: current behavior that must stay.
		{name: "GET default verb by path", args: []string{"invoke", "--path", groupsCount, "--realm", "demo"}, wantMethod: http.MethodGet, wantOut: "{\n  \"count\": 2\n}\n"},
		{name: "existing verb GET by path", args: []string{"invoke", "--path", groupsCount, "--verb", "GET", "--realm", "demo"}, wantMethod: http.MethodGet, wantOut: "{\n  \"count\": 2\n}\n"},
		{name: "undeclared PATCH fails without a request", args: []string{"invoke", "--path", groupsCount, "--verb", "PATCH", "--realm", "demo"}},
		{name: "undeclared TRACE fails without a request", args: []string{"invoke", "--path", groupsCount, "--verb", "TRACE", "--realm", "demo"}},
		{name: "HEAD undeclared at another path fails without a request", args: []string{"invoke", "--path", "/admin/realms/{realm}/users/count", "--verb", "HEAD", "--realm", "demo"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var methods []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				methods = append(methods, r.Method)
				mu.Unlock()
				if r.URL.Path != "/admin/realms/demo/groups/count" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					http.NotFound(w, r)
					return
				}
				if r.Method == http.MethodGet {
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"count":2}`))
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			t.Cleanup(server.Close)

			got, err := audit0085Run(t, server.URL, specPath, tc.args...)

			mu.Lock()
			defer mu.Unlock()
			if tc.wantMethod == "" {
				require.Error(t, err, "an undeclared verb must fail")
				assert.Empty(t, methods, "an undeclared verb must not send a request")
				return
			}
			require.NoError(t, err, "a verb declared in the loaded spec must be accepted")
			assert.Equal(t, []string{tc.wantMethod}, methods, "exactly one request with the declared verb")
			assert.Equal(t, tc.wantOut, got)
		})
	}

	// Control: the library listing already shows the extended verbs.
	t.Run("list shows declared HEAD and OPTIONS", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Errorf("--list must not send a request, got %s %s", r.Method, r.URL.Path)
		}))
		t.Cleanup(server.Close)
		got, err := audit0085Run(t, server.URL, specPath, "invoke", "--list", "/admin/realms/{realm}/groups/count")
		require.NoError(t, err)
		var ops []kcapi.Operation
		require.NoError(t, json.Unmarshal([]byte(got), &ops))
		verbs := map[kcapi.Verb]string{}
		for _, op := range ops {
			if op.Path == groupsCount {
				verbs[op.Verb] = op.ID
			}
		}
		assert.Equal(t, map[kcapi.Verb]string{kcapi.Get: "", "HEAD": "", "OPTIONS": ""}, verbs)
	})
}

// audit0085ExtendedSpec copies the bundled spec and adds HEAD and OPTIONS
// operations without an operationId at path. It returns the copy path.
func audit0085ExtendedSpec(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
	var spec map[string]any
	require.NoError(t, json.Unmarshal(raw, &spec))
	paths, ok := spec["paths"].(map[string]any)
	require.True(t, ok, "spec has no paths")
	item, ok := paths[path].(map[string]any)
	require.True(t, ok, "spec has no path %s", path)
	require.NotContains(t, item, "head", "the bundled spec must not declare HEAD already")
	require.NotContains(t, item, "options", "the bundled spec must not declare OPTIONS already")
	for _, verb := range []string{"head", "options"} {
		item[verb] = map[string]any{
			"tags":      []any{"Groups"},
			"summary":   "Audit 0085 " + verb,
			"responses": map[string]any{"204": map[string]any{"description": "No Content"}},
		}
	}
	out, err := json.Marshal(spec)
	require.NoError(t, err)
	specPath := filepath.Join(t.TempDir(), "extended.spec.json")
	require.NoError(t, os.WriteFile(specPath, out, 0o644))
	return specPath
}

// audit0085Run parses args with the real CLI parser and runs the selected
// command against baseURL and specPath. It returns what the command wrote to
// stdout and the first error from parsing or running.
func audit0085Run(t *testing.T, baseURL, specPath string, args ...string) (string, error) {
	t.Helper()
	setValidAdminTokens(t)
	var cli CLI
	parser, err := kong.New(&cli, kong.Name(APP_NAME), kong.Exit(func(int) {}))
	require.NoError(t, err)
	global := []string{"--spec-path", specPath, "--keycloak-base-url", baseURL, "--timeout", "2s", "--log-level", "error"}
	return audit0081Stdout(t, func() error {
		ctx, err := parser.Parse(append(global, args...))
		if err != nil {
			return err
		}
		return ctx.Run(ctx, &cli)
	})
}
