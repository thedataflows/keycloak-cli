package cmd

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAudit0053UploadReportPreflight(t *testing.T) {
	input := []string{writeTestFile(t, "user.json", userManifestJSON)}

	t.Run("cannot-stage", func(t *testing.T) {
		// Leave room for /r but not a staging directory, without assuming PATH_MAX.
		dir := t.TempDir()
		for width := 128; width >= 2; {
			next := filepath.Join(dir, strings.Repeat("d", width))
			_, err := os.Stat(filepath.Join(next, "r"))
			if !errors.Is(err, os.ErrNotExist) {
				width /= 2
				continue
			}
			require.NoError(t, os.Mkdir(next, 0o700))
			dir = next
		}
		path := filepath.Join(dir, "r")
		require.DirExists(t, dir)
		_, err := os.Lstat(path)
		require.ErrorIs(t, err, os.ErrNotExist)
		require.ErrorIs(t, os.Mkdir(filepath.Join(dir, "stage"), 0o700), syscall.ENAMETOOLONG)

		server, requests := recordingServer(t, http.StatusCreated)
		cmd := UploadCmd{InputFiles: input, Format: "json", Output: path}
		err = cmd.Run(nil, testCLI(t, server.URL))

		assert.Error(t, err)
		assert.Empty(t, requests(), "report staging must succeed before contacting Keycloak")
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		assert.Empty(t, entries)
	})

	t.Run("can-stage", func(t *testing.T) {
		server, requests := recordingServer(t, http.StatusCreated)
		path := filepath.Join(t.TempDir(), "r")
		cmd := UploadCmd{InputFiles: input, Format: "json", Output: path}

		require.NoError(t, cmd.Run(nil, testCLI(t, server.URL)))
		assert.Contains(t, requests(), "POST /admin/realms/demo/users")
		assert.FileExists(t, path)
	})
}
