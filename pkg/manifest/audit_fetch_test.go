package manifest_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestAuditFederatedIdentityExportAndReplay(t *testing.T) {
	_, source, _, _, _, _ := seedRelationshipKinds(t)
	fetched, err := source.Fetch(t.Context(), manifest.FetchQuery{Realm: "demo", Resources: "user", IncludeRelationships: true})
	require.NoError(t, err)
	require.Empty(t, fetched.Failures)
	const account = `{"identityProvider":"corp","userId":"ext-1","userName":"alice"}`
	identity := func(links []manifest.RelationshipOperation) manifest.RelationshipOperation {
		t.Helper()
		for _, link := range links {
			if link.Kind == "user-federated-identity" {
				assert.JSONEq(t, account, string(link.Data))
				return link
			}
		}
		t.Fatal("missing federated identity")
		return manifest.RelationshipOperation{}
	}
	identity(fetched.Relationships)
	_, links := manifest.NormalizeExport(fetched)
	link := identity(links)

	target, service := emptyServer(t)
	target.Seed("POST", "/admin/realms", map[string]any{"realm": "demo"})
	_, user := target.Seed("POST", "/admin/realms/demo/users", map[string]any{"username": "alice"})
	target.Seed("POST", "/admin/realms/demo/identity-provider/instances", map[string]any{"alias": "corp", "providerId": "oidc"})
	report, err := service.Apply(t.Context(), nil, []manifest.RelationshipOperation{link}, manifest.ApplyOptions{})
	require.NoError(t, err)
	require.Empty(t, conformanceFailures(report))
	for _, req := range target.Requests() {
		if req.Method == "POST" && req.Path == "/admin/realms/demo/users/"+user+"/federated-identity/corp" {
			assert.JSONEq(t, account, req.Body)
			return
		}
	}
	t.Fatal("no POST for Alice and provider corp")
}

func TestAuditClientOnlyFlowBinding(t *testing.T) {
	const realm = "/admin/realms/demo"
	seedFlow := func(server *fakeKeycloak) string {
		t.Helper()
		server.Seed("POST", "/admin/realms", map[string]any{"realm": "demo"})
		_, id := server.Seed("POST", realm+"/authentication/flows", map[string]any{"alias": "my-browser", "providerId": "basic-flow", "topLevel": true, "builtIn": false})
		require.NotEmpty(t, id)
		return id
	}
	source := newFakeKeycloak(t)
	sourceID := seedFlow(source)
	const field = "authenticationFlowBindingOverrides"
	source.Seed("POST", realm+"/clients", map[string]any{"clientId": "app", field: map[string]any{"browser": sourceID}})
	service := newServiceForTest(t, source.URL())
	fetched, err := service.Fetch(t.Context(), manifest.FetchQuery{Realm: "demo", Resources: "client", Depth: 0, FullRepresentation: true})
	require.NoError(t, err)
	require.Empty(t, fetched.Failures)
	resources, links := manifest.NormalizeExport(fetched)
	require.Len(t, resources, 1)
	require.Equal(t, "client", resources[0].Type)
	assert.Equal(t, map[string]any{"browser": "my-browser"}, resources[0].Data[field])
	comparison, err := service.Compare(t.Context(), "demo", resources, links)
	require.NoError(t, err)
	assert.True(t, comparison.Match, "%+v", comparison)

	target := newFakeKeycloak(t)
	target.idPrefix = "bbbbbbbb"
	targetID := seedFlow(target)
	require.NotEqual(t, sourceID, targetID)
	report, err := newServiceForTest(t, target.URL()).Apply(t.Context(), resources, links, manifest.ApplyOptions{})
	require.NoError(t, err)
	require.Empty(t, conformanceFailures(report))
	assert.Zero(t, conformanceActions(report)["warning"], "%v", report.Results)
	clients := target.Objects(realm + "/clients")
	require.Len(t, clients, 1)
	assert.Equal(t, map[string]any{"browser": targetID}, clients[0][field])
}

func TestAuditEmptyUserSelectionSkipsMemberships(t *testing.T) {
	server, service, _, _, _, _ := seedRelationshipKinds(t)
	fetched, err := service.Fetch(t.Context(), manifest.FetchQuery{Realm: "demo", Resources: "user", Filter: "nobody", IncludeRelationships: true})
	require.NoError(t, err)
	require.Empty(t, fetched.Failures)
	assert.Empty(t, fetched.Resources)
	assert.Empty(t, fetched.Relationships)
	for _, req := range server.Requests() {
		if req.Method == "GET" && strings.Contains(req.Path, "/users/") {
			assert.NotContains(t, req.Path, "/groups")
		}
	}
	all, err := service.Fetch(t.Context(), manifest.FetchQuery{Realm: "demo", Resources: "relationships", IncludeRelationships: true})
	require.NoError(t, err)
	require.Empty(t, all.Failures)
	for _, link := range all.Relationships {
		if link.Kind == "user-group-membership" {
			return
		}
	}
	t.Fatal("relationship-only fetch lost Alice’s group membership")
}
