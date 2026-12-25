package kcapi

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	v3 "github.com/pb33f/libopenapi/datamodel/high/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
)

// specOperations returns the "METHOD wildcard-path" keys of a spec, without
// the admin/realms prefix.
func specOperations(spec *Spec) map[string]struct{} {
	operations := make(map[string]struct{})
	spec.ForEachOperation(func(path, method string, _ *v3.Operation, _ *v3.PathItem) {
		operations[method+" "+writeTemplateKey(spec.NormalizeRelationshipPath(path))] = struct{}{}
	})
	return operations
}

func discoveredKinds(t *testing.T, spec *Spec) map[string]RelationshipOperationPattern {
	t.Helper()
	patterns, err := spec.DiscoverRelationshipPatterns()
	require.NoError(t, err)
	byKind := make(map[string]RelationshipOperationPattern, len(patterns))
	for _, pattern := range patterns {
		byKind[pattern.Kind] = pattern
	}
	return byKind
}

// ADR 0005 compliance check: each relationship that the administration guide
// gives, and that the REST API exposes as a sub-resource, has a registry kind
// that matches the bundled spec.
func TestConformance_AdminGuideRelationshipsHaveRegistryKinds(t *testing.T) {
	guidePath := filepath.Join(filepath.Dir(testutil.KeycloakSpecPath(t)), "..", "docs", "keycloak-admin.md")
	guide, err := os.ReadFile(guidePath)
	require.NoError(t, err)
	sections := adminGuideSections(string(guide))
	evidence := map[string]string{
		"Groups":                                          "Users can be members of any number of groups and inherit the attributes and role mappings assigned to each group",
		"Assigning role mappings":                         "assign role mappings to a user",
		"Converting a role to a composite role":           "Any realm or client level role",
		"Role scope mappings":                             "role mappings that are explicitly specified for the client",
		"Client scopes":                                   "role scope mappings",
		"Link client scope with the client":               "There are two ways of linking",
		"Realm default client scopes":                     "Optional Client Scope",
		"Using default groups":                            "automatically assign group membership",
		"Link existing user to the identity provider":     "link existing Keycloak user to the identity provider",
		"Managing members":                                "realm user but with a link to one or more organizations",
		"Linking an identity provider to an organization": "identity provider can be linked to an organization",
		"Creating groups":                                 "create nested structures",
		"Adding members to groups":                        "Select one or more organization members",
		"Assigning roles to groups":                       "Organization groups support realm and client role mappings, just like realm groups",
	}

	spec, err := NewSpec(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
	operations := specOperations(spec)
	discovered := discoveredKinds(t, spec)

	relationships := []struct {
		relationship string
		section      string // title of the guide section that gives the relationship
		kind         string
	}{
		{"user is a member of a group", "Groups", "user-group-membership"},
		{"user has a realm role", "Assigning role mappings", "user-realm-role-mapping"},
		{"user has a client role", "Assigning role mappings", "user-client-role-mapping"},
		{"group has a realm role", "Assigning roles to groups", "group-realm-role-mapping"},
		{"group has a client role", "Assigning roles to groups", "group-client-role-mapping"},
		{"realm role is a composite of roles", "Converting a role to a composite role", "role-composite-mapping"},
		{"client role is a composite of roles", "Converting a role to a composite role", "client-role-composite"},
		{"client scope is limited to realm roles", "Role scope mappings", "client-realm-scope-mapping"},
		{"client scope is limited to client roles", "Role scope mappings", "client-client-scope-mapping"},
		{"client scope has realm roles in its scope", "Client scopes", "client-scope-realm-role-mapping"},
		{"client scope has client roles in its scope", "Client scopes", "client-scope-client-role-mapping"},
		{"client has a default client scope", "Link client scope with the client", "client-default-scope"},
		{"client has an optional client scope", "Link client scope with the client", "client-optional-scope"},
		{"realm has a default client scope", "Realm default client scopes", "realm-default-client-scope"},
		{"realm has an optional client scope", "Realm default client scopes", "realm-optional-client-scope"},
		{"realm has a default group", "Using default groups", "default-group-membership"},
		{"user is linked to an identity provider account", "Link existing user to the identity provider", "user-federated-identity"},
		{"organization has a member", "Managing members", "organization-member"},
		{"organization is linked to an identity provider", "Linking an identity provider to an organization", "organization-identity-provider"},
		{"organization group has a child group", "Creating groups", "organization-group-child"},
		{"organization group has a member", "Adding members to groups", "organization-group-member"},
		{"organization group has a realm role", "Assigning roles to groups", "organization-group-realm-role-mapping"},
		{"organization group has a client role", "Assigning roles to groups", "organization-group-client-role-mapping"},
	}

	covered := make(map[string]struct{})
	for _, tc := range relationships {
		t.Run(tc.kind, func(t *testing.T) {
			assert.True(t, strings.Contains(string(guide), ")"+tc.section+"\n"), "the guide must have the section %q for: %s", tc.section, tc.relationship)
			require.NotEmpty(t, evidence[tc.section])
			assert.Contains(t, sections[tc.section], evidence[tc.section], tc.relationship)

			kind, ok := defaultsSpec().Registry().ByName(tc.kind)
			require.True(t, ok, "no registry kind for: %s", tc.relationship)
			_, hasRead := operations[http.MethodGet+" "+writeTemplateKey("{realm}"+kind.ReadPath)]
			_, hasWrite := operations[kind.WriteMethod+" "+writeTemplateKey(kind.WriteTemplate)]
			_, isDiscovered := discovered[tc.kind]
			if !hasRead && !hasWrite {
				// Older specs omit the organization group role endpoints.
				assert.Contains(t, []string{"organization-group-realm-role-mapping", "organization-group-client-role-mapping"}, tc.kind)
				assert.False(t, isDiscovered, "guide-only relationship with no operation")
				assertInactiveRelationship(t, spec, kind)
				return
			}
			assert.True(t, hasRead, "the spec must have GET %s", kind.ReadPath)
			assert.True(t, isDiscovered, "the read path %s must be discovered on the bundled spec", kind.ReadPath)
			assert.True(t, hasWrite, "the spec must have %s %s", kind.WriteMethod, kind.WriteTemplate)
			active, ok := spec.Registry().ByName(kind.Name)
			require.True(t, ok)
			if active.DeleteTemplate != "" {
				_, declared := operations[active.DeleteMethod+" "+writeTemplateKey(active.DeleteTemplate)]
				assert.True(t, declared, "undeclared relationship delete: %s %s", active.DeleteMethod, active.DeleteTemplate)
			} else {
				_, declared := operations[http.MethodDelete+" "+writeTemplateKey(kind.DeleteTemplate)]
				assert.False(t, declared, "lost a declared delete: %s", kind.DeleteTemplate)
			}
		})
		covered[tc.kind] = struct{}{}
	}

	// Each registry entry must be in the list above: a kind with no guide
	// section is knowledge that the guide does not give.
	for _, kind := range defaultRelationshipKinds() {
		_, ok := covered[kind.Name]
		assert.True(t, ok, "registry kind %s has no guide section in this test", kind.Name)
	}
}

// ADR 0005 gap 2: organization group role mappings are registry kinds.
func TestConformance_OrganizationGroupRoleMappingKinds(t *testing.T) {
	spec, err := NewSpec(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
	discovered := discoveredKinds(t, spec)
	operations := specOperations(spec)

	for _, tc := range []struct {
		kind    string
		parents []string
	}{
		{"organization-group-realm-role-mapping", []string{"organization", "group"}},
		{"organization-group-client-role-mapping", []string{"organization", "group", "client"}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			pattern, ok := discovered[tc.kind]
			kind, known := defaultsSpec().Registry().ByName(tc.kind)
			require.True(t, known)
			if _, exists := operations[http.MethodPost+" "+writeTemplateKey(kind.WriteTemplate)]; !exists {
				assert.False(t, ok)
				assert.Empty(t, spec.RelationshipParamTypes(tc.kind))
				return
			}
			require.True(t, ok, "the kind must be discovered on the bundled spec")
			assert.Equal(t, "group", pattern.ResourceA)
			assert.Equal(t, "role", pattern.ResourceB)
			assert.Equal(t, http.MethodPost, pattern.RelationshipMethod)
			assert.True(t, pattern.BulkPayload)

			assert.Equal(t, tc.parents, pathParentTypes(t, spec, pattern.Path))
			assert.NotEmpty(t, defaultsSpec().RelationshipParamTypes(tc.kind))
		})
	}

	// The realm group kinds keep their own paths.
	assert.Equal(t, "/admin/realms/{realm}/groups/{group-id}/role-mappings/realm", discovered["group-realm-role-mapping"].Path)
}

// ADR 0001 gap 7: the parameter types of a relationship kind use the
// parameter names of the supplied spec.
func TestConformance_RelationshipParamTypesFollowRenamedSpec(t *testing.T) {
	specPath := filepath.Join(t.TempDir(), "renamed.spec.json")
	require.NoError(t, os.WriteFile(specPath, renamedSpecBytes(t, renamedParam, nil), 0o644))
	spec, err := NewSpec(specPath)
	require.NoError(t, err)

	operations := specOperations(spec)
	for _, kind := range defaultRelationshipKinds() {
		if _, exists := operations[kind.WriteMethod+" "+writeTemplateKey(kind.WriteTemplate)]; !exists {
			assert.Empty(t, spec.RelationshipParamTypes(kind.Name), "kind %s has no write operation", kind.Name)
			continue
		}
		want := make(map[string]string, len(kind.ParamTypes))
		for label, resourceType := range kind.ParamTypes {
			want[renamedParam(label)] = resourceType
		}
		assert.Equal(t, want, spec.RelationshipParamTypes(kind.Name), "kind %s", kind.Name)
	}
}
