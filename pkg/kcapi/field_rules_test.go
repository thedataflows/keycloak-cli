package kcapi

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
)

// ADR 0005: each field rule of the registry agrees with the bundled spec, and
// the accessors give the rules to the callers.
func TestFieldRules_AgreeWithBundledSpec(t *testing.T) {
	spec, err := NewSpec(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)

	matched := 0
	for _, role := range fieldRuleRoles {
		matched += len(spec.fieldRules(role))
	}
	assert.Equal(t, len(defaultsSpec().Registry().FieldRules()), matched, "a rule of the registry does not agree with the bundled spec")

	references := spec.FieldReferences()
	assert.Contains(t, references, FieldRule{Role: FieldRuleReference, Type: "identityprovider", Field: "firstBrokerLoginFlowAlias", Target: "authenticationflow"})
	assert.Contains(t, references, FieldRule{Role: FieldRuleReference, Type: "identityprovider", Field: "postBrokerLoginFlowAlias", Target: "authenticationflow"})
	assert.Contains(t, references, FieldRule{Role: FieldRuleReference, Type: "user", Field: "serviceAccountClientId", Target: "client"})
	assert.Contains(t, references, FieldRule{Role: FieldRuleReference, Type: "component", Field: "parentId", Target: "component", ByID: true})
	assert.Contains(t, references, FieldRule{Role: FieldRuleReference, Type: "group", Field: "parentId", Target: "group", ByID: true})
	assert.Contains(t, references, FieldRule{Role: FieldRuleReference, Type: "authenticationexecution", Field: "parentFlow", Target: "authenticationflow", ByID: true})
	identities, err := spec.ResourceIdentities()
	require.NoError(t, err)
	for _, kind := range []string{"authenticationexecutioninfo", "authenticatorconfig"} {
		assert.Equal(t, "alias", identities[kind].DisplayField, kind)
		require.NotEmpty(t, identities[kind].IdentifierFields, kind)
		assert.Equal(t, "id", identities[kind].IdentifierFields[0], kind)
		assert.Contains(t, identities[kind].IdentifierFields, "alias", kind)
	}

	assert.ElementsMatch(t, []string{
		"defaultRole", "browserFlow", "registrationFlow", "directGrantFlow",
		"resetCredentialsFlow", "clientAuthenticationFlow", "dockerAuthenticationFlow", "firstBrokerLoginFlow",
	}, spec.DeferredFields("realm"))
	assert.Empty(t, spec.DeferredFields("client"))

	owned := spec.OwnedParentRules("user")
	require.Len(t, owned, 1)
	assert.Equal(t, "client", owned[0].Type)
	assert.Equal(t, "serviceAccountsEnabled", owned[0].When)
	assert.Equal(t, "/admin/realms/{realm}/clients/{client-uuid}/service-account-user", owned[0].Path, "the path of the spec")

	owner, ok := spec.OwnerRule("role")
	require.True(t, ok)
	assert.Equal(t, FieldRule{Role: FieldRuleOwner, Type: "role", Field: "containerId", When: "clientRole", Target: "client", ByID: true, NameField: "client"}, owner)

	assert.Equal(t, []string{"id", "_id"}, spec.IDFields("resource"))
	assert.Equal(t, []string{"id"}, spec.IDFields("client"))

	assert.Equal(t, []string{"redirectUris", "webOrigins", "defaultClientScopes", "optionalClientScopes", "protocolMappers"}, spec.UnorderedFields("client"))
	assert.Equal(t, []string{"config"}, spec.UnorderedFields("component"))
	assert.Equal(t, []string{"domains"}, spec.UnorderedFields("organization"))
	assert.Empty(t, spec.UnorderedFields("role"))
}

// A rule is not in use when the spec has no field that agrees with it.
func TestFieldRules_SkippedWhenSpecHasNoSuchField(t *testing.T) {
	without := renamedSpecBytes(t, func(name string) string { return name }, func(doc map[string]interface{}) {
		schemas := doc["components"].(map[string]interface{})["schemas"].(map[string]interface{})
		delete(schemas["IdentityProviderRepresentation"].(map[string]interface{})["properties"].(map[string]interface{}), "firstBrokerLoginFlowAlias")
		delete(schemas["AuthenticationExecutionInfoRepresentation"].(map[string]interface{})["properties"].(map[string]interface{}), "authenticationConfig")
		delete(schemas["AuthenticationExecutionRepresentation"].(map[string]interface{})["properties"].(map[string]interface{}), "parentFlow")
		delete(schemas["ClientRepresentation"].(map[string]interface{})["properties"].(map[string]interface{}), "serviceAccountsEnabled")
		delete(schemas["RoleRepresentation"].(map[string]interface{})["properties"].(map[string]interface{}), "clientRole")
		delete(schemas["RealmRepresentation"].(map[string]interface{})["properties"].(map[string]interface{}), "browserFlow")
	})
	spec, err := NewSpecFromBytes(without)
	require.NoError(t, err)

	for _, reference := range spec.FieldReferences() {
		assert.NotEqual(t, "firstBrokerLoginFlowAlias", reference.Field)
		assert.NotEqual(t, "authenticationConfig", reference.Field)
		assert.NotEqual(t, "parentFlow", reference.Field)
	}
	assert.Len(t, spec.FieldReferences(), 6)
	assert.Empty(t, spec.OwnedParentRules("user"))
	_, ok := spec.OwnerRule("role")
	assert.False(t, ok)
	assert.NotContains(t, spec.DeferredFields("realm"), "browserFlow")
	assert.Contains(t, spec.DeferredFields("realm"), "registrationFlow")
}

// The executions paths address a flow by its alias. The answer comes from the
// literal segments: a spec with other parameter names gives the same answer.
func TestParentAddressField(t *testing.T) {
	bundled, err := NewSpec(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
	renamed, err := NewSpecFromBytes(renamedSpecBytes(t, renamedParam, nil))
	require.NoError(t, err)

	for name, tc := range map[string]struct {
		spec *Spec
		path string
		want string
	}{
		"executions":         {bundled, "/admin/realms/{realm}/authentication/flows/{flowAlias}/executions", "alias"},
		"below executions":   {bundled, "/admin/realms/{realm}/authentication/flows/{flowAlias}/executions/execution", "alias"},
		"renamed parameters": {renamed, "/admin/realms/{realmKey}/authentication/flows/{" + renamedParam("flowAlias") + "}/executions", "alias"},
		"flow item":          {bundled, "/admin/realms/{realm}/authentication/flows/{id}", ""},
		"copy":               {bundled, "/admin/realms/{realm}/authentication/flows/{flowAlias}/copy", ""},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.spec.ParentAddressField(tc.path, 6))
			assert.Empty(t, tc.spec.ParentAddressField(tc.path, 3), "the realm placeholder has no rule")
		})
	}
}

// ADR 0005: the user can disable and add a field rule with the relationship
// override file that is next to the spec.
func TestFieldRules_OverrideFileDisablesAndAdds(t *testing.T) {
	dir := t.TempDir()
	specPath := filepath.Join(dir, "spec.json")
	require.NoError(t, os.WriteFile(specPath, realSpecBytes(t), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "relationship-overrides.yaml"), []byte(`
fieldRules:
  - role: reference
    type: user
    field: serviceAccountClientId
    disabled: true
  - role: reference
    type: client
    field: authenticationFlowBindingOverrides
    target: authenticationflow
    byId: true
  - role: deferred
    type: realm
    field: browserFlow
    disabled: true
`), 0o644))
	spec, err := NewSpec(specPath)
	require.NoError(t, err)

	references := spec.FieldReferences()
	assert.NotContains(t, references, FieldRule{Role: FieldRuleReference, Type: "user", Field: "serviceAccountClientId", Target: "client"}, "disabled rule")
	assert.Contains(t, references, FieldRule{Role: FieldRuleReference, Type: "client", Field: "authenticationFlowBindingOverrides", Target: "authenticationflow", ByID: true}, "added rule")
	assert.Contains(t, references, FieldRule{Role: FieldRuleReference, Type: "component", Field: "parentId", Target: "component", ByID: true}, "other rules stay")
	assert.NotContains(t, spec.DeferredFields("realm"), "browserFlow")
}

func TestApplyFieldRuleOverridesRequiresRoleAndType(t *testing.T) {
	require.ErrorContains(t, ApplyFieldRuleOverrides(NewRegistry(), []FieldRule{{Type: "user", Field: "x"}}), "role")
	require.ErrorContains(t, ApplyFieldRuleOverrides(NewRegistry(), []FieldRule{{Role: FieldRuleReference, Field: "x"}}), "type")
}
