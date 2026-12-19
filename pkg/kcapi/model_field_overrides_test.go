package kcapi

import (
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// restoreFieldState puts the package-level field sets back after a test.
func restoreFieldState(t *testing.T) {
	t.Helper()
	volatileDefaults := cloneStringSliceMap(defaultVolatileFields)
	writeOnlyDefaults := cloneStringSliceMap(defaultWriteOnlyFields)
	volatile := maps.Clone(volatileRoundTripFields)
	writeOnly := maps.Clone(writeOnlyResourceFields)
	t.Cleanup(func() {
		defaultVolatileFields = volatileDefaults
		defaultWriteOnlyFields = writeOnlyDefaults
		volatileRoundTripFields = volatile
		writeOnlyResourceFields = writeOnly
	})
}

// A volatile field name is server-managed at every depth of the resource,
// but not in the user-data maps attributes and config.
func TestStripVolatileFields_StripsNestedKeysButNotUserData(t *testing.T) {
	stripped := StripVolatileFields(Resource{Type: "client", Data: map[string]interface{}{
		"id":       "c-1",
		"clientId": "app",
		"attributes": map[string]interface{}{
			"origin": []interface{}{"ldap"},
			"dept":   []interface{}{"x"},
		},
		"protocolMappers": []interface{}{
			map[string]interface{}{
				"id":     "pm-1",
				"name":   "mapper",
				"config": map[string]interface{}{"id": "kept"},
			},
		},
	}})

	assert.NotContains(t, stripped.Data, "id")
	assert.Equal(t, map[string]interface{}{
		"origin": []interface{}{"ldap"},
		"dept":   []interface{}{"x"},
	}, stripped.Data["attributes"])
	assert.Equal(t, []interface{}{map[string]interface{}{
		"name":   "mapper",
		"config": map[string]interface{}{"id": "kept"},
	}}, stripped.Data["protocolMappers"])
}

func TestInstallDefaultFieldOverrides_RemoveVolatileKeepsField(t *testing.T) {
	restoreFieldState(t)
	dir := t.TempDir()
	overrides := "overrides:\n  - type: user\n    removeVolatile:\n      - origin\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "field-overrides.yaml"), []byte(overrides), 0o644))

	require.NoError(t, InstallDefaultFieldOverrides(filepath.Join(dir, "spec.json")))

	stripped := StripVolatileFields(Resource{Type: "user", Data: map[string]interface{}{
		"id":       "u-1",
		"username": "alice",
		"origin":   "ldap",
	}})
	assert.Equal(t, "ldap", stripped.Data["origin"])
	assert.NotContains(t, stripped.Data, "id")
}

// A list of named objects is sorted by name: the same items in any order give
// the same output, so a compare of two lists does not see a false difference.
func TestNormalizeValueForRoundTrip_ListOrderDoesNotMatter(t *testing.T) {
	names := []string{"view-users", "manage-realm", "create-client", "query-groups", "impersonation", "manage-users"}
	list := func(order ...int) []interface{} {
		items := make([]interface{}, 0, len(order))
		for _, i := range order {
			items = append(items, map[string]interface{}{"name": names[i]})
		}
		return items
	}
	want := []interface{}{
		map[string]interface{}{"name": "create-client"},
		map[string]interface{}{"name": "impersonation"},
		map[string]interface{}{"name": "manage-realm"},
		map[string]interface{}{"name": "manage-users"},
		map[string]interface{}{"name": "query-groups"},
		map[string]interface{}{"name": "view-users"},
	}

	for _, order := range [][]int{{0, 1, 2, 3, 4, 5}, {5, 4, 3, 2, 1, 0}, {3, 0, 5, 1, 4, 2}, {2, 5, 0, 4, 1, 3}} {
		assert.Equal(t, want, NormalizeValueForRoundTrip(list(order...), true), "order %v", order)
	}
}

// ADR 0005: the identifier fields, the display field and the sort keys of a
// list are Keycloak knowledge. The field override file changes them.
func TestInstallDefaultFieldOverrides_IdentityAndSortKeys(t *testing.T) {
	restoreFieldState(t)
	identifiers, display, sortKeys := maps.Clone(defaultIdentifierFields), maps.Clone(defaultDisplayFields), listSortKeys
	t.Cleanup(func() { defaultIdentifierFields, defaultDisplayFields, listSortKeys = identifiers, display, sortKeys })

	dir := t.TempDir()
	overrides := "sortKeys: [alias, name]\noverrides:\n  - type: organization\n    identifiers: [alias, id]\n    display: name\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "field-overrides.yaml"), []byte(overrides), 0o644))
	require.NoError(t, InstallDefaultFieldOverrides(filepath.Join(dir, "spec.json")))

	spec, err := NewSpecFromBytes(realSpecBytes(t))
	require.NoError(t, err)
	identities, err := spec.ResourceIdentities()
	require.NoError(t, err)
	assert.Equal(t, []string{"alias", "id"}, identities["organization"].IdentifierFields)
	assert.Equal(t, "name", identities["organization"].DisplayField)
	assert.Equal(t, []string{"id", "username"}, identities["user"].IdentifierFields, "a type with no override keeps its default")

	item := func(alias, name string) interface{} { return map[string]interface{}{"alias": alias, "name": name} }
	assert.Equal(t, []interface{}{item("a", "z"), item("b", "y")},
		NormalizeValueForRoundTrip([]interface{}{item("b", "y"), item("a", "z")}, false), "alias is the first sort key")
}

// An install starts from the defaults: the overrides of an earlier install
// (an other spec directory) are gone.
func TestInstallDefaultFieldOverrides_StartsFromDefaults(t *testing.T) {
	restoreFieldState(t)
	identifiers, display, sortKeys := maps.Clone(defaultIdentifierFields), maps.Clone(defaultDisplayFields), listSortKeys
	t.Cleanup(func() { defaultIdentifierFields, defaultDisplayFields, listSortKeys = identifiers, display, sortKeys })
	volatile, writeOnly := cloneStringSliceMap(defaultVolatileFields), cloneStringSliceMap(defaultWriteOnlyFields)

	dir := t.TempDir()
	overrides := "sortKeys:\n  - title\noverrides:\n  - type: client\n    identifiers:\n      - title\n    display: title\n    addVolatile:\n      - stamp\n    addWriteOnly:\n      - pin\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "field-overrides.yaml"), []byte(overrides), 0o644))
	require.NoError(t, InstallDefaultFieldOverrides(filepath.Join(dir, "spec.json")))
	require.True(t, isVolatileField("stamp"))

	require.NoError(t, InstallDefaultFieldOverrides(filepath.Join(t.TempDir(), "spec.json")))
	assert.Equal(t, identifiers, defaultIdentifierFields)
	assert.Equal(t, display, defaultDisplayFields)
	assert.Equal(t, sortKeys, listSortKeys)
	assert.Equal(t, volatile, defaultVolatileFields)
	assert.Equal(t, writeOnly, defaultWriteOnlyFields)
	assert.False(t, isVolatileField("stamp"))
}
