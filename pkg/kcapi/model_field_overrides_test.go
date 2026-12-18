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
