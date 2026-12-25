package kcapi

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
)

// Keep prose under its actual heading. A link in the contents is not evidence.
func adminGuideSections(guide string) map[string]string {
	sections := make(map[string]string)
	heading := ""
	for line := range strings.SplitSeq(guide, "\n") {
		if strings.HasPrefix(line, "#") {
			heading = strings.TrimSpace(strings.TrimLeft(line, "#"))
			if strings.HasPrefix(heading, "[](#") {
				_, heading, _ = strings.Cut(heading, ")")
			}
		} else if heading != "" && line != "" && !strings.HasPrefix(line, "[Edit this section]") {
			sections[heading] += line + "\n"
		}
	}
	return sections
}

func TestADRGuideFieldEvidence(t *testing.T) {
	path := testutil.KeycloakSpecPath(t)
	data, err := os.ReadFile(filepath.Join(filepath.Dir(path), "..", "docs", "keycloak-admin.md"))
	require.NoError(t, err)
	sections := adminGuideSections(string(data))
	spec, err := NewSpec(path)
	require.NoError(t, err)

	// The guide establishes meaning; the field name is checked against the schema.
	// A flow binding map is declared by the spec, not by the client policy example.
	type link struct{ role, source, field, target string }
	var expected, actual []link
	for _, tc := range []struct {
		link
		heading, text string
	}{
		{link{FieldRuleReference, "identityprovider", "firstBrokerLoginFlowAlias", "authenticationflow"}, "First login flow", "First Login Flow"},
		{link{FieldRuleReference, "identityprovider", "postBrokerLoginFlowAlias", "authenticationflow"}, "Post login flow", "when configuring the identity provider"},
		{link{FieldRuleReference, "user", "serviceAccountClientId", "client"}, "Using a service account", "Each OIDC client has a built-in"},
		{link{FieldRuleReference, "component", "parentId", "component"}, "Adding a hard-coded role LDAP mapper", "to the ID of the LDAP provider instance"},
		{link{FieldRuleReference, "group", "parentId", "group"}, "Groups", "a group can have only one parent"},
		{link{FieldRuleReference, "user", "federationLink", "component"}, "LDAP mappers", "linked with LDAP"},
		{link{FieldRuleReference, "client", "authenticationFlowBindingOverrides", "authenticationflow"}, "", ""},
		{link{FieldRuleReference, "authenticationexecution", "parentFlow", "authenticationflow"}, "Listing executions for a flow", "authentication/flows/FLOW_ALIAS/executions"},
		{link{FieldRuleReference, "authenticationexecutioninfo", "authenticationConfig", "authenticatorconfig"}, "Getting configuration for an execution", "`authenticationConfig` attribute, which contains the config ID"},
		{link{FieldRuleDeferred, "realm", "defaultRole", "role"}, "Using default roles", "automatically assign user role mappings"},
		{link{FieldRuleDeferred, "realm", "browserFlow", "authenticationflow"}, "Creating a password-less browser login flow", "Browser Flow"},
		{link{FieldRuleDeferred, "realm", "registrationFlow", "authenticationflow"}, "Setting up Google reCAPTCHA Enterprise", "Registration flow"},
		{link{FieldRuleDeferred, "realm", "directGrantFlow", "authenticationflow"}, "Adding X.509 Client Certificate Authentication to a Direct Grant Flow", "Direct Grant Flow"},
		{link{FieldRuleDeferred, "realm", "resetCredentialsFlow", "authenticationflow"}, "Creating a password-less browser login flow", "Reset credentials flow"},
		{link{FieldRuleDeferred, "realm", "clientAuthenticationFlow", "authenticationflow"}, "Kubernetes identity providers", "the client authentication flow"},
		{link{FieldRuleDeferred, "realm", "dockerAuthenticationFlow", "authenticationflow"}, "Docker authentication flow", "The authentication flow"},
		{link{FieldRuleDeferred, "realm", "firstBrokerLoginFlow", "authenticationflow"}, "Configuring existing authentication flows", "First broker login flow"},
		{link{FieldRuleOwnedParent, "client", "serviceAccountsEnabled", "user"}, "Using a service account", "Service account roles"},
		{link{FieldRuleOwner, "role", "containerId", "client"}, "Client roles", "Each client gets its own namespace"},
		{link{FieldRuleParentAddress, "authenticationflow", "alias", ""}, "Listing executions for a flow", "authentication/flows/FLOW_ALIAS/executions"},
	} {
		if tc.heading != "" {
			assert.Contains(t, sections[tc.heading], tc.text, "%s.%s: %s", tc.source, tc.field, tc.heading)
		}
		expected = append(expected, tc.link)
	}
	for _, role := range []string{FieldRuleReference, FieldRuleDeferred, FieldRuleOwnedParent, FieldRuleOwner, FieldRuleParentAddress} {
		for _, r := range spec.fieldRules(role) {
			field := r.Field
			if role == FieldRuleOwnedParent {
				field = r.When
			}
			actual = append(actual, link{role, r.Type, field, r.Target})
		}
	}
	assert.ElementsMatch(t, expected, actual, "missing or unaccounted relationship field")
	// A top-level component uses the realm ID instead of another component ID.
	assert.Contains(t, sections["Generating new realm keys"], "Set the `parentId` attribute to the value of the target realm’s ID")
	t.Logf("%d relationship fields and parent rules checked against the loaded spec", len(actual))
}

func TestADRExecutionConfigReference(t *testing.T) {
	spec, err := NewSpec(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
	for _, rule := range spec.FieldReferences() {
		if rule.Type == "authenticationexecutioninfo" && rule.Field == "authenticationConfig" {
			assert.Equal(t, "authenticatorconfig", rule.Target)
			assert.True(t, rule.ByID, "the guide specifies the configuration ID, not its alias")
			assert.False(t, rule.MapValues, "authenticationConfig is a single string")
			return
		}
	}
	t.Fatal("missing authenticationexecutioninfo.authenticationConfig reference")
}

// The spec gives the route to a child object. This alone does not make
// its PUT or DELETE a membership operation.
func TestADRNavigationWithoutGuideKinds(t *testing.T) {
	var file RelationshipOverridesFile
	for _, kind := range defaultRelationshipKinds() {
		file.Overrides = append(file.Overrides, RelationshipOverride{Name: kind.Name, Disabled: true})
	}
	data, err := yaml.Marshal(file)
	require.NoError(t, err)
	path := specDir(t, map[string]string{"relationship-overrides.yaml": string(data)})
	raw := renamedSpecBytes(t, func(s string) string { return s }, addWidgets)
	require.NoError(t, os.WriteFile(path, raw, 0600))
	spec, err := NewSpec(path)
	require.NoError(t, err)
	require.Empty(t, spec.Registry().Kinds(), "spec navigation must not register extra kinds")

	var paths []string
	for _, edge := range inferEdges(spec) {
		if edge.Parent == "realms" && edge.Child == "widgets" {
			paths = append(paths, edge.Path)
		}
	}
	assert.Equal(t, []string{"/admin/realms/{realm}/widgets/{widget-id}"}, paths)
	assert.Empty(t, discoveredKinds(t, spec), "navigation must not imply membership writes")
}

// These typed examples are not the generic string-body POSTs on policy and
// permission. A guide example alone must never authorize an API request.
func TestADRGuideOnlyOperations(t *testing.T) {
	path := testutil.KeycloakSpecPath(t)
	data, err := os.ReadFile(filepath.Join(filepath.Dir(path), "..", "docs", "keycloak-admin.md"))
	require.NoError(t, err)
	spec, err := NewSpec(path)
	require.NoError(t, err)
	operations := specOperations(spec)
	for _, suffix := range []string{"policy/user", "policy/group", "policy/role", "permission/scope"} {
		endpoint := "{realm}/clients/{client-uuid}/authz/resource-server/" + suffix
		assert.Contains(t, string(data), "POST /admin/realms/"+endpoint+"\n")
		_, declared := operations[http.MethodPost+" "+writeTemplateKey(endpoint)]
		if !declared {
			_, active := spec.Registry().ByWriteTemplate(endpoint)
			assert.False(t, active, "guide-only POST %s", endpoint)
			t.Logf("no typed POST in the supplied spec: %s", endpoint)
		}
	}
}

func assertInactiveRelationship(t *testing.T, spec *Spec, kind RelationshipKind) {
	t.Helper()
	registry := spec.Registry()
	_, named := registry.ByName(kind.Name)
	_, read := registry.ByPath(kind.ReadPath)
	_, write := registry.ByWriteTemplate(kind.WriteTemplate)
	_, remove := registry.ByWriteTemplate(kind.DeleteTemplate)
	assert.False(t, named || read || write || remove, "%s still registered: name=%t read=%t write=%t delete=%t", kind.Name, named, read, write, remove)
	assert.Empty(t, spec.RelationshipParamTypes(kind.Name), kind.Name)
}

func TestADRRelationshipRequiresWrite(t *testing.T) {
	// Keep every GET, but remove every corresponding write.
	kinds := defaultRelationshipKinds()
	raw := renamedSpecBytes(t, func(s string) string { return s }, func(doc map[string]any) {
		for path, value := range doc["paths"].(map[string]any) {
			for _, kind := range kinds {
				if writeTemplateKey(strings.TrimPrefix(path, "/admin/realms/")) == writeTemplateKey(kind.WriteTemplate) {
					delete(value.(map[string]any), strings.ToLower(kind.WriteMethod))
				}
			}
		}
	})
	spec, err := NewSpecFromBytes(raw)
	require.NoError(t, err)
	discovered := discoveredKinds(t, spec)
	for _, kind := range kinds {
		_, ok := discovered[kind.Name]
		assert.False(t, ok, "%s is still advertised without its %s", kind.Name, kind.WriteMethod)
		assertInactiveRelationship(t, spec, kind)
	}
}

// A collection POST has no item parameter. Only the DELETE declares its name.
func TestADRDeleteOnlyParametersFollowSpec(t *testing.T) {
	raw := renamedSpecBytes(t, func(name string) string {
		switch name {
		case "member-id":
			return "memberKey"
		case "alias":
			return "providerKey"
		}
		return name
	}, nil)
	spec, err := NewSpecFromBytes(raw)
	require.NoError(t, err)
	for _, tc := range []struct{ kind, collection, key, value string }{
		{"organization-member", "members", "memberKey", "alice"},
		{"organization-identity-provider", "identity-providers", "providerKey", "corp"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			kind, ok := spec.Registry().ByName(tc.kind)
			require.True(t, ok)
			collection := "{realm}/organizations/{org-id}/" + tc.collection
			want := collection + "/{" + tc.key + "}"
			assert.Equal(t, want, kind.DeleteTemplate)
			actual, err := NewRelationshipOperation(collection, http.MethodPost, map[string]string{"realm": "demo", "org-id": "org"}, tc.value)
			require.NoError(t, err)
			remove, err := BuildDeleteOperation(actual, kind)
			require.NoError(t, err)
			assert.Equal(t, http.MethodDelete, remove.Method)
			assert.Equal(t, want, remove.Template)
			assert.Equal(t, tc.value, remove.PathParams[tc.key])
			assert.Equal(t, actual.Path+"/"+tc.value, remove.Path)
			_, _, err = spec.Operation(spec.RealmCollectionPath()+"/"+remove.Template, remove.Method)
			require.NoError(t, err)
		})
	}
}
