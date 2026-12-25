package cmd

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestAudit0065GeneratePair(t *testing.T) {
	// YAML marshaler registration is process-wide and has no unregister operation.
	const child = "KEYCLOAK_CLI_TEST_0065_CHILD"
	if os.Getenv(child) != "1" {
		exe, err := os.Executable()
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), child+"=1", "TMPDIR="+t.TempDir())
		cmd.WaitDelay = 5 * time.Second
		out, err := cmd.CombinedOutput()
		t.Logf("%s", out)
		require.NoError(t, err)
		return
	}

	cli := &CLI{Globals: Globals{SpecPath: testutil.KeycloakSpecPath(t)}}
	spec, err := kcapi.NewSpec(cli.SpecPath)
	require.NoError(t, err)
	load := func(t *testing.T, dir string) manifest.LoadResult {
		t.Helper()
		got, err := manifest.LoadPaths(spec, []string{dir})
		require.NoError(t, err)
		return got
	}
	seed := GenerateCmd{Output: t.TempDir(), Format: "yaml", Realm: "first", WithUsers: 1, WithGroups: 1}
	require.NoError(t, seed.Run(nil, cli))
	original := load(t, seed.Output)
	require.Len(t, original.Resources, 3)
	require.Len(t, original.Relationships, 1)

	for _, tc := range []struct {
		name      string
		overwrite bool
		failure   string
	}{
		{"success", true, ""},
		{"prepare/overwrite", true, "prepare"},
		{"prepare/fresh", false, "prepare"},
		{"publish/overwrite", true, "publish"},
		{"publish/fresh", false, "publish"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := seed
			next.Output, next.Realm, next.Overwrite = t.TempDir(), "second", tc.overwrite
			if tc.overwrite {
				require.NoError(t, os.CopyFS(next.Output, os.DirFS(seed.Output)))
			}

			if tc.failure == "" {
				require.NoError(t, next.Run(nil, cli))
				got := load(t, next.Output)
				require.Len(t, got.Resources, 3)
				require.Len(t, got.Relationships, 1)
				ids := map[string]any{}
				for _, resource := range got.Resources {
					require.Equal(t, next.Realm, resource.Realm)
					ids[resource.Type] = resource.Data["id"]
				}
				require.Contains(t, ids, "realm")
				require.NotEmpty(t, ids["user"])
				require.NotEmpty(t, ids["group"])
				require.Equal(t, fmt.Sprintf("second/users/%s/groups/%s", ids["user"], ids["group"]), got.Relationships[0].Path)
				return
			}

			prepareErr := errors.New("cannot encode relationships")
			var staged string
			yaml.RegisterCustomMarshaler(func(ops []manifest.RelationshipOperation) ([]byte, error) {
				if tc.failure == "prepare" {
					return nil, prepareErr
				}
				// Unlink only the empty staged file. Its open handle still accepts the
				// encoded data, but publication has no source. The staging name and
				// private folder are not part of the contract, so find the file by state.
				staged = stagedEmptyFile(t, next.Output)
				require.NoError(t, os.Remove(staged))
				type operations []manifest.RelationshipOperation
				return yaml.Marshal(operations(ops))
			})

			err := next.Run(nil, cli)
			if tc.failure == "prepare" {
				require.ErrorIs(t, err, prepareErr)
			} else {
				// The missing staged file is the cause; Lstat or rename may report it.
				require.NotEmpty(t, staged)
				require.ErrorIs(t, err, os.ErrNotExist)
				var pathErr *fs.PathError
				var linkErr *os.LinkError
				switch {
				case errors.As(err, &pathErr):
					require.Equal(t, staged, pathErr.Path)
				case errors.As(err, &linkErr):
					require.Equal(t, staged, linkErr.Old)
				default:
					require.Failf(t, "publication error lost its cause", "%T: %v", err, err)
				}
			}
			if tc.overwrite {
				// Do not print generated user credentials in a failure diff.
				got := load(t, next.Output)
				require.True(t, reflect.DeepEqual(original.Resources, got.Resources), "failed generation replaced the original realm")
				require.Equal(t, original.Relationships, got.Relationships)
			} else {
				entries, err := os.ReadDir(next.Output)
				require.NoError(t, err)
				require.Empty(t, entries)
			}
		})
	}
}

// stagedEmptyFile returns the only empty regular file below dir and requires it
// to sit in a private .export-* folder, so published outputs cannot be hit.
func stagedEmptyFile(t *testing.T, dir string) string {
	t.Helper()
	var empty []string
	require.NoError(t, filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() && info.Size() == 0 {
			empty = append(empty, path)
		}
		return nil
	}))
	require.Len(t, empty, 1, "want one empty staged file")
	rel, err := filepath.Rel(dir, empty[0])
	require.NoError(t, err)
	require.True(t, filepath.IsLocal(rel), "staged file escaped %s: %s", dir, empty[0])
	parts := strings.Split(rel, string(filepath.Separator))
	require.Greater(t, len(parts), 1, "empty file is not staged: %s", rel)
	require.True(t, strings.HasPrefix(parts[0], ".export-"), "empty file is not in a private stage: %s", rel)
	return empty[0]
}
