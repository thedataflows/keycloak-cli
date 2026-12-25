//go:build linux

package output_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
	"github.com/thedataflows/keycloak-cli/v2/pkg/output"
)

func TestAudit0046ForcedDirectoryExportPreservesFileMode(t *testing.T) {
	spec := bundledSpec(t)
	previous := []manifest.Resource{audit0046User("alice", "old@example.test")}
	next := []manifest.Resource{audit0046User("alice", "new@example.test")}

	for _, mode := range []os.FileMode{0o600, 0o640} {
		t.Run(fmt.Sprintf("%04o", mode), func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "demo__user__uid-alice.json")
			require.NoError(t, output.WriteResourcesToDir(dir, spec, previous, nil, "json", false))
			require.NoError(t, os.Chmod(path, mode))

			require.NoError(t, output.WriteResourcesToDir(dir, spec, next, nil, "json", true))

			loaded, err := manifest.LoadPaths(spec, []string{dir})
			require.NoError(t, err)
			require.Equal(t, audit0046UserKeys(next), audit0046UserKeys(loaded.Resources))
			info, err := os.Stat(path)
			require.NoError(t, err)
			require.Equal(t, mode, info.Mode().Perm(), "forced export changed file permissions")
		})
	}
}

func TestAudit0046ForcedSmallerExportThroughDirectorySymlink(t *testing.T) {
	spec := bundledSpec(t)
	alice := audit0046User("alice", "old@example.test")
	bob := audit0046User("bob", "bob@example.test")
	next := []manifest.Resource{audit0046User("alice", "new@example.test")}

	for _, tt := range []struct {
		name          string
		resources     []manifest.Resource
		relationships []manifest.RelationshipOperation
	}{
		{"stale_user", []manifest.Resource{alice, bob}, nil},
		{"stale_relationship", []manifest.Resource{alice}, []manifest.RelationshipOperation{audit0046Link("old-group")}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			link := filepath.Join(t.TempDir(), "export")
			require.NoError(t, os.Symlink(dir, link))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("keep me"), 0o600))
			require.NoError(t, output.WriteResourcesToDir(dir, spec, tt.resources, tt.relationships, "json", false))
			before := audit0046Snapshot(t, dir)

			err := output.WriteResourcesToDir(link, spec, next, nil, "json", true)

			after := audit0046Snapshot(t, dir)
			require.Equal(t, "keep me", after["notes.txt"])
			if err != nil {
				require.Empty(t, audit0046Diff(before, after), "refused export changed the target directory")
				return
			}
			loaded, err := manifest.LoadPaths(spec, []string{dir})
			require.NoError(t, err)
			require.Equal(t, audit0046UserKeys(next), audit0046UserKeys(loaded.Resources))
			require.Empty(t, loaded.Relationships, "forced export left stale relationships")
		})
	}
}
