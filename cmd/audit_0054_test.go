package cmd

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// Issue 0054. A dangling symlink is a deterministic stand-in for a file that
// another writer creates after the existence check: a check that follows the
// link sees no file, but exclusive creation sees a directory entry.
func TestAudit0054FilePublication(t *testing.T) {
	input := []string{writeTestFile(t, "user.json", userManifestJSON)}
	readFile := func(t *testing.T, path string) string {
		t.Helper()
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		return string(data)
	}
	claimedPath := func(t *testing.T, name string) (link, target string) {
		t.Helper()
		dir := t.TempDir()
		link, target = filepath.Join(dir, name), filepath.Join(dir, "claimed-"+name)
		require.NoError(t, os.Symlink(target, link))
		return link, target
	}
	assertUntouched := func(t *testing.T, link, target string) {
		t.Helper()
		info, err := os.Lstat(link)
		require.NoError(t, err)
		assert.NotZero(t, info.Mode()&os.ModeSymlink, "the competing entry must stay in place")
		_, err = os.Lstat(target)
		assert.ErrorIs(t, err, os.ErrNotExist, "the losing writer must not create or truncate a file")
	}

	for _, tc := range []struct {
		name    string
		publish func(t *testing.T, path string) error
	}{
		{"upload report", func(t *testing.T, path string) error {
			server, _ := recordingServer(t, http.StatusCreated)
			cmd := UploadCmd{InputFiles: input, Format: "json", Output: path}
			return cmd.Run(nil, testCLI(t, server.URL))
		}},
		{"generate file", func(t *testing.T, path string) error {
			cmd := GenerateCmd{Realm: "first", Format: "json", Output: path}
			return cmd.Run(nil, &CLI{Globals: Globals{SpecPath: testutil.KeycloakSpecPath(t)}})
		}},
	} {
		t.Run("no overwrite/"+tc.name, func(t *testing.T) {
			link, target := claimedPath(t, "out.json")

			err := tc.publish(t, link)

			assert.ErrorContains(t, err, link, "a collision must fail and name the path")
			assertUntouched(t, link, target)
		})
	}

	t.Run("existing file without force is refused", func(t *testing.T) {
		server, requests := recordingServer(t, http.StatusCreated)
		path := writeTestFile(t, "results.json", "keep")
		cmd := UploadCmd{InputFiles: input, Format: "json", Output: path}

		err := cmd.Run(nil, testCLI(t, server.URL))

		assert.ErrorContains(t, err, "already exists")
		assert.Empty(t, requests())
		assert.Equal(t, "keep", readFile(t, path))
	})

	t.Run("forced overwrite replaces the file", func(t *testing.T) {
		server, _ := recordingServer(t, http.StatusCreated)
		path := writeTestFile(t, "results.json", "keep")
		cmd := UploadCmd{InputFiles: input, Format: "json", Output: path, Force: true}

		require.NoError(t, cmd.Run(nil, testCLI(t, server.URL)))

		var results []manifest.ApplyResult
		require.NoError(t, json.Unmarshal([]byte(readFile(t, path)), &results))
		require.Len(t, results, 1)
		assert.Equal(t, "alice", results[0].Name)
	})

	t.Run("generate overwrite replaces the file", func(t *testing.T) {
		path := writeTestFile(t, "realm.json", "keep")
		cmd := GenerateCmd{Realm: "first", Format: "json", Output: path, Overwrite: true}

		require.NoError(t, cmd.Run(nil, &CLI{Globals: Globals{SpecPath: testutil.KeycloakSpecPath(t)}}))

		assert.True(t, json.Valid([]byte(readFile(t, path))))
	})

	t.Run("failed forced write preserves the previous file", func(t *testing.T) {
		server, _ := recordingServer(t, http.StatusCreated)
		path := writeTestFile(t, "results.json", "keep")
		// The command opens the destination, then the writer fails.
		cmd := UploadCmd{InputFiles: input, Format: "unsupported", Output: path, Force: true}

		err := cmd.Run(nil, testCLI(t, server.URL))

		assert.ErrorContains(t, err, "unsupported format")
		assert.Equal(t, "keep", readFile(t, path), "publish only a complete, closed replacement")
	})

	t.Run("standard output stays open", func(t *testing.T) {
		server, _ := recordingServer(t, http.StatusCreated)
		stdout, err := os.Create(filepath.Join(t.TempDir(), "stdout.json"))
		require.NoError(t, err)
		saved := os.Stdout
		os.Stdout = stdout
		t.Cleanup(func() { os.Stdout = saved })
		cmd := UploadCmd{InputFiles: input, Format: "json"}

		err = cmd.Run(nil, testCLI(t, server.URL))
		os.Stdout = saved

		require.NoError(t, err)
		_, writeErr := stdout.WriteString("\n")
		assert.NoError(t, writeErr, "the command must not close standard output")
		require.NoError(t, stdout.Close())
		assert.Contains(t, readFile(t, stdout.Name()), "alice")
	})
}
