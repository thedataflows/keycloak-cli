package kcapi

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadFieldOverrides(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "field-overrides.yaml")
	data := []byte(`
overrides:
  - type: user
    addVolatile:
      - customTimestamp
    removeVolatile:
      - origin
    addWriteOnly:
      - totpSecret
`)
	require.NoError(t, os.WriteFile(path, data, 0o644))

	file, err := loadFieldOverridesFile(path)
	require.NoError(t, err)
	overrides := file.Overrides
	require.Len(t, overrides, 1)
	assert.Equal(t, "user", overrides[0].Type)
	assert.Equal(t, []string{"customTimestamp"}, overrides[0].AddVolatile)
	assert.Equal(t, []string{"origin"}, overrides[0].RemoveVolatile)
	assert.Equal(t, []string{"totpSecret"}, overrides[0].AddWriteOnly)
}

func TestApplyFieldOverrides(t *testing.T) {
	k := newKnowledge()
	err := k.applyFieldOverrides([]FieldOverride{
		{Type: "user", AddVolatile: []string{"customField"}, RemoveVolatile: []string{"origin"}, AddWriteOnly: []string{"totp"}},
	})
	require.NoError(t, err)

	volatile := k.volatile["user"]
	assert.Contains(t, volatile, "customField")
	assert.NotContains(t, volatile, "origin")

	writeOnly := k.writeOnly["user"]
	assert.Contains(t, writeOnly, "totp")
	assert.Contains(t, defaultVolatileFields["user"], "origin", "the built-in table does not change")
}

func TestApplyFieldOverridesRequiresType(t *testing.T) {
	err := newKnowledge().applyFieldOverrides([]FieldOverride{{AddVolatile: []string{"x"}}})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "type")
}

func TestLoadKnowledge_MissingFilesGiveTheDefaults(t *testing.T) {
	k, err := loadKnowledge(filepath.Join(t.TempDir(), "spec.json"))
	require.NoError(t, err)
	assert.Equal(t, newKnowledge().identifiers, k.identifiers)
}

func TestFieldOverridesFile_ChangesTheStripOfItsSpec(t *testing.T) {
	spec := tablesSpec(t, map[string]string{"field-overrides.yaml": `
overrides:
  - type: user
    addVolatile:
      - wiredField
    addWriteOnly:
      - wiredSecret
`})

	stripped := spec.StripVolatileFields(Resource{Type: "user", Data: map[string]interface{}{
		"username":    "alice",
		"wiredField":  "x",
		"wiredSecret": "y",
	}})
	assert.NotContains(t, stripped.Data, "wiredField")
	assert.NotContains(t, stripped.Data, "wiredSecret")
}

func TestStripVolatileFields_DefaultTables(t *testing.T) {
	stripped := defaultsSpec().StripVolatileFields(Resource{Type: "identityprovider", Data: map[string]interface{}{
		"alias": "idp-1",
		"types": []string{"USER_AUTHENTICATION"},
		"config": map[string]interface{}{
			"clientId":     "idp-client",
			"clientSecret": "should-be-stripped",
		},
	}})

	assert.NotContains(t, stripped.Data, "types")
	config, ok := stripped.Data["config"].(map[string]interface{})
	require.True(t, ok)
	assert.NotContains(t, config, "clientSecret")
}

func cloneStringSliceMap(src map[string][]string) map[string][]string {
	clone := make(map[string][]string, len(src))
	for k, v := range src {
		clone[k] = append([]string(nil), v...)
	}
	return clone
}
