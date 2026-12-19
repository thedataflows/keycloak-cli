package kcapi

import (
	"bytes"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// K3: the name of the root type comes from the spec. A spec that names the
// schema of the root in an other way has the same graph below that name.
func TestConformance_RootTypeComesFromSpec(t *testing.T) {
	spec, err := NewSpecFromBytes(bytes.ReplaceAll(realSpecBytes(t), []byte("RealmRepresentation"), []byte("TenantRepresentation")))
	require.NoError(t, err)
	require.Equal(t, "tenant", spec.RootType())

	graph, err := spec.BuildDependencyGraph()
	require.NoError(t, err)
	assert.Empty(t, graph["tenant"], "the root depends on nothing")
	assert.Equal(t, []string{"tenant"}, graph["user"])

	downward, err := spec.BuildDownwardGraph()
	require.NoError(t, err)
	assert.NotEmpty(t, downward["tenant"], "the top-level types are below the root")

	for _, parent := range spec.Resolver().PathParents(spec.RealmPath() + "/clients/{client-uuid}/roles") {
		assert.NotEqual(t, "tenant", parent.Type, "the root is the scope, not a parent")
	}
	identities, err := spec.ResourceIdentities()
	require.NoError(t, err)
	assert.Equal(t, "realm", identities["tenant"].IDParam, "the realm placeholder addresses the root")
	assert.Empty(t, spec.Resolver().ParentReferenceFieldTypes("user", OperationContract{Path: spec.RealmPath() + "/users"}))
}

// K4c: the code has no list of the paths and of the schemas of a relationship.
// Each write operation of the spec is a possible relationship template, so a
// path that a new spec adds is usable with no code change.
func TestValidateRelationshipOperations_AcceptsAnyWritePathOfTheSpec(t *testing.T) {
	raw := renamedSpecBytes(t, func(name string) string { return name }, func(doc map[string]interface{}) {
		doc["paths"].(map[string]interface{})["/admin/realms/{realm}/widgets/{widget}/links/{link}"] = map[string]interface{}{
			"put": map[string]interface{}{"responses": map[string]interface{}{"204": map[string]interface{}{"description": "ok"}}},
		}
	})
	spec, err := NewSpecFromBytes(raw)
	require.NoError(t, err)
	operations := []RelationshipOperation{{Path: "demo/widgets/w1/links/l1"}}
	require.NoError(t, ValidateRelationshipOperations(spec, operations))
	assert.Equal(t, "{realm}/widgets/{widget}/links/{link}", operations[0].Template)
	assert.Equal(t, http.MethodPut, operations[0].Method)
}

// C1: a write-only path with no schema (an action as logout or copy) is not
// a resource type: it has nothing to fetch and nothing to compare. The path
// stays an operation of the spec.
func TestConformance_WriteOnlyPathWithoutSchemaIsNotAResourceType(t *testing.T) {
	spec := bundledSpec(t)
	contracts, err := spec.ResourceContracts()
	require.NoError(t, err)
	for name, contract := range contracts {
		_, hasGet := contract.AllOperations[http.MethodGet]
		assert.True(t, contract.Schema != nil || hasGet, "%s has no schema and no GET", name)
	}
	for _, action := range []string{"logout", "copy", "send-verify-email", "lower-priority", "activate"} {
		assert.NotContains(t, contracts, action)
	}
	for _, resourceType := range []string{"realm", "user", "client", "role", "group", "member", "organization"} {
		assert.Contains(t, contracts, resourceType)
	}
	_, err = spec.OperationContract(spec.RealmPath()+"/users/{user-id}/logout", http.MethodPost)
	assert.NoError(t, err, "the action is still an operation of the spec")
}

// ADR 0001 and ADR 0004: the admin prefix is not knowledge of the code. A
// spec with an other prefix gives the same types, and each type gets the
// same operations.
func TestConformance_ContractsDoNotDependOnAdminPrefix(t *testing.T) {
	bundled, err := NewSpecFromBytes(realSpecBytes(t))
	require.NoError(t, err)
	other, err := NewSpecFromBytes(bytes.ReplaceAll(realSpecBytes(t), []byte(`"/admin/realms`), []byte(`"/mgmt/tenants`)))
	require.NoError(t, err)
	want, err := bundled.ResourceContracts()
	require.NoError(t, err)
	got, err := other.ResourceContracts()
	require.NoError(t, err)

	typeNames := func(contracts map[string]ResourceContract) []string {
		names := make([]string, 0, len(contracts))
		for name := range contracts {
			names = append(names, name)
		}
		slices.Sort(names)
		return names
	}
	require.Equal(t, typeNames(want), typeNames(got))
	for name, contract := range want {
		for method, operation := range contract.Operations {
			assert.Equal(t, operation.Path, strings.Replace(got[name].Operations[method].Path, "/mgmt/tenants", "/admin/realms", 1), "%s %s", method, name)
		}
	}

	assert.Equal(t, "demo/users/u/groups/g", other.NormalizeRelationshipPath("/mgmt/tenants/demo/users/u/groups/g"))
	assert.Equal(t, "demo/users/u/groups/g", bundled.NormalizeRelationshipPath("/admin/realms/demo/users/u/groups/g"))
}
