package kcapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// addWidgets adds a resource type that no table of the library knows.
func addWidgets(doc map[string]interface{}) {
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

	schemas := doc["components"].(map[string]interface{})["schemas"].(map[string]interface{})
	schemas["WidgetRepresentation"] = map[string]interface{}{
		"type":       "object",
		"properties": map[string]interface{}{"id": map[string]interface{}{"type": "string"}, "name": map[string]interface{}{"type": "string"}},
	}
	paths := doc["paths"].(map[string]interface{})
	paths["/admin/realms/{realm}/widgets"] = map[string]interface{}{
		"parameters": []interface{}{pathParam("realm")},
		"get":        map[string]interface{}{"responses": answer(map[string]interface{}{"type": "array", "items": ref})},
		"post":       map[string]interface{}{"requestBody": body, "responses": noContent},
	}
	paths["/admin/realms/{realm}/widgets/{widget-id}"] = map[string]interface{}{
		"parameters": []interface{}{pathParam("realm"), pathParam("widget-id")},
		"get":        map[string]interface{}{"responses": answer(ref)},
		"put":        map[string]interface{}{"requestBody": body, "responses": noContent},
		"delete":     map[string]interface{}{"responses": noContent},
	}
}

// recordingKeycloak answers GET requests from a fixed table and records the
// request paths.
func recordingKeycloak(t *testing.T, answers map[string]string) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, r.Method+" "+r.URL.Path)
		mu.Unlock()
		body, ok := answers[r.URL.Path]
		if r.Method != http.MethodGet || !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), requests...)
	}
}

// ADR 0004 "widgets" finding: a resource type that is in no table of the
// library has its edge from the realm, is a neighbor of the realm, and is
// found by name. The second case renames every path parameter too.
func TestConformance_UnknownResourceTypeIsInTheGraph(t *testing.T) {
	for _, tc := range []struct {
		name   string
		rename func(string) string
	}{
		{"bundled parameter names", func(name string) string { return name }},
		{"renamed parameters", renamedParam},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, requests := recordingKeycloak(t, map[string]string{
				"/admin/realms/demo":         `{"id":"r-1","realm":"demo"}`,
				"/admin/realms/demo/widgets": `[{"id":"w-1","name":"gear"},{"id":"w-2","name":"cog"}]`,
			})
			client := newInvokeClient(t, server.URL, renamedSpecBytes(t, tc.rename, addWidgets))
			ctx := context.Background()

			var widgetEdges []string
			for _, edge := range client.Edges() {
				if edge.Parent == "realms" && edge.Child == "widgets" {
					widgetEdges = append(widgetEdges, wildcardPath(edge.Path))
				}
			}
			assert.Equal(t, []string{"/admin/realms/{}/widgets/{}"}, widgetEdges, "realms->widgets edge")

			realm, err := client.Resolve(ctx, Ref{Type: "realms", Name: "demo"})
			require.NoError(t, err)
			neighbors, walked, err := client.Neighbors(ctx, realm, EdgeFilter{Child: "widgets"})
			require.NoError(t, err)
			require.Len(t, walked, 1)
			var names []string
			for _, node := range neighbors {
				names = append(names, node.Ref.Name)
			}
			assert.Equal(t, []string{"gear", "cog"}, names)

			widget, err := client.Resolve(ctx, Ref{Type: "widgets", Name: "cog", Realm: "demo"})
			require.NoError(t, err)
			assert.Equal(t, "w-2", widget.Ref.ID)
			assert.Contains(t, requests(), "GET /admin/realms/demo/widgets")
		})
	}
}

// ADR 0001 gap 7: with all path parameters renamed, Resolve by name still
// finds users, clients and roles, on the paths of the spec.
func TestConformance_RenamedSpecResolvesByName(t *testing.T) {
	server, requests := recordingKeycloak(t, map[string]string{
		"/admin/realms/demo/users":   `[{"id":"u-1","username":"alice"}]`,
		"/admin/realms/demo/clients": `[{"id":"c-1","clientId":"app"}]`,
		"/admin/realms/demo/roles":   `[{"id":"ro-1","name":"admin"},{"id":"ro-2","name":"viewer"}]`,
	})
	client := newInvokeClient(t, server.URL, renamedSpecBytes(t, renamedParam, nil))

	for _, tc := range []struct {
		resourceType, name, wantID string
	}{
		{"users", "alice", "u-1"},
		{"clients", "app", "c-1"},
		{"roles", "viewer", "ro-2"},
	} {
		t.Run(tc.resourceType, func(t *testing.T) {
			node, err := client.Resolve(context.Background(), Ref{Type: tc.resourceType, Name: tc.name, Realm: "demo"})
			require.NoError(t, err)
			assert.Equal(t, tc.name, node.Ref.Name)
			assert.Equal(t, tc.wantID, node.Resource.Data["id"])
			assert.Contains(t, requests(), "GET /admin/realms/demo/"+tc.resourceType)
		})
	}
}

// ValidateCall has the rules of Invoke: the realm placeholder has the name of
// the spec, and a parameter that the operation does not declare is rejected.
func TestConformance_ValidateCallHasTheRulesOfInvoke(t *testing.T) {
	spec, err := NewSpecFromBytes(renamedSpecBytes(t, renamedParam, nil))
	require.NoError(t, err)
	path := "/admin/realms/{" + renamedParam("realm") + "}/users"

	require.NoError(t, ValidateCall(spec, path, http.MethodGet, Call{Realm: "demo", Params: P{"username": "alice"}}))
	err = ValidateCall(spec, path, http.MethodGet, Call{Realm: "demo", Params: P{"notInTheSpec": "x"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "notInTheSpec")
}
