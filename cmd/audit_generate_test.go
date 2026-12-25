package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestAuditGenerate(t *testing.T) {
	cli := &CLI{Globals: Globals{SpecPath: testutil.KeycloakSpecPath(t)}}
	spec, err := kcapi.NewSpec(cli.SpecPath)
	require.NoError(t, err)
	withMembership := GenerateCmd{Realm: "first", Format: "json", WithUsers: 1, WithGroups: 1}
	load := func(t *testing.T, path string) manifest.LoadResult {
		t.Helper()
		result, err := manifest.LoadPaths(spec, []string{path})
		require.NoError(t, err)
		return result
	}

	t.Run("toml resources", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "realm.toml")
		cmd := GenerateCmd{Realm: "first", Format: "toml", Output: path}
		require.NoError(t, cmd.Run(nil, cli))
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		var doc struct {
			Resources []map[string]any `toml:"resources"`
		}
		require.NoError(t, toml.Unmarshal(data, &doc))
		require.NotEmpty(t, doc.Resources)
	})

	t.Run("encoding error preserves original", func(t *testing.T) {
		path := writeTestFile(t, "realm.toml", "original = true\n")
		cmd := GenerateCmd{Format: "toml", Overwrite: true}
		require.Error(t, cmd.writeFile(path, map[string]any{"invalid": make(chan int)}))
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, "original = true\n", string(data))
	})

	for _, format := range []string{"json", "yaml"} {
		t.Run("directory overwrite/"+format, func(t *testing.T) {
			cmd := withMembership
			cmd.Output = t.TempDir()
			require.NoError(t, cmd.Run(nil, cli))
			before := load(t, cmd.Output)
			require.NotEmpty(t, before.Relationships)
			next := GenerateCmd{Realm: "second", Format: format, Output: cmd.Output, Overwrite: true}
			err := next.Run(nil, cli)
			after := load(t, cmd.Output)
			if err != nil {
				require.Equal(t, before, after)
				return
			}
			require.Empty(t, after.Relationships)
			require.Len(t, after.Resources, 1)
			require.Equal(t, "second", after.Resources[0].Data["realm"])
		})
	}

	t.Run("stdout one manifest", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "generated.json")
		out, err := os.Create(path)
		require.NoError(t, err)
		saved := os.Stdout
		os.Stdout = out
		defer func() { os.Stdout = saved }()
		err = withMembership.Run(nil, cli)
		os.Stdout = saved
		require.NoError(t, out.Close())
		require.NoError(t, err)
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		require.True(t, json.Valid(data), "stdout must be one JSON document")
		result := load(t, path)
		require.Len(t, result.Resources, 3)
		require.Len(t, result.Relationships, 1)
	})
}
