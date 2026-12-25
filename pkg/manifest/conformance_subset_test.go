package manifest_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// seededConformanceServer returns a service on a fake server that has the
// objects and the relationships of the conformance manifest.
func seededConformanceServer(t *testing.T) manifest.Service {
	t.Helper()
	fk := newFakeKeycloak(t)
	service := newServiceForTest(t, fk.URL())
	resources, relationships := conformanceManifest(true)
	seeded, err := service.Apply(context.Background(), resources, relationships, manifest.ApplyOptions{})
	require.NoError(t, err)
	require.Empty(t, conformanceFailures(seeded))
	return service
}

// TestConformance_SubsetExportHasOnlyItsRelationships (ADR 0003): a fetch of
// a subset of types with relationships gives only the relationships of the
// fetched objects, not all relationships of the realm.
func TestConformance_SubsetExportHasOnlyItsRelationships(t *testing.T) {
	service := seededConformanceServer(t)
	fetch := func(resources string) manifest.FetchReport {
		t.Helper()
		fetched, err := service.Fetch(context.Background(), manifest.FetchQuery{Realm: "demo", Resources: resources, IncludeRelationships: true, FullRepresentation: true})
		require.NoError(t, err)
		require.Empty(t, fetched.Failures)
		require.NotEmpty(t, fetched.Resources)
		return fetched
	}
	assert.Empty(t, fetch("clientscope").Relationships, "a client scope has no relationship")
	assert.Len(t, fetch("user").Relationships, 3, "the group, the realm role and the client role of the user")
	assert.Len(t, fetch("organization").Relationships, 1, "the member of the organization")
}

// TestConformance_SubsetExportHasNoForeignID (ADR 0003): the canonical export
// of a subset has no id of its server, also for the end of a relationship
// that is not in the subset. An other server finds that object by its name.
func TestConformance_SubsetExportHasNoForeignID(t *testing.T) {
	service := seededConformanceServer(t)
	fetched, err := service.Fetch(context.Background(), manifest.FetchQuery{Realm: "demo", Resources: "user", IncludeRelationships: true, FullRepresentation: true})
	require.NoError(t, err)
	require.Empty(t, fetched.Failures)
	require.NotEmpty(t, fetched.Relationships)
	resources, relationships := manifest.NormalizeExport(fetched)
	data, err := json.Marshal(map[string]interface{}{"resources": resources, "relationships": relationships})
	require.NoError(t, err)
	assert.NotContains(t, string(data), "00000000-0000-4000-8000-", "the canonical export has no id of its server")
}

// TestConformance_ReferenceFieldsAreExportedByName (ADR 0003, ADR 0005): a
// field that holds the id of an other object (the flow overrides of a client,
// the federation link of a user) has the name of that object in the canonical
// export. Apply on an other server writes the id of that server.
func TestConformance_ReferenceFieldsAreExportedByName(t *testing.T) {
	ctx := context.Background()
	serverA := newFakeKeycloak(t)
	const realm = "/admin/realms/demo"
	serverA.Seed("POST", "/admin/realms", map[string]interface{}{"realm": "demo"})
	_, flowID := serverA.Seed("POST", realm+"/authentication/flows", map[string]interface{}{"alias": "my-browser", "providerId": "basic-flow", "topLevel": true, "builtIn": false})
	_, ldapID := serverA.Seed("POST", realm+"/components", map[string]interface{}{"name": "ldap", "providerId": "ldap", "providerType": "org.keycloak.storage.UserStorageProvider"})
	serverA.Seed("POST", realm+"/clients", map[string]interface{}{"clientId": "app", "authenticationFlowBindingOverrides": map[string]interface{}{"browser": flowID}})
	serverA.Seed("POST", realm+"/users", map[string]interface{}{"username": "alice", "federationLink": ldapID})

	fetched, err := newServiceForTest(t, serverA.URL()).Fetch(ctx, manifest.FetchQuery{Realm: "demo", Resources: "client,user,authenticationflow,component", FullRepresentation: true})
	require.NoError(t, err)
	require.Empty(t, fetched.Failures)
	resources, relationships := manifest.NormalizeExport(fetched)
	data, err := json.Marshal(resources)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "00000000-0000-4000-8000-", "the canonical export has no id of its server")
	assert.Contains(t, string(data), `"browser":"my-browser"`)
	assert.Contains(t, string(data), `"federationLink":"ldap"`)

	serverB, serviceB := emptyServer(t)
	serverB.Seed("POST", "/admin/realms", map[string]interface{}{"realm": "demo"})
	report, err := serviceB.Apply(ctx, resources, relationships, manifest.ApplyOptions{ContinueOnError: true})
	require.NoError(t, err)
	assert.Empty(t, conformanceFailures(report))
	assert.Zero(t, conformanceActions(report)["warning"], "%v", report.Results)
	find := func(path, field, value string) map[string]interface{} {
		t.Helper()
		for _, object := range serverB.Objects(realm + path) {
			if object[field] == value {
				return object
			}
		}
		require.Failf(t, "no object", "%s with %s %q", path, field, value)
		return nil
	}
	overrides, _ := find("/clients", "clientId", "app")["authenticationFlowBindingOverrides"].(map[string]interface{})
	assert.Equal(t, find("/authentication/flows", "alias", "my-browser")["id"], overrides["browser"])
	assert.Equal(t, find("/components", "name", "ldap")["id"], find("/users", "username", "alice")["federationLink"])
}
