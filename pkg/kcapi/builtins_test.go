package kcapi

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInstallDefaultBuiltInResourcesWiresMatcher(t *testing.T) {
	restoreBuiltIns(t)

	require.NoError(t, InstallDefaultBuiltInResources(filepath.Join(t.TempDir(), "missing.spec.json")))

	assert.True(t, currentSpec.IsBuiltIn(Resource{
		Type: "client",
		Data: map[string]interface{}{"clientId": "account"},
	}))
	assert.True(t, currentSpec.IsBuiltIn(Resource{
		Type: "role",
		Data: map[string]interface{}{"name": "default-roles-demo123"},
	}))
	assert.False(t, currentSpec.IsBuiltIn(Resource{
		Type: "client",
		Data: map[string]interface{}{"clientId": "my-app"},
	}))
}

func TestBuiltInResourceNameFallbacks(t *testing.T) {
	assert.Equal(t, "my-app", currentKnowledge().nameOf(Resource{Data: map[string]interface{}{"clientId": "my-app"}}))
	assert.Equal(t, "devs", currentKnowledge().nameOf(Resource{Data: map[string]interface{}{"name": "devs"}}))
	assert.Equal(t, "github", currentKnowledge().nameOf(Resource{Data: map[string]interface{}{"alias": "github"}}))
	assert.Equal(t, "alice", currentKnowledge().nameOf(Resource{Data: map[string]interface{}{"username": "alice"}}))
	assert.Equal(t, "demo", currentKnowledge().nameOf(Resource{Data: map[string]interface{}{"realm": "demo"}}))
}

func TestMatchSimplePattern(t *testing.T) {
	assert.True(t, matchSimplePattern("default-roles-demo123", "default-roles-*"))
	assert.False(t, matchSimplePattern("other-role", "default-roles-*"))
	assert.True(t, matchSimplePattern("my-suffix", "*-suffix"))
	assert.True(t, matchSimplePattern("exact", "exact"))
	assert.False(t, matchSimplePattern("not-exact", "exact"))
}
