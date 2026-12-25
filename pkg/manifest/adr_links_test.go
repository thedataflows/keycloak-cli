package manifest_test

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// ADR 0003 and 0005: a link must still name the same two objects when
// imported into a realm that assigns different IDs. Check the original seed
// independently: two equal exports could both have lost a link or its data.
func TestADR3AllRelationshipKinds(t *testing.T) {
	source, service, kinds, _, _, _ := seedRelationshipKinds(t)
	query := manifest.FetchQuery{
		Realm: "demo", Resources: "realm,user,group,role,client,clientscope,organization,identityprovider",
		Depth: 2, FullRepresentation: true, IncludeRelationships: true,
	}
	fetched, err := service.Fetch(t.Context(), query)
	require.NoError(t, err)
	require.Empty(t, fetched.Failures)
	_, links := manifest.NormalizeExport(fetched)

	const (
		viewer = `[{"name":"viewer"}]`
		reader = `[{"name":"reader","clientRole":true,"client":"app"}]`
		writer = `[{"name":"writer","clientRole":true,"client":"api"}]`
		editor = `[{"name":"editor"}]`
	)
	want := map[string]struct{ request, body string }{
		"user-group-membership":                  {"PUT demo/users/alice/groups/devs", ""},
		"user-realm-role-mapping":                {"POST demo/users/alice/role-mappings/realm", viewer},
		"user-client-role-mapping":               {"POST demo/users/alice/role-mappings/clients/app", reader},
		"user-federated-identity":                {"POST demo/users/alice/federated-identity/corp", `{"identityProvider":"corp","userId":"ext-1","userName":"alice"}`},
		"group-realm-role-mapping":               {"POST demo/groups/devs/role-mappings/realm", viewer},
		"group-client-role-mapping":              {"POST demo/groups/devs/role-mappings/clients/app", reader},
		"role-composite-mapping":                 {"POST demo/roles-by-id/viewer/composites", editor},
		"client-role-composite":                  {"POST demo/clients/app/roles/reader/composites", editor},
		"client-scope-realm-role-mapping":        {"POST demo/client-scopes/profile-x/scope-mappings/realm", viewer},
		"client-scope-client-role-mapping":       {"POST demo/client-scopes/profile-x/scope-mappings/clients/api", writer},
		"client-realm-scope-mapping":             {"POST demo/clients/app/scope-mappings/realm", viewer},
		"client-client-scope-mapping":            {"POST demo/clients/app/scope-mappings/clients/api", writer},
		"organization-member":                    {"POST demo/organizations/acme/members", `"alice"`},
		"organization-identity-provider":         {"POST demo/organizations/acme/identity-providers", `"corp"`},
		"organization-group-member":              {"PUT demo/organizations/acme/groups/org-child/members/alice", ""},
		"organization-group-child":               {"POST demo/organizations/acme/groups/org-top/children", `{"name":"org-child"}`},
		"organization-group-realm-role-mapping":  {"POST demo/organizations/acme/groups/org-child/role-mappings/realm", viewer},
		"organization-group-client-role-mapping": {"POST demo/organizations/acme/groups/org-child/role-mappings/clients/app", reader},
		"default-group-membership":               {"PUT demo/default-groups/devs", ""},
		"realm-default-client-scope":             {"PUT demo/default-default-client-scopes/profile-x", ""},
		"realm-optional-client-scope":            {"PUT demo/default-optional-client-scopes/profile-x", ""},
		"client-default-scope":                   {"PUT demo/clients/app/default-client-scopes/profile-x", ""},
		"client-optional-scope":                  {"PUT demo/clients/api/optional-client-scopes/profile-x", ""},
	}
	// The guide describes both mappings, but 26.6.2 has neither endpoint.
	if os.Getenv("KEYCLOAK_VERSION") == "26.6.2" {
		delete(want, "organization-group-realm-role-mapping")
		delete(want, "organization-group-client-role-mapping")
	}
	require.Len(t, kinds, len(want))
	for _, link := range links {
		expected, ok := want[link.Kind]
		require.True(t, ok, "unexpected or duplicate link: %s %s", link.Kind, link.Path)
		delete(want, link.Kind)
		assert.Equal(t, expected.request, link.Method+" "+link.Path, link.Kind)
		if expected.body == "" {
			assert.Empty(t, link.Data, link.Kind)
		} else {
			assert.JSONEq(t, expected.body, string(link.Data), link.Kind)
		}
	}
	assert.Empty(t, want, "missing seeded relationships")
	t.Logf("%d seeded kinds, %d canonical links", len(kinds), len(links))
	replayOnEmpty(t, source, service, query, kinds)
}
