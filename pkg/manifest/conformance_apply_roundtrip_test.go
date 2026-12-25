package manifest_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// TestConformance_CanonicalExportAppliesOnItsServer (ADR 0003): the canonical
// export has names in the relationship paths and in the role lists. Apply
// changes them to the ids of the server before it sends them.
func TestConformance_CanonicalExportAppliesOnItsServer(t *testing.T) {
	fk := newFakeKeycloak(t)
	service := newServiceForTest(t, fk.URL())
	resources, relationships := conformanceManifest(true)
	_, err := service.Apply(context.Background(), resources, relationships, manifest.ApplyOptions{})
	require.NoError(t, err)
	snapshot := fk.Snapshot()

	// The canonical export of the server: names in the references.
	fetched, err := service.Fetch(context.Background(), manifest.FetchQuery{
		Realm:                "demo",
		Resources:            "realm,user,client,group,role,clientscope,identityprovider,organization,component,authenticationflow",
		IncludeRelationships: true,
		FullRepresentation:   true,
	})
	require.NoError(t, err)
	require.Empty(t, fetched.Failures)
	resources, relationships = manifest.NormalizeForApply(service.Spec(), fetched.Resources, fetched.Relationships)
	paths := make([]string, 0, len(relationships))
	for _, relationship := range relationships {
		paths = append(paths, relationship.Path)
	}
	for _, path := range []string{"demo/users/alice/groups/devs", "demo/users/alice/role-mappings/realm", "demo/users/alice/role-mappings/clients/app", "demo/organizations/acme/members"} {
		assert.Contains(t, paths, path, "the canonical export has names in the paths")
	}
	fk.ResetRequests()
	report, err := service.Apply(context.Background(), resources, relationships, manifest.ApplyOptions{ContinueOnError: true})
	require.NoError(t, err)
	assert.Empty(t, conformanceFailures(report))
	assert.Zero(t, report.Failed)
	assert.Zero(t, conformanceActions(report)["created"]+conformanceActions(report)["warning"], "%v", conformanceActions(report))
	assert.Equal(t, snapshot, fk.Snapshot(), "the import of an export must not change its server")
	for _, write := range fk.Writes() {
		for _, name := range []string{"/users/alice", "/groups/devs", "/clients/app", "/organizations/acme"} {
			assert.NotContains(t, write, name, "a name in an id position")
		}
	}
}

// TestConformance_RawExportHasAnApplyOrder (ADR 0003): a raw export has the
// protocol mapper two times, embedded in its client and as its own resource
// that points to the client. That is not a cycle.
func TestConformance_RawExportHasAnApplyOrder(t *testing.T) {
	fk := newFakeKeycloak(t)
	fk.Seed("POST", "/admin/realms", map[string]interface{}{"realm": "demo"})
	service := newServiceForTest(t, fk.URL())

	mapper := func() map[string]interface{} {
		return map[string]interface{}{"id": conformanceID(13), "name": "department", "protocol": "openid-connect", "protocolMapper": "oidc-usermodel-attribute-mapper"}
	}
	standalone := mapper()
	standalone["clientUuid"] = conformanceID(2)
	report, err := service.Apply(context.Background(), []manifest.Resource{
		{Type: "protocolmapper", Realm: "demo", ParentType: "client", Data: standalone},
		{Type: "client", Realm: "demo", Data: map[string]interface{}{"id": conformanceID(2), "clientId": "app", "protocolMappers": []interface{}{mapper()}}},
	}, nil, manifest.ApplyOptions{ContinueOnError: true})
	require.NoError(t, err, "the raw export must have an apply order")
	assert.Empty(t, conformanceFailures(report))
	clients := fk.Objects("/admin/realms/demo/clients")
	require.Len(t, clients, 1)
}

// TestConformance_CompareIgnoresBuiltInsOnBothSides (ADR 0003): compare of
// an export with the state it came from is a match, also when the export has
// built-in objects, and a second normalization changes nothing.
func TestConformance_CompareIgnoresBuiltInsOnBothSides(t *testing.T) {
	state := func() ([]manifest.Resource, []manifest.RelationshipOperation) {
		resources := []manifest.Resource{
			{Type: "authenticationflow", Realm: "demo", Data: map[string]interface{}{"id": conformanceID(1), "alias": "browser", "builtIn": true}},
			{Type: "client", Realm: "demo", Data: map[string]interface{}{"id": conformanceID(2), "clientId": "app"}},
			{Type: "user", Realm: "demo", Data: map[string]interface{}{"id": conformanceID(3), "username": "alice"}},
		}
		relationship, err := manifest.NewRelationshipOperation("{realm}/users/{user-id}/role-mappings/clients/{client-id}", "POST",
			map[string]string{"realm": "demo", "user-id": conformanceID(3), "client-id": conformanceID(2)},
			[]interface{}{map[string]interface{}{"id": conformanceID(4), "name": "reader", "clientRole": true, "containerId": conformanceID(2)}})
		require.NoError(t, err)
		relationship.Kind = "user-client-role-mapping"
		return resources, []manifest.RelationshipOperation{relationship}
	}

	// The export is the normalized state, as fetch writes it.
	stateResources, stateRelationships := state()
	exportedResources, exportedRelationships := manifest.NormalizeRoundTrip(bundledSpec(t), stateResources, stateRelationships)
	actualResources, actualRelationships := state()
	report := manifest.CompareRoundTrip(bundledSpec(t), exportedResources, exportedRelationships, actualResources, actualRelationships)
	assert.True(t, report.Match, "missing %v, unexpected %v, missing relationships %v, unexpected relationships %v",
		report.MissingResources, report.UnexpectedResources, report.MissingRelationships, report.UnexpectedRelationships)

	againResources, againRelationships := manifest.NormalizeRoundTrip(bundledSpec(t), exportedResources, exportedRelationships)
	assert.Equal(t, exportedResources, againResources)
	require.Len(t, againRelationships, 1)
	assert.JSONEq(t, string(exportedRelationships[0].Data), string(againRelationships[0].Data), "the second normalization must keep the client of the role")
	assert.Contains(t, string(againRelationships[0].Data), `"client":"app"`)
}

// TestConformance_UpdateKeepsWriteOnlySecret (ADR 0003): an export has no
// client secret of an identity provider. The update of the provider from the
// export must not remove the secret on the server.
func TestConformance_UpdateKeepsWriteOnlySecret(t *testing.T) {
	fk := newFakeKeycloak(t)
	fk.Seed("POST", "/admin/realms", map[string]interface{}{"realm": "demo"})
	fk.Seed("POST", "/admin/realms/demo/identity-provider/instances", map[string]interface{}{
		"alias": "corp", "providerId": "oidc", "config": map[string]interface{}{"clientId": "kc", "clientSecret": "s3cret"},
	})
	service := newServiceForTest(t, fk.URL())

	report, err := service.Apply(context.Background(), []manifest.Resource{{
		Type: "identityprovider", Realm: "demo",
		Data: map[string]interface{}{"alias": "corp", "providerId": "oidc", "displayName": "Corp", "config": map[string]interface{}{"clientId": "kc"}},
	}}, nil, manifest.ApplyOptions{})
	require.NoError(t, err)
	require.Equal(t, 1, conformanceActions(report)["updated"])

	provider := fk.Objects("/admin/realms/demo/identity-provider/instances")[0]
	assert.Equal(t, "Corp", provider["displayName"], "the update is on the server")
	assert.Equal(t, "s3cret", provider["config"].(map[string]interface{})["clientSecret"], "the secret must stay")
	for _, request := range fk.Requests() {
		if request.Method != "PUT" {
			continue
		}
		var body struct {
			Config map[string]interface{} `json:"config"`
		}
		require.NoError(t, json.Unmarshal([]byte(request.Body), &body))
		assert.Equal(t, fakeSecretMask, body.Config["clientSecret"], "the update sends the masked value of the server")
		assert.False(t, strings.Contains(request.Body, "s3cret"))
	}
}
