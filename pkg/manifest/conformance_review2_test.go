package manifest_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// TestConformance_CompareReportsChangedBuiltIn (ADR 0003): a manifest that
// changes a built-in object is not a match with a server that has the
// default. A built-in object that the manifest does not have is no difference.
func TestConformance_CompareReportsChangedBuiltIn(t *testing.T) {
	newServiceForTest(t, "http://127.0.0.1:0") // installs the built-in names of the registry
	expected := []manifest.Resource{{Type: "client", Realm: "demo", Data: map[string]interface{}{"clientId": "account", "enabled": false}}}
	actual := []manifest.Resource{
		{Type: "client", Realm: "demo", Data: map[string]interface{}{"clientId": "account", "enabled": true}},
		{Type: "client", Realm: "demo", Data: map[string]interface{}{"clientId": "broker", "enabled": true}},
	}
	report := manifest.CompareRoundTrip(bundledSpec(t), expected, nil, actual, nil)
	assert.False(t, report.Match)
	require.Len(t, report.MismatchedResources, 1)
	assert.Empty(t, report.UnexpectedResources)

	expected[0].Data["enabled"] = true
	assert.True(t, manifest.CompareRoundTrip(bundledSpec(t), expected, nil, actual, nil).Match)
}

// TestConformance_ExplicitClearIsSentWhenFoundByName (ISSUE 0011): the list of
// groups is a brief representation. An object that apply finds in the list
// (no id, or the id of another server) is read in full before the check for
// a change, so an explicit empty value clears the field on the server.
func TestConformance_ExplicitClearIsSentWhenFoundByName(t *testing.T) {
	for name, data := range map[string]map[string]interface{}{
		"no id":       {"name": "platform", "attributes": map[string]interface{}{}},
		"foreign id":  {"id": conformanceID(1), "name": "platform", "attributes": map[string]interface{}{}},
		"a role list": {"name": "platform", "realmRoles": []interface{}{}},
	} {
		t.Run(name, func(t *testing.T) {
			fk := newFakeKeycloak(t)
			gapRealm(t, fk)
			fk.Seed("POST", "/admin/realms/demo/groups", map[string]interface{}{
				"name": "platform", "attributes": map[string]interface{}{"department": []interface{}{"ENG"}}, "realmRoles": []interface{}{"auditor"},
			})
			service := newServiceForTest(t, fk.URL())
			report, err := service.Apply(context.Background(), []manifest.Resource{{Type: "group", Realm: "demo", Data: data}}, nil, manifest.ApplyOptions{})
			require.NoError(t, err)
			assert.Equal(t, map[string]int{"updated": 1}, conformanceActions(report))
			group := fk.Objects("/admin/realms/demo/groups")[0]
			for field := range data {
				if field != "id" && field != "name" {
					assert.Empty(t, group[field], "%s is cleared on the server", field)
				}
			}

			// A second apply finds the cleared value and sends no write.
			fk.ResetRequests()
			report, err = service.Apply(context.Background(), []manifest.Resource{{Type: "group", Realm: "demo", Data: data}}, nil, manifest.ApplyOptions{})
			require.NoError(t, err)
			assert.Equal(t, map[string]int{"unchanged": 1}, conformanceActions(report))
			assert.Empty(t, fk.Writes())
		})
	}
}

// TestConformance_NameLookupPagesTheCollection (ADR 0001): a lookup by name
// reads the collection page by page, with the page size of pkg/kcapi. It does
// not send one request with a large fixed limit.
func TestConformance_NameLookupPagesTheCollection(t *testing.T) {
	fk := newFakeKeycloak(t)
	gapRealm(t, fk)
	for i := range 120 {
		fk.Seed("POST", "/admin/realms/demo/users", map[string]interface{}{"username": fmt.Sprintf("user-%03d", i)})
	}
	fk.Seed("POST", "/admin/realms/demo/groups", map[string]interface{}{"name": "devs"})
	service := newServiceForTest(t, fk.URL())
	report, err := service.Apply(context.Background(),
		[]manifest.Resource{{Type: "user", Realm: "demo", Data: map[string]interface{}{"username": "user-115", "firstName": "Late"}}},
		[]manifest.RelationshipOperation{{Kind: "user-group-membership", Path: "demo/users/user-117/groups/devs"}},
		manifest.ApplyOptions{ContinueOnError: true})
	require.NoError(t, err)
	assert.Empty(t, conformanceFailures(report))
	assert.Equal(t, map[string]int{"updated": 1, "applied": 1}, conformanceActions(report), "an object on the second page is found")
	pages := 0
	for _, request := range fk.Requests() {
		if request.Method != http.MethodGet || request.Path != "/admin/realms/demo/users" {
			continue
		}
		assert.Contains(t, request.Query, "max=100", "the page size of pkg/kcapi")
		if strings.Contains(request.Query, "first=100") {
			pages++
		}
	}
	assert.Positive(t, pages, "the second page is read")
}

// widgetSpecPath writes a copy of the bundled spec with a resource type that
// no table of the library knows: /admin/realms/{realm}/widgets and
// /widgets/{widget-id} with GET, POST, PUT, DELETE and WidgetRepresentation
// {id, name}. The type has no relationship to an other type. schemaExtra is
// merged into the schema.
func widgetSpecPath(t *testing.T, schemaExtra map[string]interface{}) string {
	t.Helper()
	raw, err := os.ReadFile(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
	var doc map[string]interface{}
	require.NoError(t, json.Unmarshal(raw, &doc))

	ref := map[string]interface{}{"$ref": "#/components/schemas/WidgetRepresentation"}
	body := map[string]interface{}{"content": map[string]interface{}{"application/json": map[string]interface{}{"schema": ref}}}
	answer := func(schema interface{}) map[string]interface{} {
		return map[string]interface{}{"200": map[string]interface{}{
			"description": "OK",
			"content":     map[string]interface{}{"application/json": map[string]interface{}{"schema": schema}},
		}}
	}
	noContent := map[string]interface{}{"204": map[string]interface{}{"description": "No Content"}}
	pathParam := func(name string) interface{} {
		return map[string]interface{}{"name": name, "in": "path", "required": true, "schema": map[string]interface{}{"type": "string"}}
	}
	schema := map[string]interface{}{
		"type":       "object",
		"properties": map[string]interface{}{"id": map[string]interface{}{"type": "string"}, "name": map[string]interface{}{"type": "string"}},
	}
	for key, value := range schemaExtra {
		schema[key] = value
	}
	doc["components"].(map[string]interface{})["schemas"].(map[string]interface{})["WidgetRepresentation"] = schema
	paths := doc["paths"].(map[string]interface{})
	paths["/admin/realms/{realm}/widgets"] = map[string]interface{}{
		"parameters": []interface{}{pathParam("realm")},
		"get":        map[string]interface{}{"responses": answer(map[string]interface{}{"type": "array", "items": ref})},
		"post":       map[string]interface{}{"requestBody": body, "responses": map[string]interface{}{"201": map[string]interface{}{"description": "Created"}}},
	}
	paths["/admin/realms/{realm}/widgets/{widget-id}"] = map[string]interface{}{
		"parameters": []interface{}{pathParam("realm"), pathParam("widget-id")},
		"get":        map[string]interface{}{"responses": answer(ref)},
		"put":        map[string]interface{}{"requestBody": body, "responses": noContent},
		"delete":     map[string]interface{}{"responses": noContent},
	}
	out, err := json.Marshal(doc)
	require.NoError(t, err)
	file := filepath.Join(t.TempDir(), "widgets.spec.json")
	require.NoError(t, os.WriteFile(file, out, 0o600))
	return file
}

// widgetService starts a fake and a service on the spec of the file, with the realm "demo".
func widgetService(t *testing.T, specPath string) (*fakeKeycloak, manifest.Service) {
	t.Helper()
	fk := newFakeKeycloakWithSpec(t, specPath)
	gapRealm(t, fk)
	newServiceForTest(t, fk.URL()) // sets the access token of the test
	service, err := manifest.NewService(manifest.Config{BaseURL: fk.URL(), SpecPath: specPath, Timeout: time.Second})
	require.NoError(t, err)
	return fk, service
}

// TestConformance_OpenSchemaKeepsUndeclaredFields (ADR 0001): a body field
// that is not in the properties of the request schema is sent when the schema
// has additionalProperties or a composition (allOf): the properties are then
// not the full list of the fields.
func TestConformance_OpenSchemaKeepsUndeclaredFields(t *testing.T) {
	for name, extra := range map[string]map[string]interface{}{
		"additionalProperties": {"additionalProperties": true},
		"allOf":                {"allOf": []interface{}{map[string]interface{}{"type": "object", "properties": map[string]interface{}{"color": map[string]interface{}{"type": "string"}}}}},
	} {
		t.Run(name, func(t *testing.T) {
			fk, service := widgetService(t, widgetSpecPath(t, extra))
			for run, color := range []string{"red", "blue"} {
				report, err := service.Apply(context.Background(), []manifest.Resource{{Type: "widget", Realm: "demo", Data: map[string]interface{}{"name": "gear", "color": color}}}, nil, manifest.ApplyOptions{})
				require.NoError(t, err)
				require.Empty(t, conformanceFailures(report), "run %d", run+1)
				require.Len(t, fk.Objects("/admin/realms/demo/widgets"), 1)
				assert.Equal(t, color, fk.Objects("/admin/realms/demo/widgets")[0]["color"], "run %d", run+1)
			}
		})
	}
}

// TestConformance_DeleteOfNestedObjectKeepsRelationshipOfSameName (ADR 0002):
// a delete run removes the client role "admin". A relationship that names the
// realm role "admin" in its path does not go with it: it is deleted.
func TestConformance_DeleteOfNestedObjectKeepsRelationshipOfSameName(t *testing.T) {
	fk := newFakeKeycloak(t)
	gapRealm(t, fk)
	base := "/admin/realms/demo"
	_, app := fk.Seed("POST", base+"/clients", map[string]interface{}{"clientId": "app"})
	fk.Seed("POST", base+"/clients/"+app+"/roles", map[string]interface{}{"name": "admin"})
	fk.Seed("POST", base+"/roles", map[string]interface{}{"name": "admin"})
	fk.Seed("POST", base+"/roles", map[string]interface{}{"name": "auditor"})
	roles := fk.Objects(base + "/roles")
	status, _ := fk.Seed("POST", base+"/roles-by-id/"+fmt.Sprint(roles[0]["id"])+"/composites", []interface{}{roles[1]})
	require.Less(t, status, 300)
	service := newServiceForTest(t, fk.URL())

	composite, err := manifest.NewRelationshipOperation("{realm}/roles-by-id/{role-id}/composites", "POST",
		map[string]string{"realm": "demo", "role-id": "admin"}, []interface{}{map[string]interface{}{"name": "auditor"}})
	require.NoError(t, err)
	composite.Kind = "role-composite-mapping"
	report, err := service.Apply(context.Background(),
		[]manifest.Resource{{Type: "role", Realm: "demo", ParentType: "client", Data: map[string]interface{}{"name": "admin", "clientUuid": "app"}}},
		[]manifest.RelationshipOperation{composite}, manifest.ApplyOptions{Delete: true, ContinueOnError: true})
	require.NoError(t, err)
	assert.Empty(t, conformanceFailures(report))
	assert.Equal(t, map[string]int{"deleted": 2}, conformanceActions(report), "%v", report.Results)
	assert.Contains(t, fk.Writes(), "DELETE "+base+"/roles-by-id/"+fmt.Sprint(roles[0]["id"])+"/composites")
	assert.Empty(t, fk.Objects(base+"/clients/"+app+"/roles"))
}

// TestConformance_OmittedObjectStays is the second compliance check of ADR
// 0002: an object that is no longer in the manifest stays on the server. An
// apply sends no DELETE; the object goes only with an explicit delete.
func TestConformance_OmittedObjectStays(t *testing.T) {
	ctx := context.Background()
	fk := newFakeKeycloak(t)
	service := newServiceForTest(t, fk.URL())
	resources, relationships := conformanceManifest(false)
	applied, err := service.Apply(ctx, resources, relationships, manifest.ApplyOptions{})
	require.NoError(t, err)
	require.Zero(t, applied.Failed)

	// The manifest without the user and without the relationships of the user.
	fk.ResetRequests()
	for _, reconcile := range []bool{false, true} {
		resources, _ = conformanceManifest(false)
		resources = slices.DeleteFunc(resources, func(r manifest.Resource) bool { return r.Type == "user" })
		report, err := service.Apply(ctx, resources, nil, manifest.ApplyOptions{Reconcile: reconcile})
		require.NoError(t, err)
		assert.Zero(t, report.Failed)
		assert.Zero(t, conformanceActions(report)["deleted"])
	}
	for _, write := range fk.Writes() {
		assert.False(t, strings.HasPrefix(write, "DELETE "), "an apply sends no delete: %s", write)
	}
	users := fk.Objects("/admin/realms/demo/users")
	require.Len(t, users, 1, "the user stays")
	assert.Contains(t, fk.Snapshot(), fmt.Sprintf("admin/realms/demo/users/%v/groups", users[0]["id"]), "the relationships of the user stay")

	// The explicit delete removes the user.
	report, err := service.Apply(ctx, []manifest.Resource{{Type: "user", Realm: "demo", Delete: true, Data: map[string]interface{}{"username": "alice"}}}, nil, manifest.ApplyOptions{})
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"deleted": 1}, conformanceActions(report))
	assert.Empty(t, fk.Objects("/admin/realms/demo/users"))
}

// TestConformance_InventedResourceThroughManifest is the second compliance
// check of ADR 0004 for the manifest layer: a resource type that only a copy
// of the spec defines, with no relationship to an other type, is created,
// fetched, updated and deleted with no code change.
func TestConformance_InventedResourceThroughManifest(t *testing.T) {
	ctx := context.Background()
	fk, service := widgetService(t, widgetSpecPath(t, nil))
	widget := func(name string) []manifest.Resource {
		return []manifest.Resource{{Type: "widget", Realm: "demo", Data: map[string]interface{}{"name": name}}}
	}
	apply := func(resources []manifest.Resource, options manifest.ApplyOptions) map[string]int {
		t.Helper()
		fk.ResetRequests()
		report, err := service.Apply(ctx, resources, nil, options)
		require.NoError(t, err)
		require.Empty(t, conformanceFailures(report))
		return conformanceActions(report)
	}

	assert.Equal(t, map[string]int{"created": 1}, apply(widget("gear"), manifest.ApplyOptions{}))
	assert.Equal(t, []string{"POST /admin/realms/demo/widgets"}, fk.Writes())
	assert.Equal(t, map[string]int{"unchanged": 1}, apply(widget("gear"), manifest.ApplyOptions{}), "run 2")
	assert.Empty(t, fk.Writes(), "run 2 sends no write")

	fetched, err := service.Fetch(ctx, manifest.FetchQuery{Realm: "demo", Resources: "widget"})
	require.NoError(t, err)
	require.Empty(t, fetched.Failures)
	require.Len(t, fetched.Resources, 1)
	assert.Equal(t, "widget", fetched.Resources[0].Type)
	assert.Equal(t, "gear", fetched.Resources[0].Data["name"])
	id := fmt.Sprint(fetched.Resources[0].Data["id"])

	// The fetched object with a new name is an update of the same object.
	fetched.Resources[0].Data["name"] = "cog"
	assert.Equal(t, map[string]int{"updated": 1}, apply(fetched.Resources, manifest.ApplyOptions{}))
	assert.Equal(t, []string{"PUT /admin/realms/demo/widgets/" + id}, fk.Writes())
	require.Len(t, fk.Objects("/admin/realms/demo/widgets"), 1)
	assert.Equal(t, "cog", fk.Objects("/admin/realms/demo/widgets")[0]["name"])

	assert.Equal(t, map[string]int{"deleted": 1}, apply(widget("cog"), manifest.ApplyOptions{Delete: true}))
	assert.Equal(t, []string{"DELETE /admin/realms/demo/widgets/" + id}, fk.Writes())
	assert.Empty(t, fk.Objects("/admin/realms/demo/widgets"))
	assert.Equal(t, map[string]int{"not-found": 1}, apply(widget("cog"), manifest.ApplyOptions{Delete: true}), "delete run 2")
}
