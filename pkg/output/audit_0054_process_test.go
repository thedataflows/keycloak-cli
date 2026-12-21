//go:build linux

package output

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAudit0054DirectoryPublicationAcrossProcesses(t *testing.T) {
	const childDir = "KEYCLOAK_CLI_TEST_0054_DIR"
	const alice = `{"resources":[{"type":"user","realm":"demo","data":{"username":"alice"}}]}`
	const bob = `{"resources":[{"type":"user","realm":"demo","data":{"username":"bob"}}]}`

	// Model a competing exporter that declines a busy directory instead of waiting.
	if dir := os.Getenv(childDir); dir != "" {
		f, err := os.Open(dir)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, f.Close()) })
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == syscall.EWOULDBLOCK {
			return
		}
		require.NoError(t, err)
		require.NoError(t, checkDirExport(dir, []dirFile{{name: "bob.json"}}, false))
		require.NoError(t, os.Link(filepath.Join(dir, "staged"), filepath.Join(dir, "bob.json")))
		return
	}

	exe, err := os.Executable()
	require.NoError(t, err)
	run := "-test.run=^" + t.Name() + "$"
	publishBob := func(t *testing.T, dir string) {
		t.Helper()
		staged := filepath.Join(dir, "staged")
		require.NoError(t, os.WriteFile(staged, []byte(bob), 0o600))
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, run)
		cmd.Env = append(os.Environ(), childDir+"="+dir)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
		require.NoError(t, os.Remove(staged))
	}

	t.Run("unlocked", func(t *testing.T) {
		dir := t.TempDir()
		publishBob(t, dir)
		require.Equal(t, map[string]string{"bob.json": bob}, audit0054CloseSnapshot(t, dir))
	})

	t.Run("after_recheck", func(t *testing.T) {
		dir := t.TempDir()
		files := []dirFile{{"alice.json", audit0054CloseWriteString(alice)}}
		require.NoError(t, checkDirExport(dir, files, false))
		err := publishChecked(dir, files, false, 0, func() error {
			if err := checkDirExport(dir, files, false); err != nil {
				return err
			}
			// Run the child between the final scan and the first link, not during encoding.
			publishBob(t, dir)
			return nil
		})
		require.NoError(t, err)
		require.Equal(t, map[string]string{"alice.json": alice}, audit0054CloseSnapshot(t, dir))
	})
}
