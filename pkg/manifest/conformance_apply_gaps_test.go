package manifest_test

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// gapRealm makes the realm "demo" on the fake.
func gapRealm(t *testing.T, fk *fakeKeycloak) {
	t.Helper()
	status, _ := fk.Seed("POST", "/admin/realms", map[string]interface{}{"realm": "demo", "enabled": true})
	require.Equal(t, 201, status)
}

// TestConformance_UndeclaredBodyFieldIsNotSent: a manifest field that the
// request schema of the operation does not have (the id of an identity
// provider) is not in the create body and not in the update body.
func TestConformance_UndeclaredBodyFieldIsNotSent(t *testing.T) {
	fk := newFakeKeycloak(t)
	gapRealm(t, fk)
	service := newServiceForTest(t, fk.URL())
	provider := func() []manifest.Resource {
		return []manifest.Resource{{Type: "identityprovider", Realm: "demo", Data: map[string]interface{}{
			"id": conformanceID(1), "alias": "corp", "providerId": "oidc", "enabled": true,
		}}}
	}
	for run, action := range []string{"created", "updated"} {
		provider := provider()
		if run == 1 {
			provider[0].Data["enabled"] = false // a change, so that run 2 sends the update
		}
		report, err := service.Apply(context.Background(), provider, nil, manifest.ApplyOptions{ContinueOnError: true})
		require.NoError(t, err)
		assert.Empty(t, conformanceFailures(report), "run %d", run+1)
		require.Len(t, report.Results, 1)
		assert.Equal(t, action, report.Results[0].Action, "run %d", run+1)
	}
	assert.Equal(t, false, fk.Objects("/admin/realms/demo/identity-provider/instances")[0]["enabled"])
}

// TestConformance_ReadOnlyTypeIsSkipped: a type for which the spec has no
// create and no update operation is reported as skipped, with no request.
func TestConformance_ReadOnlyTypeIsSkipped(t *testing.T) {
	fk := newFakeKeycloak(t)
	gapRealm(t, fk)
	service := newServiceForTest(t, fk.URL())
	contracts, err := service.Spec().ResourceContracts()
	require.NoError(t, err)
	var readOnly []manifest.Resource
	for _, resourceType := range slices.Sorted(maps.Keys(contracts)) {
		operations := contracts[resourceType].AllOperations
		if len(operations[http.MethodPost]) == 0 && len(operations[http.MethodPut]) == 0 && len(operations[http.MethodGet]) > 0 {
			readOnly = append(readOnly, manifest.Resource{Type: resourceType, Realm: "demo", Data: map[string]interface{}{"name": "view-1"}})
		}
	}
	require.NotEmpty(t, readOnly, "the bundled spec has read-only types")

	report, err := service.Apply(context.Background(), readOnly, nil, manifest.ApplyOptions{ContinueOnError: true})
	require.NoError(t, err)
	assert.Zero(t, report.Failed)
	assert.Equal(t, map[string]int{"skipped": len(readOnly)}, conformanceActions(report))
	assert.Empty(t, fk.Requests(), "a read-only type needs no request")
}

// TestConformance_SatisfiedManifestSendsNoWrite: an object that the server
// already has with the values of the manifest is "unchanged" and gets no PUT;
// a relationship that is already there gets no write.
func TestConformance_SatisfiedManifestSendsNoWrite(t *testing.T) {
	fk := newFakeKeycloak(t)
	service := newServiceForTest(t, fk.URL())
	options := manifest.ApplyOptions{ContinueOnError: true}
	resources, relationships := conformanceManifest(false)
	first, err := service.Apply(context.Background(), resources, relationships, options)
	require.NoError(t, err)
	require.Empty(t, conformanceFailures(first))

	fk.ResetRequests()
	resources, relationships = conformanceManifest(false)
	second, err := service.Apply(context.Background(), resources, relationships, options)
	require.NoError(t, err)
	assert.Empty(t, conformanceFailures(second))
	// The identity provider carries a secret that the server shows as a mask:
	// the apply cannot know that it is the same, so this one update is sent.
	assert.Equal(t, []string{"PUT /admin/realms/demo/identity-provider/instances/corp"}, fk.Writes())
	actions := conformanceActions(second)
	assert.Equal(t, 1, actions["updated"], "%v", actions)
	assert.Equal(t, len(resources)-1+len(relationships), actions["unchanged"], "%v", actions)
}

// TestConformance_DeleteRunWithRealm: a delete run of a manifest with its
// realm sends one request, the delete of the realm. The objects and the
// relationships of the realm are skipped: they go with the realm.
func TestConformance_DeleteRunWithRealm(t *testing.T) {
	fk := newFakeKeycloak(t)
	service := newServiceForTest(t, fk.URL())
	resources, relationships := conformanceManifest(false)
	applied, err := service.Apply(context.Background(), resources, relationships, manifest.ApplyOptions{ContinueOnError: true})
	require.NoError(t, err)
	require.Zero(t, applied.Failed)

	options := manifest.ApplyOptions{Delete: true, ContinueOnError: true}
	for run, action := range []string{"deleted", "not-found"} {
		fk.ResetRequests()
		resources, relationships = conformanceManifest(false)
		report, err := service.Apply(context.Background(), resources, relationships, options)
		require.NoError(t, err)
		assert.Zero(t, report.Failed, "run %d: %v", run+1, conformanceFailures(report))
		assert.Equal(t, map[string]int{action: 1, "skipped": len(resources) - 1 + len(relationships)}, conformanceActions(report), "run %d", run+1)
		assert.Equal(t, "realm", report.Results[len(report.Results)-1].Resource, "the realm is the last result")
		if run == 0 {
			assert.Equal(t, []string{"DELETE /admin/realms/demo"}, fk.Writes())
		} else {
			assert.Empty(t, fk.Writes())
		}
	}
	assert.Empty(t, fk.Objects("/admin/realms"))
}

// TestConformance_DeleteRunWithParents: a delete run sends no relationship
// add. A relationship of an object that the run deletes is skipped, and each
// child is deleted before its parent.
func TestConformance_DeleteRunWithParents(t *testing.T) {
	fk := newFakeKeycloak(t)
	service := newServiceForTest(t, fk.URL())
	resources, relationships := conformanceManifest(false)
	applied, err := service.Apply(context.Background(), resources, relationships, manifest.ApplyOptions{ContinueOnError: true})
	require.NoError(t, err)
	require.Zero(t, applied.Failed)

	fk.ResetRequests()
	resources, relationships = conformanceManifest(false)
	resources = resources[1:] // the realm stays
	report, err := service.Apply(context.Background(), resources, relationships, manifest.ApplyOptions{Delete: true, ContinueOnError: true})
	require.NoError(t, err)
	assert.Empty(t, conformanceFailures(report))
	for _, write := range fk.Writes() {
		assert.True(t, strings.HasPrefix(write, "DELETE "), "a delete run sends only deletes: %s", write)
		assert.NotContains(t, write, "/role-mappings/", "the relationship goes with its object")
		assert.NotContains(t, write, "/members", "the relationship goes with its object")
	}
	assert.Equal(t, map[string]int{"deleted": len(resources), "skipped": len(relationships)}, conformanceActions(report), "each child goes before its parent")
}

// TestConformance_DeleteRunWithoutParents: a relationship whose objects stay
// is deleted in a delete run; a second run reports not-found.
func TestConformance_DeleteRunWithoutParents(t *testing.T) {
	fk := newFakeKeycloak(t)
	service := newServiceForTest(t, fk.URL())
	resources, relationships := conformanceManifest(false)
	applied, err := service.Apply(context.Background(), resources, relationships, manifest.ApplyOptions{ContinueOnError: true})
	require.NoError(t, err)
	require.Zero(t, applied.Failed)
	userID, _ := fk.Objects("/admin/realms/demo/users")[0]["id"].(string)
	groupID, _ := fk.Objects("/admin/realms/demo/groups")[0]["id"].(string)
	require.Contains(t, fk.Snapshot(), `"admin/realms/demo/users/`+userID+"/groups\": [\n")

	membership := func() []manifest.RelationshipOperation {
		return []manifest.RelationshipOperation{{Kind: "user-group-membership", Path: "demo/users/alice/groups/devs"}}
	}
	options := manifest.ApplyOptions{Delete: true, ContinueOnError: true}
	fk.ResetRequests()
	first, err := service.Apply(context.Background(), nil, membership(), options)
	require.NoError(t, err)
	assert.Empty(t, conformanceFailures(first))
	assert.Equal(t, []string{"DELETE /admin/realms/demo/users/" + userID + "/groups/" + groupID}, fk.Writes())
	assert.Equal(t, 1, conformanceActions(first)["deleted"], "%v", first.Results)
	assert.NotContains(t, fk.Snapshot(), `"admin/realms/demo/users/`+userID+"/groups\": [\n")
	assert.Len(t, fk.Objects("/admin/realms/demo/users"), 1, "the user stays")

	second, err := service.Apply(context.Background(), nil, membership(), options)
	require.NoError(t, err)
	assert.Zero(t, second.Failed, "%v", conformanceFailures(second))
	assert.Equal(t, 1, conformanceActions(second)["not-found"], "%v", second.Results)
}

// gapComponent stores a component on the fake and returns its id.
func gapComponent(t *testing.T, fk *fakeKeycloak, fields map[string]interface{}) string {
	t.Helper()
	component := map[string]interface{}{"name": "username", "providerId": "user-attribute-ldap-mapper", "providerType": "org.keycloak.storage.ldap.mappers.LDAPStorageMapper"}
	maps.Copy(component, fields)
	status, id := fk.Seed("POST", "/admin/realms/demo/components", component)
	require.Equal(t, 201, status)
	return id
}

// TestConformance_SameNameObjectsAreNotMixed: two server objects have the
// same name. Each manifest object gets its own server object: an object that
// this apply has matched is not matched again.
func TestConformance_SameNameObjectsAreNotMixed(t *testing.T) {
	fk := newFakeKeycloak(t)
	gapRealm(t, fk)
	one := gapComponent(t, fk, map[string]interface{}{"subType": "one"})
	two := gapComponent(t, fk, map[string]interface{}{"subType": "two"})
	service := newServiceForTest(t, fk.URL())
	component := func(fields map[string]interface{}) manifest.Resource {
		data := map[string]interface{}{"name": "username", "providerId": "user-attribute-ldap-mapper", "providerType": "org.keycloak.storage.ldap.mappers.LDAPStorageMapper"}
		maps.Copy(data, fields)
		return manifest.Resource{Type: "component", Realm: "demo", Data: data}
	}
	report, err := service.Apply(context.Background(), []manifest.Resource{
		component(map[string]interface{}{"subType": "one"}),
		component(map[string]interface{}{"config": map[string]interface{}{"read.only": []interface{}{"true"}}}),
	}, nil, manifest.ApplyOptions{ContinueOnError: true})
	require.NoError(t, err)
	assert.Empty(t, conformanceFailures(report))
	assert.Zero(t, conformanceActions(report)["created"], "%v", conformanceActions(report))
	for _, object := range fk.Objects("/admin/realms/demo/components") {
		switch object["id"] {
		case one:
			assert.Nil(t, object["config"], "the first object belongs to the first manifest object")
		case two:
			assert.NotNil(t, object["config"], "the second manifest object updates the second server object")
		}
	}
}

// TestConformance_AmbiguousNameFails: two server objects agree equally with
// the manifest object. The apply does not select one: it reports "ambiguous"
// and sends no write, for an update and for a delete.
func TestConformance_AmbiguousNameFails(t *testing.T) {
	for _, deleteRun := range []bool{false, true} {
		t.Run(fmt.Sprintf("delete=%v", deleteRun), func(t *testing.T) {
			fk := newFakeKeycloak(t)
			gapRealm(t, fk)
			gapComponent(t, fk, nil)
			gapComponent(t, fk, nil)
			service := newServiceForTest(t, fk.URL())
			report, err := service.Apply(context.Background(), []manifest.Resource{{Type: "component", Realm: "demo", Data: map[string]interface{}{
				"name": "username", "providerId": "user-attribute-ldap-mapper", "providerType": "org.keycloak.storage.ldap.mappers.LDAPStorageMapper", "subType": "new",
			}}}, nil, manifest.ApplyOptions{ContinueOnError: true, Delete: deleteRun})
			require.NoError(t, err)
			require.Len(t, report.Results, 1)
			assert.Equal(t, "failed", report.Results[0].Action)
			assert.Contains(t, report.Results[0].Error, "ambiguous")
			assert.Equal(t, 1, report.Failed)
			assert.Empty(t, fk.Writes())
		})
	}
}

// TestConformance_NameLookupReadsCollectionOnce: the names of a relationship
// are resolved with one read of each collection for the full apply.
func TestConformance_NameLookupReadsCollectionOnce(t *testing.T) {
	fk := newFakeKeycloak(t)
	gapRealm(t, fk)
	for _, name := range []string{"alice", "bob", "carol"} {
		fk.Seed("POST", "/admin/realms/demo/users", map[string]interface{}{"username": name})
	}
	for _, name := range []string{"devs", "ops"} {
		fk.Seed("POST", "/admin/realms/demo/groups", map[string]interface{}{"name": name})
	}
	service := newServiceForTest(t, fk.URL())
	var memberships []manifest.RelationshipOperation
	for _, path := range []string{"alice/groups/devs", "bob/groups/ops", "carol/groups/devs"} {
		memberships = append(memberships, manifest.RelationshipOperation{Kind: "user-group-membership", Path: "demo/users/" + path})
	}
	report, err := service.Apply(context.Background(), nil, memberships, manifest.ApplyOptions{ContinueOnError: true})
	require.NoError(t, err)
	require.Empty(t, conformanceFailures(report))
	require.Equal(t, 3, conformanceActions(report)["applied"], "%v", report.Results)
	lookups := map[string]int{}
	for _, request := range fk.Requests() {
		if request.Method == http.MethodGet && (strings.HasSuffix(request.Path, "/demo/users") || strings.HasSuffix(request.Path, "/demo/groups")) && strings.Contains(request.Query, "first=0") {
			lookups[request.Path]++
		}
	}
	assert.Equal(t, map[string]int{"/admin/realms/demo/users": 1, "/admin/realms/demo/groups": 1}, lookups)
}

// TestConformance_AmbiguousRelationshipNameFails: a relationship names a
// group, and the manifest has two groups with that name. The relationship is
// not sent: it fails as ambiguous.
func TestConformance_AmbiguousRelationshipNameFails(t *testing.T) {
	fk := newFakeKeycloak(t)
	gapRealm(t, fk)
	service := newServiceForTest(t, fk.URL())
	resources := []manifest.Resource{
		{Type: "user", Realm: "demo", Data: map[string]interface{}{"username": "alice"}},
		{Type: "group", Realm: "demo", Data: map[string]interface{}{"name": "devs"}},
		{Type: "group", Realm: "demo", Data: map[string]interface{}{"name": "ops"}},
		{Type: "group", Realm: "demo", ParentType: "group", Data: map[string]interface{}{"name": "devs", "groupId": "ops"}},
	}
	relationships := []manifest.RelationshipOperation{
		{Kind: "user-group-membership", Path: "demo/users/alice/groups/devs"},
		{Kind: "user-group-membership", Path: "demo/users/alice/groups/ops"},
	}
	report, err := service.Apply(context.Background(), resources, relationships, manifest.ApplyOptions{ContinueOnError: true})
	require.NoError(t, err)
	failures := conformanceFailures(report)
	require.Len(t, failures, 1, "%v", failures)
	assert.Contains(t, failures[0], "ambiguous")
	assert.Contains(t, failures[0], "devs")
	userID, _ := fk.Objects("/admin/realms/demo/users")[0]["id"].(string)
	var opsID string
	for _, group := range fk.Objects("/admin/realms/demo/groups") {
		if group["name"] == "ops" {
			opsID, _ = group["id"].(string)
		}
	}
	var puts []string
	for _, write := range fk.Writes() {
		if strings.HasPrefix(write, "PUT ") {
			puts = append(puts, write)
		}
	}
	assert.Equal(t, []string{"PUT /admin/realms/demo/users/" + userID + "/groups/" + opsID}, puts, "only the relationship with a unique name is sent")
}

// TestConformance_CanonicalExportKeepsIDOfAmbiguousName: the canonical form
// writes a name in a relationship path only when the name is unique for its
// type in the realm. A group name is unique only below one parent.
func TestConformance_CanonicalExportKeepsIDOfAmbiguousName(t *testing.T) {
	top, child, ops, user := conformanceID(1), conformanceID(2), conformanceID(3), conformanceID(4)
	resources := []manifest.Resource{
		{Type: "user", Realm: "demo", Data: map[string]interface{}{"id": user, "username": "alice"}},
		{Type: "group", Realm: "demo", Data: map[string]interface{}{"id": top, "name": "devs"}},
		{Type: "group", Realm: "demo", Data: map[string]interface{}{"id": ops, "name": "ops"}},
		{Type: "group", Realm: "demo", ParentType: "group", Data: map[string]interface{}{"id": child, "name": "devs", "parentId": ops}},
		{Type: "group", Realm: "other", Data: map[string]interface{}{"id": conformanceID(5), "name": "ops"}},
	}
	membership := func(group string) manifest.RelationshipOperation {
		rel, err := manifest.NewRelationshipOperation("{realm}/users/{user-id}/groups/{groupId}", "PUT", map[string]string{"realm": "demo", "user-id": user, "groupId": group}, nil)
		require.NoError(t, err)
		rel.Kind = "user-group-membership"
		return rel
	}
	_, relationships := manifest.NormalizeForApply(bundledSpec(t), resources, []manifest.RelationshipOperation{membership(child), membership(top), membership(ops)})
	var paths []string
	for _, rel := range relationships {
		paths = append(paths, rel.Path)
	}
	assert.ElementsMatch(t, []string{"demo/users/alice/groups/" + child, "demo/users/alice/groups/" + top, "demo/users/alice/groups/ops"}, paths)
}
