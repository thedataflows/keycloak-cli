package manifest_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// compareResources is a set of objects in which a name occurs more than one
// time: below different parent types, below different parents of one type,
// and two times below the same parent (two components that differ in subType).
func compareResources() []manifest.Resource {
	object := func(resourceType, parentType string, data map[string]interface{}) manifest.Resource {
		return manifest.Resource{Type: resourceType, Realm: "demo", ParentType: parentType, Data: data}
	}
	return []manifest.Resource{
		object("protocolmapper", "client", map[string]interface{}{"name": "locale", "protocol": "openid-connect", "clientUuid": conformanceID(1)}),
		object("protocolmapper", "client", map[string]interface{}{"name": "locale", "protocol": "saml", "clientUuid": conformanceID(2)}),
		object("protocolmapper", "clientscope", map[string]interface{}{"name": "locale", "protocol": "openid-connect", "clientScopeId": conformanceID(3)}),
		object("component", "", map[string]interface{}{"name": "Allowed Client Scopes", "subType": "anonymous", "parentId": conformanceID(4)}),
		object("component", "", map[string]interface{}{"name": "Allowed Client Scopes", "subType": "authenticated", "parentId": conformanceID(4)}),
	}
}

// TestConformance_CompareSameNameObjects: objects with the same name are
// paired by type, parent and content, in any order of the two sides.
func TestConformance_CompareSameNameObjects(t *testing.T) {
	actual := compareResources()
	slices.Reverse(actual)
	report := manifest.CompareRoundTrip(bundledSpec(t), compareResources(), nil, actual, nil)
	assert.True(t, report.Match, "missing %v, mismatched %v, unexpected %v", report.MissingResources, report.MismatchedResources, report.UnexpectedResources)

	// A real difference in one of the objects is one mismatch.
	actual[0].Data["subType"] = "other"
	report = manifest.CompareRoundTrip(bundledSpec(t), compareResources(), nil, actual, nil)
	assert.False(t, report.Match)
	assert.Len(t, report.MismatchedResources, 1)
	assert.Empty(t, report.MissingResources)
}

// TestConformance_CompareNullIsEmpty: an export writes an empty object as
// null. A null, an empty object and an empty list are the same value.
func TestConformance_CompareNullIsEmpty(t *testing.T) {
	expected := func() []manifest.Resource {
		return []manifest.Resource{{Type: "organization", Realm: "demo", Data: map[string]interface{}{"name": "acme", "attributes": nil, "domains": nil}}}
	}
	actual := func(attributes interface{}) []manifest.Resource {
		return []manifest.Resource{{Type: "organization", Realm: "demo", Data: map[string]interface{}{"name": "acme", "attributes": attributes, "domains": []interface{}{}}}}
	}
	report := manifest.CompareRoundTrip(bundledSpec(t), expected(), nil, actual(map[string]interface{}{}), nil)
	assert.True(t, report.Match, "mismatched %v", report.MismatchedResources)

	report = manifest.CompareRoundTrip(bundledSpec(t), expected(), nil, actual(map[string]interface{}{"tier": []interface{}{"gold"}}), nil)
	assert.False(t, report.Match, "the server has a value that the manifest says is empty")
}

// TestConformance_CompareRoleListInAnyOrder: the order of the roles in a
// relationship payload is not a difference.
func TestConformance_CompareRoleListInAnyOrder(t *testing.T) {
	composites := func(names ...string) []manifest.RelationshipOperation {
		var roles []interface{}
		for _, name := range names {
			roles = append(roles, map[string]interface{}{"id": name + "-id", "name": name, "clientRole": true, "composite": name == "view-clients"})
		}
		rel, err := manifest.NewRelationshipOperation("{realm}/clients/{client-uuid}/roles/{role-name}/composites", "POST", map[string]string{"realm": "demo", "client-uuid": conformanceID(1), "role-name": "realm-admin"}, roles)
		require.NoError(t, err)
		rel.Kind = "client-role-composite"
		return []manifest.RelationshipOperation{rel}
	}
	// The two orders that one Keycloak server gave for the same role.
	expected := composites("manage-organizations", "view-clients", "create-client", "view-realm", "query-realms", "view-authorization", "manage-users",
		"view-identity-providers", "impersonation", "view-organizations", "manage-authorization", "manage-clients", "view-events", "manage-events",
		"manage-realm", "query-users", "query-clients", "query-groups", "manage-identity-providers", "query-organizations", "view-users")
	actual := composites("manage-organizations", "view-clients", "view-realm", "create-client", "query-realms", "view-authorization", "view-identity-providers",
		"manage-users", "view-organizations", "impersonation", "manage-authorization", "view-events", "manage-clients", "manage-events",
		"query-users", "manage-realm", "query-clients", "query-groups", "query-organizations", "manage-identity-providers", "view-users")
	report := manifest.CompareRoundTrip(bundledSpec(t), nil, expected, nil, actual)
	payload := func(relationships []manifest.RelationshipOperation) string {
		data, _ := json.Marshal(relationships)
		return string(data)
	}
	assert.True(t, report.Match, "missing %s, unexpected %s", payload(report.MissingRelationships), payload(report.UnexpectedRelationships))
}
