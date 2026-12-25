package cmd

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestAudit0072EmptyExportReplay(t *testing.T) {
	for _, tc := range []struct {
		name, file, content string
	}{
		{"empty-directory", "", ""},
		{"unsupported-only", "export.toml", "resources = []"},
		{"unrelated-object", "other.json", `{"other":[]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.file != "" {
				require.NoError(t, os.WriteFile(filepath.Join(dir, tc.file), []byte(tc.content), 0o600))
			}
			server, requests := recordingServer(t, http.StatusCreated)
			report := writeTestFile(t, "results.json", "keep")
			upload := UploadCmd{InputFiles: []string{dir}, Format: "json", Output: report, Force: true}

			assert.Error(t, upload.Run(nil, testCLI(t, server.URL)))
			assert.Empty(t, requests())
			data, err := os.ReadFile(report)
			require.NoError(t, err)
			assert.Equal(t, "keep", string(data))
		})
	}

	for _, format := range []string{"json", "yaml"} {
		t.Run(format, func(t *testing.T) {
			server, requests := recordingServer(t, http.StatusCreated)
			cli := testCLI(t, server.URL)
			export := filepath.Join(t.TempDir(), "export."+format)
			fetch := FetchCmd{Realm: "demo", Resources: "user", Depth: 1, Format: format, Output: export}
			require.NoError(t, fetch.Run(nil, cli))
			data, err := os.ReadFile(export)
			require.NoError(t, err)
			if format == "json" {
				require.JSONEq(t, `{"resources":[]}`, string(data))
			} else {
				require.YAMLEq(t, "resources: []", string(data))
			}

			before := requests()
			upload := UploadCmd{InputFiles: []string{export}, Format: "json", Output: filepath.Join(t.TempDir(), "results.json")}
			require.NoError(t, upload.Run(nil, cli))
			assert.Equal(t, before, requests(), "empty replay must not contact Keycloak")
			results, err := os.ReadFile(upload.Output)
			require.NoError(t, err)
			assert.JSONEq(t, "[]", string(results))
		})
	}

	t.Run("mixed-input", func(t *testing.T) {
		server, requests := recordingServer(t, http.StatusCreated)
		dir := filepath.Dir(writeTestFile(t, "export.toml", "resources = []"))
		user := writeTestFile(t, "user.json", userManifestJSON)
		upload := UploadCmd{InputFiles: []string{dir, user}, Format: "json", Output: filepath.Join(t.TempDir(), "results.json")}

		require.NoError(t, upload.Run(nil, testCLI(t, server.URL)))
		assert.Contains(t, requests(), "POST /admin/realms/demo/users")
	})

	t.Run("relationship-only", func(t *testing.T) {
		server, _ := recordingServer(t, http.StatusCreated)
		input := writeTestFile(t, "links.json", `{"relationships":[{"kind":"user-group-membership","path":"demo/users/alice/groups/new-group"}]}`)
		upload := UploadCmd{InputFiles: []string{input}, DryRun: true, Format: "json", Output: filepath.Join(t.TempDir(), "results.json")}

		require.NoError(t, upload.Run(nil, testCLI(t, server.URL)))
		data, err := os.ReadFile(upload.Output)
		require.NoError(t, err)
		var results []manifest.ApplyResult
		require.NoError(t, json.Unmarshal(data, &results))
		require.Len(t, results, 1)
		assert.Equal(t, "relationship", results[0].Resource)
		assert.Equal(t, "dry-run", results[0].Action)
	})
}
