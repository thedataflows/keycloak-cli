package kcapi

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	path := specDir(t, map[string]string{"relationship-overrides.yaml": disableUserGroupMembership})

	client, err := New(Config{BaseURL: "http://keycloak.invalid", Spec: SpecSource{Path: path}, Auth: staticTokenProvider("x")})
	require.NoError(t, err)
	_, inUse := client.Spec().Registry().ByName("user-group-membership")
	assert.False(t, inUse, "the override file disables the kind")

	before := client.Spec()
	require.NoError(t, client.Reload(context.Background()))
	require.NotSame(t, before, client.Spec())
	_, inUse = client.Spec().Registry().ByName("user-group-membership")
	assert.False(t, inUse, "a reload reads the override file again")
}

// K4d: the user changes and disables the curated names of the edges with
// the edgeNames map of relationship-overrides.yaml.
func TestRelationshipOverridesFile_EdgeNames(t *testing.T) {
	registry := tablesSpec(t, map[string]string{"relationship-overrides.yaml": "edgeNames:\n  users->groups: membership\n  users->federated-identity: \"\"\n"}).Registry()

	name, ok := displayOverride(registry, "users", "groups")
	assert.True(t, ok)
	assert.Equal(t, "membership", name)
	_, ok = displayOverride(registry, "users", "federated-identity")
	assert.False(t, ok, "an empty name disables the entry")
	name, _ = displayOverride(registry, "clients", "default-client-scopes")
	assert.Equal(t, "client-default-scope", name, "the other entries stay")
}

// ADR 0005 with two specs in one process: each client that is made from a
// spec path keeps the registry and the field tables of its own override
// files. A later client does not change them. The reads of one client are
// safe while an other client is made (run with -race).
func TestConformance_TwoClientsKeepTheirOwnOverrides(t *testing.T) {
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

// A reload reads the override files again while other goroutines read through
// the spec of the client (the MCP server reloads during a fetch). A spec and
// its tables do not change after they are made: run with -race.
func TestReload_WhileReadersRun(t *testing.T) {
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
			spec := client.Spec()
			assert.Equal(t, "my-app", spec.NameOf(myApp))
			assert.Equal(t, "my-app", spec.IdentifierOf(myApp))
			assert.Equal(t, "My App", spec.DisplayNameOf(myApp))
			assert.NotContains(t, spec.CloneResource(myApp, nil).Data, "description")
			assert.NotNil(t, spec.NormalizeValueForRoundTrip(myApp.Data, true))
			assert.True(t, spec.IsBuiltIn(myApp))
			_, inUse := spec.Registry().ByName("user-group-membership")
			assert.False(t, inUse)
			assert.Nil(t, spec.RelationshipParamTypes("user-group-membership"))
		}
	}()
	wg.Wait()
}

// K4b: the path preferences are a table of the registry. The pathPreferences
// list of relationship-overrides.yaml replaces them.
func TestRelationshipOverridesFile_PathPreferences(t *testing.T) {
	mainPut := func(spec *Spec) string {
		contracts, err := spec.ResourceContracts()
		require.NoError(t, err)
		return strings.TrimPrefix(contracts["role"].Operations[http.MethodPut].Path, spec.RealmPath())
	}
	spec, err := NewSpec(specDir(t, nil))
	require.NoError(t, err)
	assert.Equal(t, "/roles/{role-name}", mainPut(spec))

	spec, err = NewSpec(specDir(t, map[string]string{"relationship-overrides.yaml": "pathPreferences:\n  - contains: [\"/roles-by-id/\"]\n    score: 40\n"}))
	require.NoError(t, err)
	assert.Equal(t, "/roles-by-id/{role-id}", mainPut(spec))
}

// A spec that is made from bytes (or from a URL) has no override directory.
// It has the default tables of the registry, and the load of an other spec
// with override files does not change it.
func TestSpecFromBytes_HasItsOwnDefaultTables(t *testing.T) {
	overridden := specDir(t, map[string]string{
		"relationship-overrides.yaml": disableUserGroupMembership,
		"field-overrides.yaml":        "overrides:\n  - type: client\n    identifiers: [name]\n    display: name\n",
	})
	myApp := Resource{Type: "client", Data: map[string]interface{}{"clientId": "my-app", "name": "My App"}}
	check := func(spec *Spec) {
		_, kind := spec.Registry().ByName("user-group-membership")
		assert.True(t, kind, "default kind")
		assert.Equal(t, "my-app", spec.NameOf(myApp))
		assert.Equal(t, "realm", spec.Registry().RootType())
		assert.Equal(t, "demo/users/u", spec.Registry().NormalizeRelationshipPath("/admin/realms/demo/users/u"))
		assert.NotEmpty(t, spec.RelationshipParamTypes("user-group-membership"))
		assert.True(t, spec.IsBuiltIn(Resource{Type: "client", Data: map[string]interface{}{"clientId": "account"}}))
	}

	before, err := NewSpecFromBytes(realSpecBytes(t))
	require.NoError(t, err)
	_, err = NewRuntimeClient(RuntimeConfig{BaseURL: "http://keycloak.invalid", SpecPath: overridden}, staticTokenProvider("x"))
	require.NoError(t, err)
	after, err := NewSpecFromBytes(realSpecBytes(t))
	require.NoError(t, err)
	check(before)
	check(after)
}

// The resolver fills the path of a resource with the identifier of the
// identity table of ITS spec. Two specs with different field-overrides.yaml
// build different paths for the same resource, in any order of load.
func TestResolver_PathUsesTheIdentityTableOfItsSpec(t *testing.T) {
	byClientID, err := NewSpec(specDir(t, map[string]string{"field-overrides.yaml": "overrides:\n  - type: client\n    identifiers: [clientId]\n"}))
	require.NoError(t, err)
	byID, err := NewSpec(specDir(t, nil))
	require.NoError(t, err)
	client := Resource{Type: "client", Realm: "demo", Data: map[string]interface{}{"id": "1111", "clientId": "app"}}
	path := func(spec *Spec) string {
		rendered, _, _, err := spec.Resolver().ResolveResourcePath(client, http.MethodPut, OperationSingle)
		require.NoError(t, err)
		return strings.TrimPrefix(rendered, spec.RealmCollectionPath())
	}
	assert.Equal(t, "/demo/clients/app", path(byClientID))
	assert.Equal(t, "/demo/clients/1111", path(byID))
}

// A Spec that was not made by NewSpec or NewSpecFromBytes has no registry
// and no tables. It must not use the tables of an other spec without a sign.
func TestSpec_WithNoKnowledgeDoesNotFallBack(t *testing.T) {
	client := Resource{Type: "client", Data: map[string]interface{}{"clientId": "app"}}
	assert.PanicsWithValue(t, "kcapi: this Spec has no registry: make a Spec with NewSpec or NewSpecFromBytes", func() { (&Spec{}).NameOf(client) })
	var none *Spec
	assert.PanicsWithValue(t, "kcapi: this Spec has no registry: make a Spec with NewSpec or NewSpecFromBytes", func() { none.IdentifierOf(client) })
}

// Each load of the built-in names starts from the defaults: the names of an
// other spec directory do not stay.
func TestBuiltInResourcesFile_StartsFromDefaults(t *testing.T) {
	myApp := Resource{Type: "client", Data: map[string]interface{}{"clientId": "my-app"}}
	withFile := tablesSpec(t, map[string]string{"built-in-resources.yaml": "resources:\n  - type: client\n    names:\n      - my-app\n"})
	require.True(t, withFile.IsBuiltIn(myApp))

	later := tablesSpec(t, nil)
	assert.False(t, later.IsBuiltIn(myApp))
	assert.True(t, later.IsBuiltIn(Resource{Type: "client", Data: map[string]interface{}{"clientId": "account"}}))
}
