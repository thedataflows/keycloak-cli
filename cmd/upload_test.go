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
	"time"

	"github.com/alecthomas/kong"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

const userManifestJSON = `[{"type":"user","realm":"demo","data":{"username":"alice","enabled":true}}]`

func writeTestFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return path
}

func testCLI(t *testing.T, baseURL string) *CLI {
	t.Helper()
	setValidAdminTokens(t)
	return &CLI{Globals: Globals{KeycloakBaseURL: baseURL, SpecPath: testutil.KeycloakSpecPath(t), Timeout: time.Second}}
}

func writeMissingUserLookup(t *testing.T, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	switch r.URL.Path {
	case "/admin/realms/demo/users/alice":
		http.NotFound(w, r)
	case "/admin/realms/demo/users":
		writeCompareJSON(t, w, []map[string]any{})
	default:
		t.Errorf("unexpected GET %s", r.URL.Path)
		w.WriteHeader(http.StatusBadRequest)
	}
}

// recordingServer simulates a missing user and answers writes with writeStatus.
func recordingServer(t *testing.T, writeStatus int) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, r.Method+" "+r.URL.Path)
		mu.Unlock()
		if r.Method != http.MethodGet {
			w.WriteHeader(writeStatus)
			return
		}
		writeMissingUserLookup(t, w, r)
	}))
	t.Cleanup(server.Close)
	return server, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), requests...)
	}
}

func TestUploadCmdRun_FailedResourceReturnsErrorAfterOutput(t *testing.T) {
	server, requests := recordingServer(t, http.StatusInternalServerError)
	outputPath := filepath.Join(t.TempDir(), "results.json")
	cmd := &UploadCmd{InputFiles: []string{writeTestFile(t, "user.json", userManifestJSON)},
		ContinueOnError: true, Format: "json", Output: outputPath}

	err := cmd.Run(nil, testCLI(t, server.URL))

	require.Error(t, err)
	assert.Contains(t, requests(), "POST /admin/realms/demo/users")
	data, readErr := os.ReadFile(outputPath)
	require.NoError(t, readErr)
	var results []manifest.ApplyResult
	require.NoError(t, json.Unmarshal(data, &results))
	require.Len(t, results, 1)
	assert.Equal(t, "alice", results[0].Name)
	assert.Equal(t, http.StatusInternalServerError, results[0].Status)
}

func TestUploadCmdRun_ExistingOutputFailsBeforeAnyRequest(t *testing.T) {
	server, requests := recordingServer(t, http.StatusCreated)
	cmd := &UploadCmd{InputFiles: []string{writeTestFile(t, "user.json", userManifestJSON)},
		Format: "json", Output: writeTestFile(t, "results.json", "keep")}

	err := cmd.Run(nil, testCLI(t, server.URL))

	require.ErrorContains(t, err, "already exists")
	assert.Empty(t, requests())
}

// With --force, the old output file stays whole until the results exist.
func TestUploadCmdRun_ForceKeepsOldOutputDuringRequests(t *testing.T) {
	outputPath := writeTestFile(t, "results.json", "keep")
	var mu sync.Mutex
	var seen []string
	var posted bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		content, _ := os.ReadFile(outputPath)
		mu.Lock()
		seen = append(seen, string(content))
		if r.Method == http.MethodPost && r.URL.Path == "/admin/realms/demo/users" {
			posted = true
		}
		mu.Unlock()
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusCreated)
			return
		}
		writeMissingUserLookup(t, w, r)
	}))
	defer server.Close()
	cmd := &UploadCmd{InputFiles: []string{writeTestFile(t, "user.json", userManifestJSON)},
		Format: "json", Output: outputPath, Force: true}

	require.NoError(t, cmd.Run(nil, testCLI(t, server.URL)))

	mu.Lock()
	defer mu.Unlock()
	assert.True(t, posted, "expected POST /admin/realms/demo/users")
	require.NotEmpty(t, seen)
	for _, content := range seen {
		assert.Equal(t, "keep", content)
	}
}

// Without --reconcile, upload must not remove a relationship that the manifest
// does not list.
func TestUploadCmdRun_DoesNotRemoveUnlistedRelationshipsByDefault(t *testing.T) {
	var mu sync.Mutex
	var deletes []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/admin/realms/demo/users/alice/groups":
			writeCompareJSON(t, w, []map[string]interface{}{{"id": "old-group", "name": "old"}})
		case r.Method == http.MethodGet && r.URL.Path == "/admin/realms/demo/users":
			writeCompareJSON(t, w, []map[string]interface{}{{"id": "alice", "username": "alice"}})
		case r.Method == http.MethodGet && r.URL.Path == "/admin/realms/demo/groups":
			writeCompareJSON(t, w, []map[string]interface{}{{"id": "old-group", "name": "old"}})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/admin/realms/demo/"):
			writeCompareJSON(t, w, []map[string]interface{}{})
		case r.Method == http.MethodDelete:
			mu.Lock()
			deletes = append(deletes, r.URL.Path)
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer server.Close()
	manifestPath := writeTestFile(t, "rel.json",
		`{"relationships":[{"kind":"user-group-membership","path":"demo/users/alice/groups/new-group"}]}`)
	cmd := &UploadCmd{InputFiles: []string{manifestPath}, Format: "json", Output: filepath.Join(t.TempDir(), "results.json")}

	require.NoError(t, cmd.Run(nil, testCLI(t, server.URL)))

	assert.Empty(t, deletes)
}

func TestUploadCmd_ReconcileFlag(t *testing.T) {
	parse := func(args ...string) UploadCmd {
		var cli CLI
		parser, err := kong.New(&cli, kong.Name("keycloak-cli"), kong.Exit(func(int) {}))
		require.NoError(t, err)
		_, err = parser.Parse(append([]string{"--spec-path", "spec.json", "upload"}, args...))
		require.NoError(t, err)
		return cli.Upload
	}

	assert.False(t, parse("x.json").Reconcile, "default")
	assert.True(t, parse("--reconcile", "x.json").Reconcile)
}

// TestCountApplied_WarningIsNotAResource: the count of the upload summary has
// the objects and the relationships, not the warning results.
func TestCountApplied_WarningIsNotAResource(t *testing.T) {
	results := []manifest.ApplyResult{{Action: "created"}, {Action: "warning"}, {Action: "failed"}, {Action: "warning"}, {Action: "unchanged"}}
	assert.Equal(t, 3, countApplied(results))
}
