package cmd

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"github.com/thedataflows/keycloak-cli/v2/pkg/auth"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestCompareCmdRun(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/admin/realms/demo/users":
			writeCompareJSON(t, w, []map[string]interface{}{{"id": "user-1", "username": "alice", "enabled": true}})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.RequestURI())
		}
	}))
	defer server.Close()

	setValidAdminTokens(t)
	manifestPath := filepath.Join(t.TempDir(), "user.json")
	require.NoError(t, os.WriteFile(manifestPath, []byte(`[{"type":"user","realm":"demo","data":{"username":"alice","enabled":true}}]`), 0o644))

	cmd := &CompareCmd{InputFiles: []string{manifestPath}, Realm: "demo", Format: "json"}
	cli := &CLI{Globals: Globals{KeycloakBaseURL: server.URL, SpecPath: testutil.KeycloakSpecPath(t), Timeout: time.Second}}

	err := cmd.Run(nil, cli)
	assert.NoError(t, err)
}

func TestCompareCmdRunReturnsMismatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/admin/realms/demo/users":
			writeCompareJSON(t, w, []map[string]interface{}{{"id": "user-1", "username": "alice", "enabled": false}})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.RequestURI())
		}
	}))
	defer server.Close()

	setValidAdminTokens(t)
	outputPath := filepath.Join(t.TempDir(), "report.json")
	manifestPath := filepath.Join(t.TempDir(), "user.json")
	require.NoError(t, os.WriteFile(manifestPath, []byte(`[{"type":"user","realm":"demo","data":{"username":"alice","enabled":true}}]`), 0o644))

	cmd := &CompareCmd{InputFiles: []string{manifestPath}, Realm: "demo", Format: "json", Output: outputPath, Force: true}
	cli := &CLI{Globals: Globals{KeycloakBaseURL: server.URL, SpecPath: testutil.KeycloakSpecPath(t), Timeout: time.Second}}

	err := cmd.Run(nil, cli)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "comparison failed")

	report, readErr := os.ReadFile(outputPath)
	require.NoError(t, readErr)
	assert.Contains(t, string(report), "mismatchedResources")
	assert.Contains(t, string(report), "\"match\": false")
}

func TestCompareCmdResolveRealm(t *testing.T) {
	cmd := &CompareCmd{}
	// A spec with no path has the built-in tables of the registry.
	spec, err := kcapi.NewSpecFromBytes([]byte(`{"openapi":"3.0.3","info":{"title":"none","version":"0"},"paths":{}}`))
	require.NoError(t, err)
	realm, err := cmd.resolveRealm(spec, manifest.LoadResult{Resources: []manifest.Resource{{Type: "realm", Realm: "demo", Data: map[string]interface{}{"realm": "demo"}}}})
	require.NoError(t, err)
	assert.Equal(t, "demo", realm)

	_, err = cmd.resolveRealm(spec, manifest.LoadResult{Resources: []manifest.Resource{
		{Type: "realm", Realm: "demo", Data: map[string]interface{}{"realm": "demo"}},
		{Type: "realm", Realm: "other", Data: map[string]interface{}{"realm": "other"}},
	}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "multiple realms")
}

func setValidAdminTokens(t *testing.T) {
	t.Helper()
	previousAccessToken, hadAccessToken := os.LookupEnv(auth.AccessTokenEnvVar)
	previousRefreshToken, hadRefreshToken := os.LookupEnv(auth.RefreshTokenEnvVar)
	t.Cleanup(func() {
		if hadAccessToken {
			require.NoError(t, os.Setenv(auth.AccessTokenEnvVar, previousAccessToken))
		} else {
			require.NoError(t, os.Unsetenv(auth.AccessTokenEnvVar))
		}
		if hadRefreshToken {
			require.NoError(t, os.Setenv(auth.RefreshTokenEnvVar, previousRefreshToken))
		} else {
			require.NoError(t, os.Unsetenv(auth.RefreshTokenEnvVar))
		}
	})
	require.NoError(t, os.Setenv(auth.AccessTokenEnvVar, validCompareAccessToken()))
	require.NoError(t, os.Setenv(auth.RefreshTokenEnvVar, ""))
}

func validCompareAccessToken() string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"exp":4102444800}`))
	return strings.Join([]string{header, payload, ""}, ".")
}

func writeCompareJSON(t *testing.T, writer http.ResponseWriter, payload interface{}) {
	t.Helper()
	writer.Header().Set("Content-Type", "application/json")
	require.NoError(t, json.NewEncoder(writer).Encode(payload))
}

func TestCompareCmdRun_ExistingOutputFailsBeforeAnyRequest(t *testing.T) {
	server, requests := recordingServer(t, http.StatusOK)
	cmd := &CompareCmd{InputFiles: []string{writeTestFile(t, "user.json", userManifestJSON)},
		Realm: "demo", Format: "json", Output: writeTestFile(t, "report.json", "keep")}

	err := cmd.Run(nil, testCLI(t, server.URL))

	require.ErrorContains(t, err, "already exists")
	assert.Empty(t, requests())
}

// The report file is created only after the requests: a run that fails
// during the requests leaves no file.
func TestCompareCmdRun_OutputFileNotCreatedDuringRequests(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "report.json")
	var requests, existed atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if _, err := os.Stat(outputPath); err == nil {
			existed.Add(1)
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	cmd := &CompareCmd{InputFiles: []string{writeTestFile(t, "user.json", userManifestJSON)},
		Realm: "demo", Format: "json", Output: outputPath}

	require.Error(t, cmd.Run(nil, testCLI(t, server.URL)))

	require.Positive(t, requests.Load())
	assert.Zero(t, existed.Load())
}

// TestCompareCmdRun_FetchesNestedTypesOfManifest: a manifest with a nested
// object (a role of a client) is compared with the nested objects of the
// server. The other child types of the client are not in the manifest and
// are not a difference.
func TestCompareCmdRun_FetchesNestedTypesOfManifest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/admin/realms/demo/clients":
			writeCompareJSON(t, w, []map[string]interface{}{{"id": "c1", "clientId": "app"}})
		case "/admin/realms/demo/clients/c1/roles":
			writeCompareJSON(t, w, []map[string]interface{}{{"id": "r1", "name": "reader", "clientRole": true, "containerId": "c1"}})
		case "/admin/realms/demo/clients/c1/protocol-mappers/models":
			writeCompareJSON(t, w, []map[string]interface{}{{"id": "m1", "name": "locale", "protocol": "openid-connect"}})
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer server.Close()

	setValidAdminTokens(t)
	manifestPath := filepath.Join(t.TempDir(), "client.json")
	require.NoError(t, os.WriteFile(manifestPath, []byte(`[
		{"type":"client","realm":"demo","data":{"clientId":"app"}},
		{"type":"role","realm":"demo","parentType":"client","data":{"name":"reader","clientRole":true,"clientUuid":"c1"}}
	]`), 0o644))

	cmd := &CompareCmd{InputFiles: []string{manifestPath}, Realm: "demo", Format: "json", Output: filepath.Join(t.TempDir(), "report.json")}
	cli := &CLI{Globals: Globals{KeycloakBaseURL: server.URL, SpecPath: testutil.KeycloakSpecPath(t), Timeout: time.Second}}
	require.NoError(t, cmd.Run(nil, cli))

	// A role of the client that the server does not have is a difference.
	require.NoError(t, os.WriteFile(manifestPath, []byte(`[
		{"type":"client","realm":"demo","data":{"clientId":"app"}},
		{"type":"role","realm":"demo","parentType":"client","data":{"name":"writer","clientRole":true,"clientUuid":"c1"}}
	]`), 0o644))
	cmd.Force = true
	require.Error(t, cmd.Run(nil, cli))
}
