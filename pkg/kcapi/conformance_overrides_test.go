package kcapi

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// specDir writes the bundled spec and the given override files in a new
// directory. It returns the path of the spec.
func specDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "spec.json"), realSpecBytes(t), 0o644))
	for name, body := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644))
	}
	return filepath.Join(dir, "spec.json")
}

const disableUserGroupMembership = "overrides:\n  - name: user-group-membership\n    disabled: true\n"

// ADR 0005: the user changes the registry with the override files next to
// the spec. A client that New makes from a spec path obeys them, also after
// a Reload.
func TestNew_PathSourceReadsOverrideFiles(t *testing.T) {
	restoreDefaultRegistry(t)
	restoreFieldState(t)
	restoreBuiltIns(t)
	path := specDir(t, map[string]string{"relationship-overrides.yaml": disableUserGroupMembership})

	client, err := New(Config{BaseURL: "http://keycloak.invalid", Spec: SpecSource{Path: path}, Auth: staticTokenProvider("x")})
	require.NoError(t, err)
	_, inUse := DefaultRegistry().ByName("user-group-membership")
	assert.False(t, inUse, "the override file disables the kind")

	defaultRelationshipRegistry = newDefaultRegistry()
	require.NoError(t, client.Reload(context.Background()))
	_, inUse = DefaultRegistry().ByName("user-group-membership")
	assert.False(t, inUse, "a reload reads the override file again")
}

// K4d: the user changes and disables the curated names of the edges with
// the edgeNames map of relationship-overrides.yaml.
func TestInstallDefaultRegistry_EdgeNamesFollowTheOverrideFile(t *testing.T) {
	restoreDefaultRegistry(t)
	path := specDir(t, map[string]string{"relationship-overrides.yaml": "edgeNames:\n  users->groups: membership\n  users->federated-identity: \"\"\n"})
	spec, err := NewSpec(path)
	require.NoError(t, err)
	require.NoError(t, InstallDefaultRegistry(path, spec))

	name, ok := displayOverride("users", "groups")
	assert.True(t, ok)
	assert.Equal(t, "membership", name)
	_, ok = displayOverride("users", "federated-identity")
	assert.False(t, ok, "an empty name disables the entry")
	name, _ = displayOverride("clients", "default-client-scopes")
	assert.Equal(t, "client-default-scope", name, "the other entries stay")
}

// Each install of the built-in names starts from the defaults: the names of
// an earlier install (an other spec directory) do not stay.
func TestInstallDefaultBuiltInResources_StartsFromDefaults(t *testing.T) {
	restoreBuiltIns(t)
	myApp := Resource{Type: "client", Data: map[string]interface{}{"clientId": "my-app"}}
	withFile := specDir(t, map[string]string{"built-in-resources.yaml": "resources:\n  - type: client\n    names:\n      - my-app\n"})
	require.NoError(t, InstallDefaultBuiltInResources(withFile))
	require.True(t, IsBuiltInResource(myApp))

	require.NoError(t, InstallDefaultBuiltInResources(specDir(t, nil)))
	assert.False(t, IsBuiltInResource(myApp))
	assert.True(t, IsBuiltInResource(Resource{Type: "client", Data: map[string]interface{}{"clientId": "account"}}))
}
