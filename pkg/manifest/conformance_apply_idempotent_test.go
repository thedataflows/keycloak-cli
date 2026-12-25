package manifest_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// conformanceID returns an id that the fake server did not make: an id from another server.
func conformanceID(n int) string { return fmt.Sprintf("aaaaaaaa-0000-4000-8000-%012d", n) }

// conformanceManifest is the manifest of the ADR 0002 compliance check. With
// foreignIDs each object has an id from another server and the references use
// those ids. Without, no object has an id and the references use names (the
// canonical export form).
func conformanceManifest(foreignIDs bool) ([]manifest.Resource, []manifest.RelationshipOperation) {
	ref := func(n int, name string) string {
		if foreignIDs {
			return conformanceID(n)
		}
		return name
	}
	object := func(n int, resourceType, parentType string, data map[string]interface{}) manifest.Resource {
		if foreignIDs && n > 0 {
			data["id"] = conformanceID(n)
		}
		return manifest.Resource{Type: resourceType, Realm: "demo", ParentType: parentType, Data: data}
	}
	resources := []manifest.Resource{
		object(0, "realm", "", map[string]interface{}{"realm": "demo", "enabled": true}),
		object(1, "user", "", map[string]interface{}{"username": "alice", "enabled": true}),
		object(2, "client", "", map[string]interface{}{"clientId": "app"}),
		object(4, "group", "group", map[string]interface{}{"name": "backend", "groupId": ref(3, "devs")}),
		object(3, "group", "", map[string]interface{}{"name": "devs"}),
		object(5, "role", "", map[string]interface{}{"name": "auditor"}),
		object(6, "role", "client", map[string]interface{}{"name": "reader", "clientUuid": ref(2, "app")}),
		object(7, "clientscope", "", map[string]interface{}{"name": "extra", "protocol": "openid-connect"}),
		object(0, "identityprovider", "", map[string]interface{}{
			"alias": "corp", "providerId": "oidc", "enabled": true, "firstBrokerLoginFlowAlias": "corp-first-login",
			"config": map[string]interface{}{"clientId": "kc", "clientSecret": "s3cret", "authorizationUrl": "https://idp.test/auth", "tokenUrl": "https://idp.test/token"},
		}),
		object(8, "identityprovidermapper", "identityprovider", map[string]interface{}{
			"name": "department", "alias": "corp", "identityProviderAlias": "corp", "identityProviderMapper": "hardcoded-attribute-idp-mapper",
			"config": map[string]interface{}{"attribute": "department", "attribute.value": "it"},
		}),
		object(9, "organization", "", map[string]interface{}{"name": "acme", "alias": "acme", "domains": []interface{}{map[string]interface{}{"name": "acme.test"}}}),
		object(11, "component", "", map[string]interface{}{
			"name": "email", "providerId": "user-attribute-ldap-mapper", "providerType": "org.keycloak.storage.ldap.mappers.LDAPStorageMapper", "parentId": ref(10, "ldap"),
		}),
		object(10, "component", "", map[string]interface{}{"name": "ldap", "providerId": "ldap", "providerType": "org.keycloak.storage.UserStorageProvider"}),
		object(12, "authenticationflow", "", map[string]interface{}{"alias": "corp-first-login", "providerId": "basic-flow", "topLevel": true, "builtIn": false}),
		object(13, "protocolmapper", "client", map[string]interface{}{
			"name": "department", "protocol": "openid-connect", "protocolMapper": "oidc-usermodel-attribute-mapper", "clientUuid": ref(2, "app"),
			"config": map[string]interface{}{"user.attribute": "department", "claim.name": "department"},
		}),
	}

	realmRole := map[string]interface{}{"name": "auditor"}
	clientRole := map[string]interface{}{"name": "reader", "clientRole": true, "client": "app"}
	if foreignIDs {
		realmRole["id"] = conformanceID(5)
		clientRole = map[string]interface{}{"id": conformanceID(6), "name": "reader", "clientRole": true, "containerId": conformanceID(2)}
	}
	relationship := func(kind, path string, payload interface{}) manifest.RelationshipOperation {
		rel := manifest.RelationshipOperation{Kind: kind, Path: path}
		if payload != nil {
			rel.Data, _ = json.Marshal(payload)
		}
		return rel
	}
	relationships := []manifest.RelationshipOperation{
		relationship("user-group-membership", "demo/users/"+ref(1, "alice")+"/groups/"+ref(3, "devs"), nil),
		relationship("user-realm-role-mapping", "demo/users/"+ref(1, "alice")+"/role-mappings/realm", []interface{}{realmRole}),
		relationship("user-client-role-mapping", "demo/users/"+ref(1, "alice")+"/role-mappings/clients/"+ref(2, "app"), []interface{}{clientRole}),
		relationship("organization-member", "demo/organizations/"+ref(9, "acme")+"/members", ref(1, "alice")),
	}
	return resources, relationships
}

// conformanceActions counts the results of a report by action.
func conformanceActions(report manifest.ApplyReport) map[string]int {
	actions := map[string]int{}
	for _, result := range report.Results {
		actions[result.Action]++
	}
	return actions
}

func conformanceFailures(report manifest.ApplyReport) []string {
	var failures []string
	for _, result := range report.Results {
		if result.Action == "failed" {
			failures = append(failures, fmt.Sprintf("%s %s: %s", result.Resource, result.Name, result.Error))
		}
	}
	return failures
}

// TestConformance_ApplyTwiceIsIdempotent is the compliance check of ADR 0002:
// the second apply of the same manifest creates nothing, fails nothing and
// does not change the server.
func TestConformance_ApplyTwiceIsIdempotent(t *testing.T) {
	for _, foreignIDs := range []bool{true, false} {
		t.Run(fmt.Sprintf("foreignIDs=%v", foreignIDs), func(t *testing.T) {
			fk := newFakeKeycloak(t)
			service := newServiceForTest(t, fk.URL())
			options := manifest.ApplyOptions{ContinueOnError: true}

			resources, relationships := conformanceManifest(foreignIDs)
			first, err := service.Apply(context.Background(), resources, relationships, options)
			require.NoError(t, err)
			require.Empty(t, conformanceFailures(first), "run 1")
			require.Zero(t, first.Failed, "run 1")

			// Run 1 made each object one time and each relationship.
			base := "/admin/realms/demo"
			clientID, _ := fk.Objects(base + "/clients")[0]["id"].(string)
			userID, _ := fk.Objects(base + "/users")[0]["id"].(string)
			devsID, _ := fk.Objects(base + "/groups")[0]["id"].(string)
			orgID, _ := fk.Objects(base + "/organizations")[0]["id"].(string)
			for path, count := range map[string]int{
				"/admin/realms": 1, base + "/users": 1, base + "/clients": 1, base + "/groups": 1, base + "/groups/" + devsID + "/children": 1,
				base + "/roles": 1, base + "/clients/" + clientID + "/roles": 1, base + "/client-scopes": 1,
				base + "/identity-provider/instances": 1, base + "/identity-provider/instances/corp/mappers": 1,
				base + "/organizations": 1, base + "/components": 2, base + "/authentication/flows": 1,
				base + "/clients/" + clientID + "/protocol-mappers/models": 1,
			} {
				assert.Len(t, fk.Objects(path), count, path)
			}
			snapshot := fk.Snapshot()
			export := func() manifest.LoadResult {
				t.Helper()
				fetched, err := service.Fetch(t.Context(), manifest.FetchQuery{
					Realm: "demo", Resources: liveCoreTypes, Depth: 1, IncludeRelationships: true, FullRepresentation: true,
				})
				require.NoError(t, err)
				require.Empty(t, fetched.Failures)
				objects, links := manifest.NormalizeExport(fetched)
				require.NotEmpty(t, objects)
				require.NotEmpty(t, links)
				return manifest.LoadResult{Resources: objects, Relationships: links}
			}
			before := export()
			for _, link := range []string{
				base + "/users/" + userID + "/groups", base + "/users/" + userID + "/role-mappings/realm",
				base + "/users/" + userID + "/role-mappings/clients/" + clientID, base + "/organizations/" + orgID + "/members",
			} {
				assert.Contains(t, snapshot, `"`+link[1:]+`": [`, "relationship is not on the server")
			}

			resources, relationships = conformanceManifest(foreignIDs)
			second, err := service.Apply(context.Background(), resources, relationships, options)
			require.NoError(t, err)
			assert.Empty(t, conformanceFailures(second), "run 2")
			assert.Zero(t, second.Failed, "run 2")
			assert.Zero(t, conformanceActions(second)["created"], "run 2 must create nothing: %v", conformanceActions(second))
			assert.Equal(t, snapshot, fk.Snapshot(), "run 2 must not change the server")
			assert.Empty(t, liveExportDiff(service.Spec(), before, export()), "run 2 changed the fetched state")
		})
	}
}
