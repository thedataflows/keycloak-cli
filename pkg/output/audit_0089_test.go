package output_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
	"github.com/thedataflows/keycloak-cli/v2/pkg/output"
)

func TestAudit0089RoleFilenameSuffixes(t *testing.T) {
	spec := bundledSpec(t)
	role := func(i int, name string) manifest.Resource {
		return manifest.Resource{
			Type: "role", Realm: "demo", ParentType: "client",
			Data: map[string]any{"name": name, "clientUuid": fmt.Sprintf("app-%d", i)},
		}
	}

	for _, tc := range []struct {
		name  string
		roles []string
		want  []string
	}{
		{
			name:  "natural_suffix_first",
			roles: []string{"reader", "reader-1", "reader", "reader"},
			want:  []string{"reader", "reader-1", "reader-2", "reader-3"},
		},
		{
			name:  "generated_suffix_first",
			roles: []string{"reader", "reader", "reader-1", "reader"},
			want:  []string{"reader", "reader-1", "reader-1-1", "reader-2"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resources := make([]manifest.Resource, len(tc.roles))
			for i, name := range tc.roles {
				resources[i] = role(i, name)
			}
			for range 2 {
				dir := t.TempDir()
				require.NoError(t, output.WriteResourcesToDir(dir, spec, resources, nil, "json", false))
				files := audit0046Snapshot(t, dir)
				require.Len(t, files, len(resources))
				for i, name := range tc.want {
					path := "demo__role__" + name + ".json"
					require.Contains(t, files, path)
					var got manifest.LoadResult
					require.NoError(t, json.Unmarshal([]byte(files[path]), &got))
					require.Equal(t, []manifest.Resource{resources[i]}, got.Resources, "%s", path)
				}
			}
		})
	}

	t.Run("repeated_base_allocations", func(t *testing.T) {
		allocs := func(n int) float64 {
			resources := make([]manifest.Resource, n)
			for i := range resources {
				resources[i] = role(i, "reader")
			}
			// Block the last target to measure all name probes without writing the files.
			dir := t.TempDir()
			last := fmt.Sprintf("demo__role__reader-%d.json", n-1)
			require.NoError(t, os.WriteFile(filepath.Join(dir, last), nil, 0o600))
			return testing.AllocsPerRun(3, func() {
				err := output.WriteResourcesToDir(dir, spec, resources, nil, "json", false)
				require.ErrorContains(t, err, last)
			})
		}
		// Each candidate string costs an allocation. Allow headroom above linear growth.
		small, large := allocs(256), allocs(512)
		require.Less(t, large, 3*small, "doubling reader roles from 256 to 512 grew allocations from %.0f to %.0f", small, large)
	})
}
