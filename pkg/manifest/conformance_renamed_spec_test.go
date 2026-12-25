package manifest_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// renamedSpecPath writes a copy of the bundled spec with every path parameter
// renamed, {realm} included, and returns the file. The new names give no hint
// of the resource type. Same rename as pkg/kcapi/conformance_model_renamed_test.go.
func renamedSpecPath(t *testing.T) string {
	t.Helper()
	rename := func(name string) string {
		if name == "realm" {
			return "realmKey"
		}
		return fmt.Sprintf("p%x", name)
	}
	raw, err := os.ReadFile(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
	var doc map[string]interface{}
	require.NoError(t, json.Unmarshal(raw, &doc))
	renameParams := func(node interface{}) {
		params, _ := node.([]interface{})
		for _, raw := range params {
			if param, _ := raw.(map[string]interface{}); param["in"] == "path" {
				param["name"] = rename(param["name"].(string))
			}
		}
	}
	placeholder := regexp.MustCompile(`\{[^}]+\}`)
	renamed := map[string]interface{}{}
	for path, rawItem := range doc["paths"].(map[string]interface{}) {
		item := rawItem.(map[string]interface{})
		renameParams(item["parameters"])
		for _, rawOp := range item {
			if op, ok := rawOp.(map[string]interface{}); ok {
				renameParams(op["parameters"])
			}
		}
		renamed[placeholder.ReplaceAllStringFunc(path, func(p string) string { return "{" + rename(p[1:len(p)-1]) + "}" })] = item
	}
	doc["paths"] = renamed
	out, err := json.Marshal(doc)
	require.NoError(t, err)
	file := filepath.Join(t.TempDir(), "renamed.spec.json")
	require.NoError(t, os.WriteFile(file, out, 0o600))
	return file
}

// manifestScenarioRequests runs fetch and apply (create, update, delete) with
// the spec of specPath on a new fake server, and returns the "METHOD path" of
// each request.
func manifestScenarioRequests(t *testing.T, specPath string) []string {
	t.Helper()
	ctx := context.Background()
	fk := newFakeKeycloak(t)
	base := "/admin/realms/demo"
	seed := func(method, path string, body interface{}) string {
		status, id := fk.Seed(method, path, body)
		require.Less(t, status, 300, "%s %s", method, path)
		return id
	}
	seed("POST", "/admin/realms", map[string]interface{}{"realm": "demo"})
	alice := seed("POST", base+"/users", map[string]interface{}{"username": "alice"})
	app := seed("POST", base+"/clients", map[string]interface{}{"clientId": "app"})
	devs := seed("POST", base+"/groups", map[string]interface{}{"name": "devs"})
	seed("POST", base+"/roles", map[string]interface{}{"name": "auditor"})
	seed("POST", base+"/clients/"+app+"/roles", map[string]interface{}{"name": "reader"})
	seed("PUT", base+"/users/"+alice+"/groups/"+devs, nil)
	seed("POST", base+"/users/"+alice+"/role-mappings/clients/"+app, []interface{}{fk.Objects(base + "/clients/" + app + "/roles")[0]})

	newServiceForTest(t, fk.URL()) // sets the access token of the test
	service, err := manifest.NewService(manifest.Config{BaseURL: fk.URL(), SpecPath: specPath, Timeout: time.Second})
	require.NoError(t, err)

	fetched, err := service.Fetch(ctx, manifest.FetchQuery{Realm: "demo", Resources: "user,client,group,role", IncludeRelationships: true, FullRepresentation: true, Depth: 1})
	require.NoError(t, err)
	require.Empty(t, fetched.Failures)
	kinds := map[string]int{}
	for _, relationship := range fetched.Relationships {
		kinds[relationship.Kind]++
	}
	assert.Equal(t, map[string]int{"user-group-membership": 1, "user-client-role-mapping": 1}, kinds, "the relationships of the fetch")

	// The new client role is a copy of the fetched one, so the manifest names
	// the parent client as the spec in use names it.
	var writer map[string]interface{}
	for _, resource := range fetched.Resources {
		if resource.Type == "role" && service.Spec().NameOf(resource) == "reader" {
			writer = maps.Clone(resource.Data)
		}
	}
	require.NotNil(t, writer, "the fetch has no client role")
	delete(writer, "id")
	writer["name"] = "writer"
	state := func(description string) ([]manifest.Resource, []manifest.RelationshipOperation) {
		role := maps.Clone(writer)
		role["description"] = description
		return []manifest.Resource{
			{Type: "user", Realm: "demo", Data: map[string]interface{}{"username": "bob", "firstName": description}},
			{Type: "role", Realm: "demo", ParentType: "client", Data: role},
		}, []manifest.RelationshipOperation{{Kind: "user-group-membership", Path: "demo/users/bob/groups/devs"}}
	}
	// Create, update, delete the relationship, delete the objects. The delete
	// has two steps, because one apply deletes the objects first, and the
	// Delete option is not for relationships.
	var bob string
	for step, want := range []int{2, 2, 2, 1} {
		resources, relationships := state(fmt.Sprintf("step %d", min(step, 1)))
		switch step {
		case 2:
			resources, relationships[0].Delete = nil, true
		case 3:
			relationships = nil
		}
		report, err := service.Apply(ctx, resources, relationships, manifest.ApplyOptions{Delete: step >= 2})
		require.NoError(t, err, "step %d", step)
		require.Empty(t, conformanceFailures(report), "step %d", step)
		require.Zero(t, report.Failed, "step %d", step)
		assert.Len(t, fk.Objects(base+"/users"), want, "users after step %d", step)
		assert.Len(t, fk.Objects(base+"/clients/"+app+"/roles"), want, "client roles after step %d", step)
		if step == 0 {
			bob, _ = fk.Objects(base + "/users")[1]["id"].(string)
		}
		assert.Equal(t, step < 2, strings.Contains(fk.Snapshot(), "/users/"+bob+"/groups\": [\n"), "bob is in a group after step %d", step)
	}

	// The order of the read requests comes from map iteration, so sort.
	requests := make([]string, 0, len(fk.Requests()))
	for _, request := range fk.Requests() {
		requests = append(requests, request.Method+" "+request.Path)
	}
	slices.Sort(requests)
	return requests
}

// TestConformance_ManifestWorksOnRenamedSpec (ADR 0001): the manifest layer
// sends the same requests when the spec names every path parameter in a
// different way, {realm} included.
func TestConformance_ManifestWorksOnRenamedSpec(t *testing.T) {
	want := manifestScenarioRequests(t, testutil.KeycloakSpecPath(t))
	got := manifestScenarioRequests(t, renamedSpecPath(t))
	assert.Equal(t, want, got)
}
