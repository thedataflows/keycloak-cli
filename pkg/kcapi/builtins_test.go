package kcapi

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIsBuiltIn_DefaultTable(t *testing.T) {
	assert.True(t, defaultsSpec().IsBuiltIn(Resource{
		Type: "client",
		Data: map[string]interface{}{"clientId": "account"},
	}))
	assert.True(t, defaultsSpec().IsBuiltIn(Resource{
		Type: "role",
		Data: map[string]interface{}{"name": "default-roles-demo123"},
	}))
	assert.False(t, defaultsSpec().IsBuiltIn(Resource{
		Type: "client",
		Data: map[string]interface{}{"clientId": "my-app"},
	}))
}

func TestBuiltInResourceNameFallbacks(t *testing.T) {
	spec := defaultsSpec()
	assert.Equal(t, "my-app", spec.NameOf(Resource{Data: map[string]interface{}{"clientId": "my-app"}}))
	assert.Equal(t, "devs", spec.NameOf(Resource{Data: map[string]interface{}{"name": "devs"}}))
	assert.Equal(t, "github", spec.NameOf(Resource{Data: map[string]interface{}{"alias": "github"}}))
	assert.Equal(t, "alice", spec.NameOf(Resource{Data: map[string]interface{}{"username": "alice"}}))
	assert.Equal(t, "demo", spec.NameOf(Resource{Data: map[string]interface{}{"realm": "demo"}}))
}

func TestMatchSimplePattern(t *testing.T) {
	assert.True(t, matchSimplePattern("default-roles-demo123", "default-roles-*"))
	assert.False(t, matchSimplePattern("other-role", "default-roles-*"))
	assert.True(t, matchSimplePattern("my-suffix", "*-suffix"))
	assert.True(t, matchSimplePattern("exact", "exact"))
	assert.False(t, matchSimplePattern("not-exact", "exact"))
}
