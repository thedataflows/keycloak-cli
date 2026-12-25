package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
)

// audit0073Hit is one token request that reached a fake Keycloak server.
type audit0073Hit struct{ path, username string }

// audit0073Server records token requests so a test can tell which base URL the
// binary used. The names A, B, C and P stand for the .env, .local.env,
// .development.env and process values.
func audit0073Server(t *testing.T) (string, func() []audit0073Hit) {
	t.Helper()
	var mu sync.Mutex
	var hits []audit0073Hit
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mu.Lock()
		hits = append(hits, audit0073Hit{path: r.URL.Path, username: r.FormValue("username")})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "refresh_token": "ref", "token_type": "Bearer", "expires_in": 60})
	}))
	t.Cleanup(server.Close)
	return server.URL, func() []audit0073Hit {
		mu.Lock()
		defer mu.Unlock()
		return append([]audit0073Hit(nil), hits...)
	}
}

// TestAudit0073OptionalEnvironmentFilesLoadIndependently runs the built binary
// in an empty directory. The command admin-token shows which base URL, realm
// and username the loaded files and process variables gave.
func TestAudit0073OptionalEnvironmentFilesLoadIndependently(t *testing.T) {
	const (
		envFile   = ".env"
		localFile = ".local.env"
		devFile   = ".development.env"
	)
	tests := []struct {
		name      string
		process   []string
		files     map[string]string
		wantHit   string // A, B, C or P: the server that must get the request
		wantRealm string
		wantUser  string
	}{
		// Positive controls: these pass on the current loader.
		{name: "env-file-alone", files: map[string]string{envFile: "KEYCLOAK_BASE_URL={A}\n"}, wantHit: "A", wantRealm: "master", wantUser: "admin"},
		{name: "earlier-files-win-duplicate-keys", files: map[string]string{
			envFile:   "KEYCLOAK_BASE_URL={A}\nKEYCLOAK_USERNAME=first\n",
			localFile: "KEYCLOAK_BASE_URL={B}\nKEYCLOAK_USERNAME=second\n",
			devFile:   "KEYCLOAK_BASE_URL={C}\nKEYCLOAK_USERNAME=third\n",
		}, wantHit: "A", wantRealm: "master", wantUser: "first"},
		{name: "earlier-file-wins-across-skipped-middle", files: map[string]string{
			envFile: "KEYCLOAK_BASE_URL={A}\nKEYCLOAK_USERNAME=first\n",
			devFile: "KEYCLOAK_BASE_URL={C}\nKEYCLOAK_USERNAME=third\n",
		}, wantHit: "A", wantRealm: "master", wantUser: "first"},
		{name: "process-wins-over-all-files", process: []string{"KEYCLOAK_BASE_URL={P}", "KEYCLOAK_USERNAME=process"}, files: map[string]string{
			envFile:   "KEYCLOAK_BASE_URL={A}\nKEYCLOAK_USERNAME=first\n",
			localFile: "KEYCLOAK_BASE_URL={B}\nKEYCLOAK_USERNAME=second\n",
		}, wantHit: "P", wantRealm: "master", wantUser: "process"},

		// RED on the current loader: the first missing file stops the load.
		{name: "local-file-alone", files: map[string]string{localFile: "KEYCLOAK_BASE_URL={B}\n"}, wantHit: "B", wantRealm: "master", wantUser: "admin"},
		{name: "development-file-alone", files: map[string]string{devFile: "KEYCLOAK_BASE_URL={C}\n"}, wantHit: "C", wantRealm: "master", wantUser: "admin"},
		{name: "development-file-after-skipped-local-file", files: map[string]string{
			envFile: "KEYCLOAK_REALM=alpha\nKEYCLOAK_USERNAME=early\n",
			devFile: "KEYCLOAK_BASE_URL={C}\n",
		}, wantHit: "C", wantRealm: "alpha", wantUser: "early"},
		{name: "local-file-wins-over-development-file", files: map[string]string{
			localFile: "KEYCLOAK_BASE_URL={B}\nKEYCLOAK_USERNAME=second\n",
			devFile:   "KEYCLOAK_BASE_URL={C}\nKEYCLOAK_USERNAME=third\n",
		}, wantHit: "B", wantRealm: "master", wantUser: "second"},
		{name: "process-wins-over-file-after-skipped-file", process: []string{"KEYCLOAK_USERNAME=process"}, files: map[string]string{
			devFile: "KEYCLOAK_BASE_URL={C}\nKEYCLOAK_USERNAME=third\n",
		}, wantHit: "C", wantRealm: "master", wantUser: "process"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			urls := map[string]string{}
			hits := map[string]func() []audit0073Hit{}
			for _, name := range []string{"A", "B", "C", "P"} {
				urls[name], hits[name] = audit0073Server(t)
			}
			replacer := strings.NewReplacer("{A}", urls["A"], "{B}", urls["B"], "{C}", urls["C"], "{P}", urls["P"])

			dir := t.TempDir()
			for name, content := range tt.files {
				require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(replacer.Replace(content)), 0o600))
			}
			env := []string{}
			for _, entry := range tt.process {
				env = append(env, replacer.Replace(entry))
			}

			out, err := runBinary(t, dir, env, "--timeout", "2s", "--spec-path", testutil.KeycloakSpecPath(t), "admin-token", "--set-env=false")
			require.NoError(t, err, out)

			for name, get := range hits {
				if name == tt.wantHit {
					continue
				}
				assert.Empty(t, get(), "server %s must not get a request", name)
			}
			got := hits[tt.wantHit]()
			require.NotEmpty(t, got, "server %s must get the token request", tt.wantHit)
			assert.Equal(t, "/realms/"+tt.wantRealm+"/protocol/openid-connect/token", got[0].path)
			assert.Equal(t, tt.wantUser, got[0].username)
		})
	}
}

// TestAudit0073InvalidEnvironmentFileIsReportedSafely checks that an existing
// file that does not parse stops the command with an error that names the
// file and does not show its content. The file next to it is valid, and the
// fake server must get no request.
func TestAudit0073InvalidEnvironmentFileIsReportedSafely(t *testing.T) {
	const canary = "canary-secret-value-0073"
	// A quoted value with no closing quote does not parse.
	invalid := "KEYCLOAK_PASSWORD=\"" + canary + "\n"
	for _, bad := range []string{".env", ".local.env", ".development.env"} {
		t.Run(strings.TrimSuffix(strings.TrimPrefix(bad, "."), ".env")+"-file", func(t *testing.T) {
			url, hits := audit0073Server(t)
			dir := t.TempDir()
			for _, name := range []string{".env", ".local.env", ".development.env"} {
				content := "KEYCLOAK_BASE_URL=" + url + "\n"
				if name == bad {
					content = invalid
				}
				require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
			}

			out, err := runBinary(t, dir, []string{}, "--timeout", "2s", "--spec-path", testutil.KeycloakSpecPath(t), "admin-token", "--set-env=false")

			require.Error(t, err, out)
			assert.Contains(t, out, bad, "the error must name the invalid file")
			assert.NotContains(t, out, canary, "the error must not show file content")
			assert.Empty(t, hits(), "no request may start after an invalid file")
		})
	}
}
