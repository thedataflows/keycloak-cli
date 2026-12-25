package manifest_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// conformanceCreateIndex returns the position of the first POST to a path
// with the given suffix whose body contains the text, or -1.
func conformanceCreateIndex(fk *fakeKeycloak, pathSuffix, bodyText string) int {
	return slices.IndexFunc(fk.Requests(), func(r fakeRequest) bool {
		return r.Method == "POST" && strings.HasSuffix(r.Path, pathSuffix) && strings.Contains(r.Body, bodyText)
	})
}

// TestConformance_ApplyOrdersByNameReferences (ADR 0005): an object that
// names an other object in a field is applied after that object, and an
// object is applied after the object of its own type that is its parent.
func TestConformance_ApplyOrdersByNameReferences(t *testing.T) {
	fk := newFakeKeycloak(t)
	fk.Seed("POST", "/admin/realms", map[string]interface{}{"realm": "demo"})
	service := newServiceForTest(t, fk.URL())

	resource := func(resourceType, parentType string, data map[string]interface{}) manifest.Resource {
		return manifest.Resource{Type: resourceType, Realm: "demo", ParentType: parentType, Data: data}
	}
	// Each dependent object is before its target in the manifest.
	report, err := service.Apply(context.Background(), []manifest.Resource{
		resource("user", "", map[string]interface{}{"username": "service-account-app", "serviceAccountClientId": "app"}),
		resource("identityprovider", "", map[string]interface{}{"alias": "corp", "providerId": "oidc", "firstBrokerLoginFlowAlias": "corp-first-login", "postBrokerLoginFlowAlias": "corp-post-login"}),
		resource("component", "", map[string]interface{}{"name": "email", "providerId": "user-attribute-ldap-mapper", "providerType": "org.keycloak.storage.ldap.mappers.LDAPStorageMapper", "parentId": "ldap"}),
		resource("group", "group", map[string]interface{}{"name": "backend", "groupId": "devs"}),
		resource("client", "", map[string]interface{}{"clientId": "app"}),
		resource("authenticationflow", "", map[string]interface{}{"alias": "corp-first-login", "providerId": "basic-flow", "topLevel": true}),
		resource("authenticationflow", "", map[string]interface{}{"alias": "corp-post-login", "providerId": "basic-flow", "topLevel": true}),
		resource("component", "", map[string]interface{}{"name": "ldap", "providerId": "ldap", "providerType": "org.keycloak.storage.UserStorageProvider"}),
		resource("group", "", map[string]interface{}{"name": "devs"}),
	}, nil, manifest.ApplyOptions{ContinueOnError: true})
	require.NoError(t, err)
	require.Empty(t, conformanceFailures(report))
	assert.Zero(t, conformanceActions(report)["warning"], "all references are in the manifest: %v", report.Results)

	for _, order := range []struct{ name, firstPath, firstBody, thenPath, thenBody string }{
		{"client before its service account user", "/clients", `"app"`, "/users", "service-account-app"},
		{"first login flow before the identity provider", "/authentication/flows", "corp-first-login", "/identity-provider/instances", `"corp"`},
		{"post login flow before the identity provider", "/authentication/flows", "corp-post-login", "/identity-provider/instances", `"corp"`},
		{"component before its sub-component", "/components", `"name":"ldap"`, "/components", `"name":"email"`},
		{"group before its child", "/groups", `"devs"`, "/children", `"backend"`},
	} {
		first := conformanceCreateIndex(fk, order.firstPath, order.firstBody)
		then := conformanceCreateIndex(fk, order.thenPath, order.thenBody)
		require.GreaterOrEqual(t, first, 0, order.name)
		assert.Greater(t, then, first, order.name)
	}

	// The parent given by name is on the server as the id of the parent.
	components := fk.Objects("/admin/realms/demo/components")
	require.Len(t, components, 2)
	assert.Equal(t, components[0]["id"], components[1]["parentId"])
}

// TestConformance_ApplyWarnsOnUnresolvedReference (ADR 0005): a reference to
// an object that is not in the manifest and not on the server, and a client
// flow override that apply removes, are warning results in the report.
func TestConformance_ApplyWarnsOnUnresolvedReference(t *testing.T) {
	fk := newFakeKeycloak(t)
	fk.Seed("POST", "/admin/realms", map[string]interface{}{"realm": "demo"})
	fk.Seed("POST", "/admin/realms/demo/authentication/flows", map[string]interface{}{"alias": "first broker login"})
	_, userID := fk.Seed("POST", "/admin/realms/demo/users", map[string]interface{}{"username": "alice"})
	service := newServiceForTest(t, fk.URL())

	report, err := service.Apply(context.Background(), []manifest.Resource{
		{Type: "identityprovider", Realm: "demo", Data: map[string]interface{}{"alias": "corp", "providerId": "oidc", "firstBrokerLoginFlowAlias": "no-such-flow"}},
		{Type: "identityprovider", Realm: "demo", Data: map[string]interface{}{"alias": "partner", "providerId": "oidc", "firstBrokerLoginFlowAlias": "first broker login"}},
		{Type: "client", Realm: "demo", Data: map[string]interface{}{"clientId": "app", "authenticationFlowBindingOverrides": map[string]interface{}{"browser": conformanceID(99)}}},
	}, []manifest.RelationshipOperation{
		{Kind: "user-group-membership", Path: "demo/users/" + userID + "/groups/no-such-group"},
	}, manifest.ApplyOptions{ContinueOnError: true})
	require.NoError(t, err)

	warnings := map[string]string{}
	for _, result := range report.Results {
		if result.Action == "warning" {
			warnings[result.Resource+" "+result.Name] += result.Warning
			assert.Less(t, result.Status, 400, "a warning is not a failure")
		}
	}
	assert.Contains(t, warnings["identityprovider corp"], "no-such-flow")
	assert.NotContains(t, warnings, "identityprovider partner", "the flow is on the server")
	assert.Contains(t, warnings["client app"], "browser")
	assert.Contains(t, warnings["relationship PUT demo/users/"+userID+"/groups/no-such-group"], "no-such-group")
	// The client is on the server without the override that has no target.
	clients := fk.Objects("/admin/realms/demo/clients")
	require.Len(t, clients, 1)
	assert.NotContains(t, clients[0], "authenticationFlowBindingOverrides")
}

// TestConformance_RealmFirstBrokerLoginFlowIsDeferred (ADR 0005): the realm
// gets firstBrokerLoginFlow only after the flow of the manifest is there.
func TestConformance_RealmFirstBrokerLoginFlowIsDeferred(t *testing.T) {
	fk := newFakeKeycloak(t)
	service := newServiceForTest(t, fk.URL())
	report, err := service.Apply(context.Background(), []manifest.Resource{
		{Type: "realm", Realm: "demo", Data: map[string]interface{}{"realm": "demo", "firstBrokerLoginFlow": "corp-first-login"}},
		{Type: "authenticationflow", Realm: "demo", Data: map[string]interface{}{"alias": "corp-first-login", "providerId": "basic-flow", "topLevel": true}},
	}, nil, manifest.ApplyOptions{ContinueOnError: true})
	require.NoError(t, err)
	require.Empty(t, conformanceFailures(report))

	requests := fk.Requests()
	flow := conformanceCreateIndex(fk, "/authentication/flows", "corp-first-login")
	realmWrite := slices.IndexFunc(requests, func(r fakeRequest) bool {
		return r.Method != "GET" && strings.Contains(r.Body, "firstBrokerLoginFlow")
	})
	require.GreaterOrEqual(t, flow, 0)
	assert.Greater(t, realmWrite, flow, "the realm field must be sent after the flow exists")
	assert.Equal(t, "corp-first-login", fk.Objects("/admin/realms")[0]["firstBrokerLoginFlow"])
}
