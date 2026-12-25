//go:build linux

package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// Generated users carry credentials. Publication must keep them owner-only, as
// os.CreateTemp did, even when it replaces a file that was world readable.
func TestAudit0065GeneratedCredentialsStayOwnerOnly(t *testing.T) {
	cli := &CLI{Globals: Globals{SpecPath: testutil.KeycloakSpecPath(t)}}
	spec, err := kcapi.NewSpec(cli.SpecPath)
	require.NoError(t, err)

	for _, tc := range []struct {
		name string
		pair bool
		// previous is the mode of every existing output file; zero means a fresh destination.
		previous os.FileMode
	}{
		{"single/overwrite world readable", false, 0o644},
		{"single/overwrite owner only", false, 0o600},
		{"single/fresh", false, 0},
		{"pair/overwrite world readable", true, 0o644},
		{"pair/overwrite owner only", true, 0o600},
		{"pair/fresh", true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := GenerateCmd{Format: "yaml", Realm: "second", WithUsers: 1, WithGroups: 1, Overwrite: tc.previous != 0}
			names := []string{"realm.yaml"}
			next.Output = filepath.Join(t.TempDir(), names[0])
			if tc.pair {
				names = append(names, "relationships.yaml")
				next.Output = t.TempDir()
			}
			if tc.previous != 0 {
				seed := next
				seed.Realm, seed.Overwrite = "first", false
				require.NoError(t, seed.Run(nil, cli))
				for _, name := range names {
					require.NoError(t, os.Chmod(outputFile(next.Output, tc.pair, name), tc.previous))
				}
			}

			require.NoError(t, next.Run(nil, cli))

			// Positive control: the new generation was published and has credentials.
			got, err := manifest.LoadPaths(spec, []string{next.Output})
			require.NoError(t, err)
			require.NotEmpty(t, got.Resources)
			for _, resource := range got.Resources {
				require.Equal(t, "second", resource.Realm)
			}
			require.Equal(t, tc.pair, len(got.Relationships) > 0)
			realm, err := os.ReadFile(outputFile(next.Output, tc.pair, names[0]))
			require.NoError(t, err)
			require.True(t, bytes.Contains(realm, []byte("credentials")), "generated output has no credentials")

			// Never print file contents: they hold generated secrets.
			for _, name := range names {
				info, err := os.Lstat(outputFile(next.Output, tc.pair, name))
				require.NoError(t, err)
				require.True(t, info.Mode().IsRegular(), name)
				require.Equalf(t, os.FileMode(0o600), info.Mode().Perm(), "%s mode is %04o", name, info.Mode().Perm())
			}
		})
	}
}

func outputFile(output string, pair bool, name string) string {
	if pair {
		return filepath.Join(output, name)
	}
	return output
}
