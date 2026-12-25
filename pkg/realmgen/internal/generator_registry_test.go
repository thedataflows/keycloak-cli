package internal

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
)

// ADR 0005: the generator takes its relationship templates from the registry
// kinds of its spec. A kind that the override file of the spec directory
// disables is not generated.
func TestGenerateBundleTakesRelationshipsFromRegistryKinds(t *testing.T) {
	bundledPath := testutil.KeycloakSpecPath(t)
	options := Options{Realm: "demo", WithUsers: 2, WithGroups: 1, WithRoles: 1, WithOrganizations: 1}
	kinds := func(specPath string) map[string]int {
		spec, err := kcapi.NewSpec(specPath)
		require.NoError(t, err)
		bundle, err := nativeGenerator{}.GenerateBundle(spec, options)
		require.NoError(t, err)
		counts := make(map[string]int)
		for _, relationship := range bundle.Relationships {
			counts[relationship.Kind]++
		}
		return counts
	}
	assert.Equal(t, map[string]int{
		"user-group-membership": 2, "user-realm-role-mapping": 2, "group-realm-role-mapping": 1, "organization-member": 1,
	}, kinds(bundledPath))

	raw, err := os.ReadFile(bundledPath)
	require.NoError(t, err)
	dir := t.TempDir()
	specPath := filepath.Join(dir, "spec.json")
	require.NoError(t, os.WriteFile(specPath, raw, 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "relationship-overrides.yaml"), []byte(strings.Join([]string{
		"overrides:",
		"  - name: user-group-membership",
		"    disabled: true",
		"",
	}, "\n")), 0o644))

	assert.Equal(t, map[string]int{
		"user-realm-role-mapping": 2, "group-realm-role-mapping": 1, "organization-member": 1,
	}, kinds(specPath), "the registry of the spec of that directory")
	assert.Equal(t, 2, kinds(bundledPath)["user-group-membership"], "the bundled spec keeps its own registry")
}
