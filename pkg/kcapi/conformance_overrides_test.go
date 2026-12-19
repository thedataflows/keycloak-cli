package kcapi

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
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

	name, ok := displayOverride(DefaultRegistry(), "users", "groups")
	assert.True(t, ok)
	assert.Equal(t, "membership", name)
	_, ok = displayOverride(DefaultRegistry(), "users", "federated-identity")
	assert.False(t, ok, "an empty name disables the entry")
	name, _ = displayOverride(DefaultRegistry(), "clients", "default-client-scopes")
	assert.Equal(t, "client-default-scope", name, "the other entries stay")
}

// ADR 0005 with two specs in one process: each client that is made from a
// spec path keeps the registry and the field tables of its own override
// files. A later client does not change them. The reads of one client are
// safe while an other client is made (run with -race).
func TestConformance_TwoClientsKeepTheirOwnOverrides(t *testing.T) {
	restoreDefaultRegistry(t)
	restoreFieldState(t)
	restoreBuiltIns(t)
	identifiers, display, names, sortKeys := maps.Clone(defaultIdentifierFields), maps.Clone(defaultDisplayFields), nameFields, listSortKeys
	t.Cleanup(func() {
		defaultIdentifierFields, defaultDisplayFields, nameFields, listSortKeys = identifiers, display, names, sortKeys
	})
	pathA := specDir(t, map[string]string{
		"relationship-overrides.yaml": disableUserGroupMembership + "fieldRules:\n  - role: reference\n    type: user\n    field: serviceAccountClientId\n    disabled: true\nqueryParams:\n  search: \"\"\n",
		"field-overrides.yaml":        "overrides:\n  - type: client\n    identifiers: [name]\n    display: name\n    addVolatile: [description]\n",
		"built-in-resources.yaml":     "resources:\n  - type: client\n    names: [My App]\n",
	})
	pathB := specDir(t, nil)
	newClient := func(path string) *RuntimeClient {
		client, err := NewRuntimeClient(RuntimeConfig{BaseURL: "http://keycloak.invalid", SpecPath: path}, staticTokenProvider("x"))
		require.NoError(t, err)
		return client
	}
	reference := FieldRule{Role: FieldRuleReference, Type: "user", Field: "serviceAccountClientId", Target: "client"}
	myApp := Resource{Type: "client", Data: map[string]interface{}{"clientId": "my-app", "name": "My App", "description": "d"}}
	check := func(spec *Spec, overridden bool) {
		_, kind := spec.Registry().ByName("user-group-membership")
		assert.Equal(t, !overridden, kind, "kind")
		assert.Equal(t, !overridden, slices.Contains(spec.FieldReferences(), reference), "reference rule")
		assert.Equal(t, !overridden, spec.QueryParamName(QueryParamSearch) != "", "search parameter")
		assert.Equal(t, overridden, spec.RelationshipParamTypes("user-group-membership") == nil, "parameter types")
		assert.Equal(t, overridden, spec.IsBuiltIn(myApp), "built-in")
		_, hasDescription := spec.StripVolatileFields(myApp).Data["description"]
		assert.Equal(t, !overridden, hasDescription, "volatile field")
		want := "my-app"
		if overridden {
			want = "My App"
		}
		assert.Equal(t, want, spec.IdentifierOf(myApp))
		assert.Equal(t, want, spec.NameOf(myApp))
		identities, err := spec.ResourceIdentities()
		require.NoError(t, err)
		assert.Equal(t, overridden, identities["client"].DisplayField == "name", "identity")
	}

	a := newClient(pathA)
	b := newClient(pathB)
	check(a.Spec(), true)
	check(b.Spec(), false)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 5; i++ {
			newClient(pathB)
			newClient(pathA)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			check(a.Spec(), true)
		}
	}()
	wg.Wait()
}

// A reload installs the override files again while other goroutines read
// through the package-level forms (the MCP server reloads during a fetch).
// The tables are built aside and published in one step: run with -race.
func TestReload_WhilePackageLevelReadersRun(t *testing.T) {
	restoreDefaultRegistry(t)
	restoreFieldState(t)
	restoreBuiltIns(t)
	identifiers, display, names, sortKeys := maps.Clone(defaultIdentifierFields), maps.Clone(defaultDisplayFields), nameFields, listSortKeys
	t.Cleanup(func() {
		defaultIdentifierFields, defaultDisplayFields, nameFields, listSortKeys = identifiers, display, names, sortKeys
	})
	path := specDir(t, map[string]string{
		"relationship-overrides.yaml": disableUserGroupMembership,
		"field-overrides.yaml":        "sortKeys: [name]\nnameFields: [name, clientId]\noverrides:\n  - type: client\n    identifiers: [clientId]\n    display: clientId\n    addVolatile: [description]\n    addWriteOnly: [pin]\n",
		"built-in-resources.yaml":     "resources:\n  - type: client\n    names: [my-app]\n",
	})
	client, err := New(Config{BaseURL: "http://keycloak.invalid", Spec: SpecSource{Path: path}, Auth: staticTokenProvider("x")})
	require.NoError(t, err)
	myApp := Resource{Type: "client", Data: map[string]interface{}{"clientId": "my-app", "name": "My App", "description": "d", "list": []interface{}{map[string]interface{}{"name": "b"}, map[string]interface{}{"name": "a"}}}}

	var wg sync.WaitGroup
	wg.Add(2)
	done := make(chan struct{})
	go func() {
		defer wg.Done()
		defer close(done)
		for i := 0; i < 5; i++ {
			assert.NoError(t, client.Reload(context.Background()))
		}
	}()
	go func() {
		defer wg.Done()
		for running := true; running; {
			select {
			case <-done:
				running = false
			default:
			}
			assert.Equal(t, "my-app", myApp.Name())
			assert.Equal(t, "my-app", myApp.Identifier())
			assert.Equal(t, "My App", myApp.DisplayName())
			assert.NotContains(t, currentSpec.CloneResource(myApp, nil).Data, "description")
			assert.NotNil(t, currentSpec.NormalizeValueForRoundTrip(myApp.Data, true))
			assert.True(t, currentSpec.IsBuiltIn(myApp))
			_, inUse := DefaultRegistry().ByName("user-group-membership")
			assert.False(t, inUse)
			assert.Nil(t, currentSpec.RelationshipParamTypes("user-group-membership"))
			assert.NotEmpty(t, NameOf(myApp, ResourceIdentity{}))
		}
	}()
	wg.Wait()
}

// DefaultSpec is the spec of the last load from a path. Before a load it is
// a spec with no path and with the built-in tables, so that the functions
// with no Spec of pkg/manifest work.
func TestDefaultSpec_LastLoadOrBuiltIn(t *testing.T) {
	restoreDefaultRegistry(t)
	restoreFieldState(t)
	restoreBuiltIns(t)
	last := lastSpec
	t.Cleanup(func() { lastSpec = last })

	lastSpec = nil
	spec := DefaultSpec()
	require.NotNil(t, spec)
	assert.Equal(t, "", spec.RootType())
	assert.Equal(t, "demo/users/u", spec.NormalizeRelationshipPath("/demo/users/u"))
	assert.Equal(t, "app", spec.NameOf(Resource{Type: "client", Data: map[string]interface{}{"clientId": "app"}}))
	_, ok := spec.Registry().ByName("user-group-membership")
	assert.True(t, ok)

	client, err := NewRuntimeClient(RuntimeConfig{BaseURL: "http://keycloak.invalid", SpecPath: specDir(t, nil)}, staticTokenProvider("x"))
	require.NoError(t, err)
	assert.Same(t, client.Spec(), DefaultSpec())
	assert.Equal(t, "demo/users/u", DefaultSpec().NormalizeRelationshipPath("/admin/realms/demo/users/u"))
}

// Each install of the built-in names starts from the defaults: the names of
// an earlier install (an other spec directory) do not stay.
func TestInstallDefaultBuiltInResources_StartsFromDefaults(t *testing.T) {
	restoreBuiltIns(t)
	myApp := Resource{Type: "client", Data: map[string]interface{}{"clientId": "my-app"}}
	withFile := specDir(t, map[string]string{"built-in-resources.yaml": "resources:\n  - type: client\n    names:\n      - my-app\n"})
	require.NoError(t, InstallDefaultBuiltInResources(withFile))
	require.True(t, currentSpec.IsBuiltIn(myApp))

	require.NoError(t, InstallDefaultBuiltInResources(specDir(t, nil)))
	assert.False(t, currentSpec.IsBuiltIn(myApp))
	assert.True(t, currentSpec.IsBuiltIn(Resource{Type: "client", Data: map[string]interface{}{"clientId": "account"}}))
}
