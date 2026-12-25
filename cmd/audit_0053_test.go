package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestAudit0053UploadReport(t *testing.T) {
	input := []string{writeTestFile(t, "user.json", userManifestJSON)}
	existing := writeTestFile(t, "results.json", "keep")
	for _, tc := range []struct {
		name, path string
		force      bool
	}{
		{"missing-parent", filepath.Join(t.TempDir(), "missing", "results.json"), false},
		{"forced-directory", t.TempDir(), true},
		{"existing-file", existing, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, requests := recordingServer(t, http.StatusCreated)
			cmd := UploadCmd{InputFiles: input, Format: "json", Output: tc.path, Force: tc.force}

			err := cmd.Run(nil, testCLI(t, server.URL))

			assert.Error(t, err)
			assert.Empty(t, requests(), "reject the report destination before contacting Keycloak")
			if tc.path == existing {
				data, err := os.ReadFile(existing)
				require.NoError(t, err)
				assert.Equal(t, "keep", string(data))
			}
		})
	}

	for _, tc := range []struct {
		name            string
		status          int
		collision       bool
		continueOnError bool
	}{
		{"valid-report", http.StatusCreated, false, false},
		{"failed-apply", http.StatusInternalServerError, false, false},
		{"late-collision", http.StatusCreated, true, false},
		{"both-fail", http.StatusInternalServerError, true, false},
		{"continue-both-fail", http.StatusInternalServerError, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "results.json")
			var posted atomic.Bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					writeMissingUserLookup(t, w, r)
					return
				}
				assert.Equal(t, http.MethodPost, r.Method)
				assert.Equal(t, "/admin/realms/demo/users", r.URL.Path)
				posted.Store(true)
				if tc.collision {
					// Another writer claims the path after preflight, before the POST returns.
					assert.NoError(t, os.WriteFile(path, []byte("keep"), 0o600))
				}
				w.WriteHeader(tc.status)
			}))
			defer server.Close()
			cmd := UploadCmd{InputFiles: input, Format: "json", Output: path, ContinueOnError: tc.continueOnError}

			err := cmd.Run(nil, testCLI(t, server.URL))

			assert.True(t, posted.Load(), "expected POST /admin/realms/demo/users")
			if tc.status == http.StatusInternalServerError {
				assert.ErrorContains(t, err, "upload failed")
				assert.ErrorContains(t, err, "(500)")
			} else if !tc.collision {
				require.NoError(t, err)
			}
			data, readErr := os.ReadFile(path)
			require.NoError(t, readErr)
			if tc.collision {
				assert.ErrorContains(t, err, path)
				assert.Equal(t, "keep", string(data))
				return
			}

			var results []manifest.ApplyResult
			require.NoError(t, json.Unmarshal(data, &results))
			require.Len(t, results, 1)
			assert.Equal(t, "alice", results[0].Name)
			assert.Equal(t, tc.status, results[0].Status)
			if tc.status == http.StatusInternalServerError {
				assert.Equal(t, "failed", results[0].Action)
				assert.NotEmpty(t, results[0].Error)
			} else {
				assert.Equal(t, "created", results[0].Action)
			}
		})
	}
}
