package manifest_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// applyOwnExport makes the canonical export of the realm demo (the types, with
// relationships, depth 2), writes it to a file, loads the file and applies it
// on the same server. It returns the report of the apply.
func applyOwnExport(t *testing.T, fk *fakeKeycloak, service manifest.Service, types string) manifest.ApplyReport {
	t.Helper()
	ctx := context.Background()
	fetched, err := service.Fetch(ctx, manifest.FetchQuery{Realm: "demo", Resources: types, IncludeRelationships: true, Depth: 2})
	require.NoError(t, err)
	require.Empty(t, fetched.Failures)
	resources, relationships := manifest.NormalizeForApply(bundledSpec(t), fetched.Resources, fetched.Relationships, fetched.RealmIDs...)
	data, err := json.Marshal(map[string]interface{}{"resources": resources, "relationships": relationships})
	require.NoError(t, err)
	file := filepath.Join(t.TempDir(), "export.json")
	require.NoError(t, os.WriteFile(file, data, 0o600))
	loaded, err := manifest.LoadPaths(bundledSpec(t), []string{file})
	require.NoError(t, err)

	fk.ResetRequests()
	report, err := service.Apply(ctx, loaded.Resources, loaded.Relationships, manifest.ApplyOptions{ContinueOnError: true})
	require.NoError(t, err)
	require.Empty(t, conformanceFailures(report))
	return report
}

// TestConformance_ExportWithEmbeddedMappersIsUnchanged (ADR 0003, live defect
// A): a client scope has its protocol mappers embedded, in an order that is
// not the order of their names. The export applied on its server is
// "unchanged": the mappers are a set.
func TestConformance_ExportWithEmbeddedMappersIsUnchanged(t *testing.T) {
	fk := newFakeKeycloak(t)
	gapRealm(t, fk)
	mapper := func(id, name string) map[string]interface{} {
		return map[string]interface{}{
			"id": conformanceID(len(id)), "name": name, "protocol": "openid-connect", "protocolMapper": "oidc-usermodel-attribute-mapper",
			"consentRequired": false, "config": map[string]interface{}{"user.attribute": name, "claim.name": name},
		}
	}
	status, _ := fk.Seed("POST", "/admin/realms/demo/client-scopes", map[string]interface{}{
		"name": "profile", "protocol": "openid-connect", "protocolMappers": []interface{}{mapper("a", "username"), mapper("bb", "email"), mapper("ccc", "locale")},
	})
	require.Equal(t, 201, status)
	service := newServiceForTest(t, fk.URL())

	report := applyOwnExport(t, fk, service, "clientscope")
	assert.Zero(t, conformanceActions(report)["updated"]+conformanceActions(report)["warning"]+conformanceActions(report)["created"], "%v", report.Results)
	assert.Empty(t, fk.Writes())
}

// TestConformance_ExportWithClientRoleCompositeHasNoWarning (ADR 0003, live
// defect C): a client role has an other role of its client as a composite.
// The export keeps the client of the composite role, so the apply finds the
// role: no warning and no write.
func TestConformance_ExportWithClientRoleCompositeHasNoWarning(t *testing.T) {
	fk := newFakeKeycloak(t)
	gapRealm(t, fk)
	base := "/admin/realms/demo"
	_, app := fk.Seed("POST", base+"/clients", map[string]interface{}{"clientId": "app"})
	fk.Seed("POST", base+"/clients/"+app+"/roles", map[string]interface{}{"name": "viewer"})
	fk.Seed("POST", base+"/clients/"+app+"/roles", map[string]interface{}{"name": "reader"})
	status, _ := fk.Seed("POST", base+"/clients/"+app+"/roles/viewer/composites", []interface{}{fk.Objects(base + "/clients/" + app + "/roles")[1]})
	require.Less(t, status, 300)
	service := newServiceForTest(t, fk.URL())

	report := applyOwnExport(t, fk, service, "client,role")
	for _, result := range report.Results {
		assert.Empty(t, result.Warning, "%s %s", result.Resource, result.Name)
	}
	assert.Zero(t, conformanceActions(report)["updated"]+conformanceActions(report)["created"], "%v", report.Results)
	assert.Empty(t, fk.Writes())
}

// TestConformance_ServerOnlyDefaultAttributeIsUnchanged (ADR 0003, live defect
// B): the server adds attributes with a default ("0", "false") to a realm.
// An update does not remove them. A manifest without them is satisfied.
func TestConformance_ServerOnlyDefaultAttributeIsUnchanged(t *testing.T) {
	fk := newFakeKeycloak(t)
	status, _ := fk.Seed("POST", "/admin/realms", map[string]interface{}{"realm": "demo", "attributes": map[string]interface{}{
		"frontendUrl": "https://kc.test", "scimApiEnabled": "false", "clientSessionIdleTimeout": "0", "clientOfflineSessionMaxLifespan": "0",
	}})
	require.Equal(t, 201, status)
	service := newServiceForTest(t, fk.URL())
	realm := func(attributes map[string]interface{}) []manifest.Resource {
		return []manifest.Resource{{Type: "realm", Realm: "demo", Data: map[string]interface{}{"realm": "demo", "attributes": attributes}}}
	}

	report, err := service.Apply(context.Background(), realm(map[string]interface{}{"frontendUrl": "https://kc.test"}), nil, manifest.ApplyOptions{})
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"unchanged": 1}, conformanceActions(report))
	assert.Empty(t, fk.Writes())

	// An attribute of the manifest with an other value is a difference.
	report, err = service.Apply(context.Background(), realm(map[string]interface{}{"frontendUrl": "https://other.test"}), nil, manifest.ApplyOptions{})
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"updated": 1}, conformanceActions(report))
}

// TestConformance_PartialNestedMapConverges (ADR 0002, live defect of
// TestLive_PartialNestedMapConverges): the server keeps its own keys in the
// attributes of a realm (cibaBackchannelTokenDeliveryMode=poll), also after
// an update. A manifest with a part of the map is satisfied: the registry
// names the field as merged. A map with no such rule is compared as a whole.
func TestConformance_PartialNestedMapConverges(t *testing.T) {
	fk := newFakeKeycloak(t)
	fk.serverDefaults = true
	service := newServiceForTest(t, fk.URL())
	apply := func(resources ...manifest.Resource) manifest.ApplyReport {
		t.Helper()
		fk.ResetRequests()
		report, err := service.Apply(context.Background(), resources, nil, manifest.ApplyOptions{})
		require.NoError(t, err)
		require.Empty(t, conformanceFailures(report))
		return report
	}
	realm := func(frontendURL string) manifest.Resource {
		return manifest.Resource{Type: "realm", Realm: "demo", Data: map[string]interface{}{"realm": "demo", "enabled": true, "attributes": map[string]interface{}{"frontendUrl": frontendURL}}}
	}
	apply(realm("https://kc.test"))
	for run := 2; run <= 3; run++ {
		assert.Equal(t, map[string]int{"unchanged": 1}, conformanceActions(apply(realm("https://kc.test"))), "run %d", run)
		assert.Empty(t, fk.Writes(), "run %d", run)
	}
	attributes, _ := fk.Objects("/admin/realms")[0]["attributes"].(map[string]interface{})
	assert.Equal(t, "poll", attributes["cibaBackchannelTokenDeliveryMode"], "the server keeps its key")
	assert.Equal(t, map[string]int{"updated": 1}, conformanceActions(apply(realm("https://other.test"))), "a key of the manifest with an other value")

	// No rule for the attributes of a group: a key that only the server has is a difference.
	fk.Seed("POST", "/admin/realms/demo/groups", map[string]interface{}{"name": "devs", "attributes": map[string]interface{}{"a": []interface{}{"1"}, "b": []interface{}{"2"}}})
	group := manifest.Resource{Type: "group", Realm: "demo", Data: map[string]interface{}{"name": "devs", "attributes": map[string]interface{}{"a": []interface{}{"1"}}}}
	assert.Equal(t, map[string]int{"updated": 1}, conformanceActions(apply(group)))
}

// TestConformance_ExportHasFixedOrderForSets (ADR 0003, live defect of
// TestLive_ExportMatchesItsRealm): the server gives a set field in a changing
// order. Two canonical exports of the same state are equal.
func TestConformance_ExportHasFixedOrderForSets(t *testing.T) {
	state := func(scopes, mapperTypes []interface{}) []manifest.Resource {
		return []manifest.Resource{
			{Type: "client", Realm: "demo", Data: map[string]interface{}{"id": conformanceID(1), "clientId": "app", "defaultClientScopes": scopes}},
			{Type: "component", Realm: "demo", Data: map[string]interface{}{"id": conformanceID(2), "name": "policy", "config": map[string]interface{}{"allowed-protocol-mapper-types": mapperTypes}}},
			// The order of an other list of strings stays.
			{Type: "realm", Realm: "demo", Data: map[string]interface{}{"realm": "demo", "webAuthnPolicySignatureAlgorithms": []interface{}{"RS256", "ES256"}}},
		}
	}
	first, _ := manifest.NormalizeForApply(bundledSpec(t), state([]interface{}{"web-origins", "acr", "roles"}, []interface{}{"saml-role-list-mapper", "oidc-full-name-mapper"}), nil)
	second, _ := manifest.NormalizeForApply(bundledSpec(t), state([]interface{}{"roles", "web-origins", "acr"}, []interface{}{"oidc-full-name-mapper", "saml-role-list-mapper"}), nil)
	assert.Equal(t, first, second)
	for _, resource := range first {
		if resource.Type == "realm" {
			assert.Equal(t, []interface{}{"RS256", "ES256"}, resource.Data["webAuthnPolicySignatureAlgorithms"])
		}
	}

	// End to end: the fake gives its set fields in an other order on the second fetch.
	fk := newFakeKeycloak(t)
	gapRealm(t, fk)
	fk.Seed("POST", "/admin/realms/demo/clients", map[string]interface{}{
		"clientId": "app", "defaultClientScopes": []interface{}{"web-origins", "acr", "roles"}, "redirectUris": []interface{}{"https://b.test/*", "https://a.test/*"},
	})
	fk.Seed("POST", "/admin/realms/demo/components", map[string]interface{}{
		"name": "policy", "providerId": "allowed-protocol-mappers", "config": map[string]interface{}{"allowed-protocol-mapper-types": []interface{}{"saml-role-list-mapper", "oidc-full-name-mapper"}},
	})
	service := newServiceForTest(t, fk.URL())
	export := func() []manifest.Resource {
		fetched, err := service.Fetch(context.Background(), manifest.FetchQuery{Realm: "demo", Resources: "client,component"})
		require.NoError(t, err)
		require.Empty(t, fetched.Failures)
		resources, _ := manifest.NormalizeForApply(service.Spec(), fetched.Resources, fetched.Relationships, fetched.RealmIDs...)
		return resources
	}
	firstExport := export()
	fk.reorderLists = true
	require.Len(t, firstExport, 2)
	assert.Equal(t, firstExport, export())
}
