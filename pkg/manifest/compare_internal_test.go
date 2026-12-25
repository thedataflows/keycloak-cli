package manifest

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
)

func TestCompareFetchResources(t *testing.T) {
	created, err := NewService(Config{BaseURL: "http://localhost", SpecPath: testutil.KeycloakSpecPath(t)})
	require.NoError(t, err)
	s := created.(*service)
	resources := []Resource{
		{Type: "user", Realm: "demo", Data: map[string]interface{}{"username": "alice"}},
		{Type: "group", Realm: "demo", Data: map[string]interface{}{"name": "devs"}},
	}
	assert.Equal(t, "group,user", s.compareFetchResources(resources, nil))
	assert.Equal(t, "realm", s.compareFetchResources(nil, nil), "an empty manifest: the root type of the spec")
	result := s.compareFetchResources(resources[:1], []RelationshipOperation{{Kind: "user-group-membership", Path: "demo/users/a/groups/b"}})
	assert.Contains(t, result, "user")
	assert.Contains(t, result, "group")
}

// TestCompareFetchDepth: the depth is the longest chain of parents in the
// manifest. Objects at the same level add no level.
func TestCompareFetchDepth(t *testing.T) {
	created, err := NewService(Config{BaseURL: "http://localhost", SpecPath: testutil.KeycloakSpecPath(t)})
	require.NoError(t, err)
	s := created.(*service)
	resource := func(resourceType, parentType string, fields ...string) Resource {
		data := map[string]interface{}{}
		for i := 0; i+1 < len(fields); i += 2 {
			data[fields[i]] = fields[i+1]
		}
		return Resource{Type: resourceType, Realm: "demo", ParentType: parentType, Data: data}
	}
	org := resource("organization", "", "name", "acme", "alias", "acme")
	orgGroup := resource("group", "organization", "name", "staff", "orgId", "acme")
	tests := []struct {
		name      string
		resources []Resource
		want      int
	}{
		{"top-level types", []Resource{resource("client", "", "clientId", "app"), resource("role", "", "name", "r")}, 0},
		{"role of a client", []Resource{resource("client", "", "clientId", "app"), resource("role", "client", "name", "r", "clientUuid", "app")}, 1},
		{"nested object without its parent", []Resource{resource("role", "client", "name", "r", "clientUuid", "app")}, 1},
		{"child group", []Resource{resource("group", "", "name", "devs"), resource("group", "group", "name", "backend", "groupId", "devs")}, 1},
		{"two child groups of one group", []Resource{resource("group", "", "name", "devs"),
			resource("group", "group", "name", "backend", "groupId", "devs"), resource("group", "group", "name", "frontend", "groupId", "devs")}, 1},
		{"chain of three groups", []Resource{resource("group", "", "name", "devs"),
			resource("group", "group", "name", "backend", "groupId", "devs"), resource("group", "group", "name", "go", "groupId", "backend")}, 2},
		{"two child groups of an organization group", []Resource{org, orgGroup,
			resource("group", "group", "name", "a", "groupId", "staff", "orgId", "acme"), resource("group", "group", "name", "b", "groupId", "staff", "orgId", "acme")}, 2},
		{"child of an organization group that names it in parentId", []Resource{org, resource("group", "organization", "name", "staff", "orgId", "acme", "id", "g1"),
			resource("group", "organization", "name", "a", "orgId", "acme", "parentId", "g1")}, 2},
		{"member of an organization group", []Resource{resource("member", "group", "username", "alice", "groupId", "staff", "orgId", "acme"), orgGroup}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, s.compareFetchDepth(tt.resources))
		})
	}
}
