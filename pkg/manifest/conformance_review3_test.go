package manifest_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// TestConformance_ListOrderChangeIsAnUpdate (ADR 0002): a manifest that
// changes only the order of a list is not "unchanged". The update is sent,
// and the next apply of the same manifest sends nothing.
func TestConformance_ListOrderChangeIsAnUpdate(t *testing.T) {
	fk := newFakeKeycloak(t)
	service := newServiceForTest(t, fk.URL())
	manifestWith := func(algorithms, domains []interface{}) []manifest.Resource {
		return []manifest.Resource{
			{Type: "realm", Realm: "demo", Data: map[string]interface{}{"realm": "demo", "webAuthnPolicySignatureAlgorithms": algorithms}},
			{Type: "organization", Realm: "demo", Data: map[string]interface{}{"name": "acme", "alias": "acme", "domains": domains}},
		}
	}
	domain := func(name string) interface{} { return map[string]interface{}{"name": name} }
	apply := func(algorithms, domains []interface{}) map[string]int {
		t.Helper()
		fk.ResetRequests()
		report, err := service.Apply(context.Background(), manifestWith(algorithms, domains), nil, manifest.ApplyOptions{ContinueOnError: true})
		require.NoError(t, err)
		require.Empty(t, conformanceFailures(report))
		return conformanceActions(report)
	}
	apply([]interface{}{"ES256", "RS256"}, []interface{}{domain("a.test"), domain("b.test")})

	// The domains of an organization are a set (a field rule of the registry):
	// their order is not a change.
	actions := apply([]interface{}{"RS256", "ES256"}, []interface{}{domain("b.test"), domain("a.test")})
	assert.Equal(t, map[string]int{"updated": 1, "unchanged": 1}, actions)
	assert.Equal(t, []interface{}{"RS256", "ES256"}, fk.Objects("/admin/realms")[0]["webAuthnPolicySignatureAlgorithms"])
	assert.Equal(t, []string{"PUT /admin/realms/demo"}, fk.Writes())

	actions = apply([]interface{}{"RS256", "ES256"}, []interface{}{domain("b.test"), domain("a.test")})
	assert.Equal(t, map[string]int{"unchanged": 2}, actions)
	assert.Empty(t, fk.Writes())

	// An other member of the set is a change.
	actions = apply([]interface{}{"RS256", "ES256"}, []interface{}{domain("b.test"), domain("c.test")})
	assert.Equal(t, map[string]int{"updated": 1, "unchanged": 1}, actions)
}

// TestConformance_LargeIntegerIsUnchanged (ADR 0002): a manifest integer of
// 1,000,000 or more is equal to the same number in the answer of the server.
func TestConformance_LargeIntegerIsUnchanged(t *testing.T) {
	fk := newFakeKeycloak(t)
	service := newServiceForTest(t, fk.URL())
	realm := func() []manifest.Resource {
		return []manifest.Resource{{Type: "realm", Realm: "demo", Data: map[string]interface{}{"realm": "demo", "ssoSessionMaxLifespan": 5184000}}}
	}
	_, err := service.Apply(context.Background(), realm(), nil, manifest.ApplyOptions{})
	require.NoError(t, err)

	fk.ResetRequests()
	report, err := service.Apply(context.Background(), realm(), nil, manifest.ApplyOptions{})
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"unchanged": 1}, conformanceActions(report))
	assert.Empty(t, fk.Writes())

	// Compare has the same rule.
	actual := []manifest.Resource{{Type: "realm", Realm: "demo", Data: map[string]interface{}{"realm": "demo", "ssoSessionMaxLifespan": float64(5184000)}}}
	assert.True(t, manifest.CompareRoundTrip(service.Spec(), realm(), nil, actual, nil).Match)
}

// TestConformance_CompareStopsAtManifestDepth (ADR 0003): the canonical
// export of a fetch with depth 2 compares as a match with its server. The
// groups below depth 2 are not in the export and are not a difference.
func TestConformance_CompareStopsAtManifestDepth(t *testing.T) {
	ctx := context.Background()
	fk := newFakeKeycloak(t)
	gapRealm(t, fk)
	create := func(path, name string) string {
		t.Helper()
		status, _ := fk.Seed("POST", path, map[string]interface{}{"name": name})
		require.Equal(t, 201, status, "%s %s", path, name)
		objects := fk.Objects(path)
		return objects[len(objects)-1]["id"].(string)
	}
	groups := "/admin/realms/demo/organizations/" + create("/admin/realms/demo/organizations", "acme") + "/groups"
	staff := create(groups, "staff")
	create(groups+"/"+staff+"/children", "a")
	deep := create(groups+"/"+staff+"/children", "b")
	create(groups+"/"+deep+"/children", "below-depth-2")
	create(groups+"/"+deep+"/children", "below-depth-2-too")

	service := newServiceForTest(t, fk.URL())
	fetched, err := service.Fetch(ctx, manifest.FetchQuery{Realm: "demo", Resources: "organization", Depth: 2, FullRepresentation: true})
	require.NoError(t, err)
	require.Empty(t, fetched.Failures)
	resources, relationships := manifest.NormalizeForApply(service.Spec(), fetched.Resources, fetched.Relationships)
	var names []string
	for _, resource := range resources {
		names = append(names, bundledSpec(t).NameOf(resource))
	}
	require.Subset(t, names, []string{"acme", "staff", "a", "b"})
	require.NotContains(t, names, "below-depth-2")

	comparison, err := service.Compare(ctx, "demo", resources, relationships)
	require.NoError(t, err)
	assert.True(t, comparison.Match, "missing %v, mismatched %v, unexpected %v, missing relationships %v, unexpected relationships %v",
		comparison.MissingResources, comparison.MismatchedResources, comparison.UnexpectedResources, comparison.MissingRelationships, comparison.UnexpectedRelationships)
}

// TestConformance_TypeWithoutListIsReported (ADR 0004): a type for which the
// spec has only an item GET (no operation lists its objects) is reported with
// ErrNotListable. Fetch sends no request with an empty path parameter.
func TestConformance_TypeWithoutListIsReported(t *testing.T) {
	fk := newFakeKeycloak(t)
	gapRealm(t, fk)
	service := newServiceForTest(t, fk.URL())
	for _, resourceType := range []string{"authenticatorconfig", "authenticatorconfiginfo", "certificate"} {
		fk.ResetRequests()
		fetched, err := service.Fetch(context.Background(), manifest.FetchQuery{Realm: "demo", Resources: resourceType})
		require.NoError(t, err)
		require.Len(t, fetched.Failures, 1, resourceType)
		assert.ErrorIs(t, fetched.Failures[0].Err, manifest.ErrNotListable, resourceType)
		assert.Empty(t, fk.Requests(), resourceType)
	}
}

// TestConformance_SubsetExportHasNoRealmID (ADR 0003): the canonical export of
// a subset without the realm (only the components) has no id of its server.
// A top-level component holds the id of the realm in parentId: the export
// removes it, the realm is the default parent.
func TestConformance_SubsetExportHasNoRealmID(t *testing.T) {
	ctx := context.Background()
	fk := newFakeKeycloak(t)
	service := newServiceForTest(t, fk.URL())
	seedResources, seedRelationships := conformanceManifest(false)
	_, err := service.Apply(ctx, seedResources, seedRelationships, manifest.ApplyOptions{})
	require.NoError(t, err)
	realmID, _ := fk.Objects("/admin/realms")[0]["id"].(string)
	require.NotEmpty(t, realmID)

	fetched, err := service.Fetch(ctx, manifest.FetchQuery{Realm: "demo", Resources: "component"})
	require.NoError(t, err)
	require.Empty(t, fetched.Failures)
	resources, _ := manifest.NormalizeForApply(service.Spec(), fetched.Resources, fetched.Relationships, fetched.RealmIDs...)
	require.Len(t, resources, 2)
	for _, resource := range resources {
		switch bundledSpec(t).NameOf(resource) {
		case "ldap":
			assert.NotContains(t, resource.Data, "parentId", "the realm is the default parent")
		case "email":
			assert.Equal(t, "ldap", resource.Data["parentId"])
		}
	}
	data, err := json.Marshal(resources)
	require.NoError(t, err)
	assert.NotContains(t, string(data), realmID)
}

// TestConformance_UnknownBodyFieldGivesWarning (ADR 0004): a manifest field
// that the request schema does not have is not sent, and the report says so.
// A server-managed field (the id) gives no warning.
func TestConformance_UnknownBodyFieldGivesWarning(t *testing.T) {
	fk := newFakeKeycloak(t)
	gapRealm(t, fk)
	service := newServiceForTest(t, fk.URL())
	for _, action := range []string{"created", "unchanged"} {
		client := []manifest.Resource{{Type: "client", Realm: "demo", Data: map[string]interface{}{"id": conformanceID(1), "clientId": "app", "enabeld": true}}}
		report, err := service.Apply(context.Background(), client, nil, manifest.ApplyOptions{ContinueOnError: true})
		require.NoError(t, err)
		assert.Equal(t, map[string]int{action: 1, "warning": 1}, conformanceActions(report))
		for _, result := range report.Results {
			if result.Action == "warning" {
				assert.Contains(t, result.Warning, `"enabeld"`)
				assert.Equal(t, "app", result.Name)
			}
		}
	}
}

// TestConformance_DeleteKeepsRelationshipOfNestedObjectOfSameName (ADR 0002):
// a delete run removes the realm role "viewer". A relationship of the client
// role "viewer", which stays, does not go with it: it is deleted.
func TestConformance_DeleteKeepsRelationshipOfNestedObjectOfSameName(t *testing.T) {
	fk := newFakeKeycloak(t)
	gapRealm(t, fk)
	base := "/admin/realms/demo"
	_, app := fk.Seed("POST", base+"/clients", map[string]interface{}{"clientId": "app"})
	fk.Seed("POST", base+"/clients/"+app+"/roles", map[string]interface{}{"name": "viewer"})
	fk.Seed("POST", base+"/roles", map[string]interface{}{"name": "viewer"})
	fk.Seed("POST", base+"/roles", map[string]interface{}{"name": "auditor"})
	composites := base + "/clients/" + app + "/roles/viewer/composites"
	status, _ := fk.Seed("POST", composites, []interface{}{fk.Objects(base + "/roles")[1]})
	require.Less(t, status, 300)
	service := newServiceForTest(t, fk.URL())

	composite, err := manifest.NewRelationshipOperation("{realm}/clients/{client-uuid}/roles/{role-name}/composites", "POST",
		map[string]string{"realm": "demo", "client-uuid": "app", "role-name": "viewer"}, []interface{}{map[string]interface{}{"name": "auditor"}})
	require.NoError(t, err)
	composite.Kind = "client-role-composite"
	report, err := service.Apply(context.Background(),
		[]manifest.Resource{{Type: "role", Realm: "demo", Data: map[string]interface{}{"name": "viewer"}}},
		[]manifest.RelationshipOperation{composite}, manifest.ApplyOptions{Delete: true, ContinueOnError: true})
	require.NoError(t, err)
	assert.Empty(t, conformanceFailures(report))
	assert.Equal(t, map[string]int{"deleted": 2}, conformanceActions(report), "%v", report.Results)
	assert.Contains(t, fk.Writes(), "DELETE "+composites)
	assert.Len(t, fk.Objects(base+"/clients/"+app+"/roles"), 1, "the client role stays")
}

// TestConformance_DeleteSkipsRelationshipOfDeletedMember (ADR 0002): a delete
// run removes the group "devs". The membership of a user in that group goes
// with the group: the run sends no request for it.
func TestConformance_DeleteSkipsRelationshipOfDeletedMember(t *testing.T) {
	fk := newFakeKeycloak(t)
	service := newServiceForTest(t, fk.URL())
	resources, relationships := conformanceManifest(false)
	_, err := service.Apply(context.Background(), resources, relationships, manifest.ApplyOptions{})
	require.NoError(t, err)

	fk.ResetRequests()
	_, relationships = conformanceManifest(false) // the apply wrote ids in its manifest
	report, err := service.Apply(context.Background(),
		[]manifest.Resource{{Type: "group", Realm: "demo", Data: map[string]interface{}{"name": "devs"}}},
		relationships[:1], manifest.ApplyOptions{Delete: true, ContinueOnError: true})
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"deleted": 1, "skipped": 1}, conformanceActions(report), "%v", report.Results)
	assert.Len(t, fk.Writes(), 1)
}

// TestConformance_ServerDefaultInNestedObjectIsUnchanged (ADR 0002): the
// server adds a default to a nested object (verified: false in the domain of
// an organization). The manifest without it is satisfied: no update.
func TestConformance_ServerDefaultInNestedObjectIsUnchanged(t *testing.T) {
	fk := newFakeKeycloak(t)
	gapRealm(t, fk)
	status, _ := fk.Seed("POST", "/admin/realms/demo/organizations", map[string]interface{}{
		"name": "acme", "alias": "acme", "enabled": true, "description": "",
		"domains": []interface{}{map[string]interface{}{"name": "acme.test", "verified": false}},
	})
	require.Equal(t, 201, status)
	service := newServiceForTest(t, fk.URL())
	organization := func(domain map[string]interface{}) []manifest.Resource {
		return []manifest.Resource{{Type: "organization", Realm: "demo", Data: map[string]interface{}{
			"name": "acme", "alias": "acme", "enabled": true, "description": "", "domains": []interface{}{domain},
		}}}
	}

	fk.ResetRequests()
	report, err := service.Apply(context.Background(), organization(map[string]interface{}{"name": "acme.test"}), nil, manifest.ApplyOptions{})
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"unchanged": 1}, conformanceActions(report))
	assert.Empty(t, fk.Writes())

	// A value that is not the default is a change.
	report, err = service.Apply(context.Background(), organization(map[string]interface{}{"name": "acme.test", "verified": true}), nil, manifest.ApplyOptions{})
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"updated": 1}, conformanceActions(report))
}
