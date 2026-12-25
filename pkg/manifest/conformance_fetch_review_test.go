package manifest_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// routedServer answers a GET with the body of its path in routes, or with an
// empty list, and records the path of each request.
func routedServer(t *testing.T, routes map[string]interface{}) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		if body, ok := routes[r.URL.Path]; ok {
			writeJSON(t, w, body)
			return
		}
		writeJSON(t, w, []interface{}{})
	}))
	t.Cleanup(server.Close)
	return server, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), paths...)
	}
}

func countPaths(paths []string, match func(string) bool) int {
	count := 0
	for _, path := range paths {
		if match(path) {
			count++
		}
	}
	return count
}

// Fetch with relationships and a depth above 1 returns each relationship one
// time: the relationships of the depth traversal are part of the full set.
func TestConformance_RelationshipsWithDepthAreNotDuplicated(t *testing.T) {
	const realm = "/admin/realms/demo"
	server, _ := routedServer(t, map[string]interface{}{
		realm + "/clients":                          []map[string]interface{}{{"id": "c1", "clientId": "app"}},
		realm + "/clients/c1/default-client-scopes": []map[string]interface{}{{"id": "s1", "name": "profile"}},
	})
	service := newServiceForTest(t, server.URL)

	fetch := func(depth int) []string {
		t.Helper()
		report, err := service.Fetch(context.Background(), manifest.FetchQuery{Realm: "demo", Resources: "client", IncludeRelationships: true, Depth: depth})
		require.NoError(t, err)
		var lines []string
		for _, rel := range report.Relationships {
			lines = append(lines, rel.Kind+" "+rel.Method+" "+rel.Path+" "+string(rel.Data))
		}
		return lines
	}
	want := fetch(1)
	require.Len(t, want, 1)
	assert.Equal(t, want, fetch(2))
}

// A relationship path with two placeholders of the same type is not read for
// each pair of parents. The mappings listing of the first parent names the
// second parents that have data, and only those are requested.
func TestConformance_SameTypeParentsAreReadFromTheMappingsListing(t *testing.T) {
	const realm = "/admin/realms/demo"
	var clients []map[string]interface{}
	routes := map[string]interface{}{}
	for i := 1; i <= 5; i++ {
		id := fmt.Sprintf("c%d", i)
		clients = append(clients, map[string]interface{}{"id": id, "clientId": "client-" + id})
		routes[realm+"/clients/"+id+"/scope-mappings"] = map[string]interface{}{}
	}
	role := map[string]interface{}{"id": "r1", "name": "writer"}
	routes[realm+"/clients"] = clients
	routes[realm+"/clients/c1/scope-mappings"] = map[string]interface{}{"clientMappings": map[string]interface{}{
		"client-c2": map[string]interface{}{"id": "c2", "client": "client-c2", "mappings": []interface{}{role}},
	}}
	routes[realm+"/clients/c1/scope-mappings/clients/c2"] = []interface{}{role}
	server, paths := routedServer(t, routes)
	service := newServiceForTest(t, server.URL)

	report, err := service.Fetch(context.Background(), manifest.FetchQuery{Realm: "demo", Resources: "relationships", IncludeRelationships: true})
	require.NoError(t, err)
	assert.Empty(t, report.Failures)

	var found []string
	for _, rel := range report.Relationships {
		if rel.Kind == "client-client-scope-mapping" {
			found = append(found, rel.Path)
		}
	}
	assert.Equal(t, []string{"demo/clients/c1/scope-mappings/clients/c2"}, found)
	pairs := countPaths(paths(), func(path string) bool { return strings.Contains(path, "/scope-mappings/clients/") })
	assert.Equal(t, 1, pairs, "one request for the pair that has a mapping, not one for each pair of the 5 clients")
}

// One run reads the list of a parent type one time for each realm, also when
// more than one nested type has that parent.
func TestConformance_ParentListIsReadOnceForEachRealm(t *testing.T) {
	const realm = "/admin/realms/demo"
	server, paths := routedServer(t, map[string]interface{}{
		realm + "/clients": []map[string]interface{}{{"id": "c1", "clientId": "app"}},
	})
	service := newServiceForTest(t, server.URL)

	_, err := service.Fetch(context.Background(), manifest.FetchQuery{Realm: "demo", Resources: "protocolmapper,resource,scope"})
	require.NoError(t, err)
	all := paths()
	require.Contains(t, all, realm+"/clients/c1/authz/resource-server/resource", "the nested types are read through the client")
	assert.Equal(t, 1, countPaths(all, func(path string) bool { return path == realm+"/clients" }), "requests: %v", all)
}

// A --parent value that matches no parent is a failure that names the value.
func TestConformance_ParentFilterWithNoMatchIsAFailure(t *testing.T) {
	const realm = "/admin/realms/demo"
	server, _ := routedServer(t, map[string]interface{}{
		realm + "/clients": []map[string]interface{}{{"id": "c1", "clientId": "app"}},
	})
	service := newServiceForTest(t, server.URL)

	report, err := service.Fetch(context.Background(), manifest.FetchQuery{Realm: "demo", Resources: "protocolmapper", Parent: "no-such-client"})
	require.NoError(t, err)
	assert.Empty(t, report.Resources)
	require.Len(t, report.Failures, 1)
	assert.Contains(t, report.Failures[0].String(), "no-such-client")
	assert.False(t, report.Failures[0].NotFound, "the command must end with an error")

	report, err = service.Fetch(context.Background(), manifest.FetchQuery{Realm: "demo", Resources: "protocolmapper", Parent: "app"})
	require.NoError(t, err)
	assert.Empty(t, report.Failures, "a parent that matches and has no child is not a failure")
}

// A flow is addressed by its alias in the executions path, and the item GET
// of the flows addresses it by id at the same position. Fetch takes the value
// from the spec position and the registry, not from the name of the path
// parameter: the result is the same on a spec with renamed path parameters.
func TestConformance_ExecutionsAreFetchedThroughTheFlowAlias(t *testing.T) {
	const realm = "/admin/realms/demo"
	server, paths := routedServer(t, map[string]interface{}{
		realm + "/authentication/flows":                    []map[string]interface{}{{"id": "f-1", "alias": "browser"}},
		realm + "/authentication/flows/browser/executions": []map[string]interface{}{{"id": "e-1", "displayName": "Cookie"}},
	})
	renamed, err := manifest.NewService(manifest.Config{BaseURL: server.URL, SpecPath: renamedSpecPath(t), Timeout: time.Second})
	require.NoError(t, err)

	for name, service := range map[string]manifest.Service{"bundled spec": newServiceForTest(t, server.URL), "renamed path parameters": renamed} {
		for _, parent := range []string{"", "browser"} {
			report, err := service.Fetch(context.Background(), manifest.FetchQuery{Realm: "demo", Resources: "authenticationexecution", Parent: parent})
			require.NoError(t, err, name)
			assert.Empty(t, report.Failures, name)
			require.Len(t, report.Resources, 1, "%s, parent %q", name, parent)
			assert.Equal(t, "e-1", report.Resources[0].Data["id"], name)
		}
	}
	assert.Zero(t, countPaths(paths(), func(path string) bool { return strings.Contains(path, "/flows/f-1") }), "no request addresses the flow by id")
}
