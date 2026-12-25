package manifest_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// ADR 0004: a collection outside the realm hierarchy has no parents or
// children. It must work even when the server has no realms.
func TestADR0004IndependentResource(t *testing.T) {
	raw, err := os.ReadFile(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(raw, &doc))
	const collection = "/admin/instruments"
	paths := doc["paths"].(map[string]any)
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	require.NotContains(t, paths, collection)
	require.NotContains(t, schemas, "InstrumentRepresentation")
	schemas["InstrumentRepresentation"] = json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},"name":{"type":"string"}}}`)
	paths[collection] = json.RawMessage(`{
 "get":{"responses":{"200":{"description":"all","content":{"application/json":{"schema":{"type":"array","items":{"$ref":"#/components/schemas/InstrumentRepresentation"}}}}}}},
 "post":{"requestBody":{"required":true,"content":{"application/json":{"schema":{"$ref":"#/components/schemas/InstrumentRepresentation"}}}},"responses":{"201":{"description":"created"}}}
 }`)
	paths[collection+"/{id}"] = json.RawMessage(`{
 "parameters":[{"name":"id","in":"path","required":true,"schema":{"type":"string"}}],
 "get":{"responses":{"200":{"description":"one","content":{"application/json":{"schema":{"$ref":"#/components/schemas/InstrumentRepresentation"}}}},"404":{"description":"missing"}}}
 }`)
	raw, err = json.Marshal(doc)
	require.NoError(t, err)

	var mu sync.Mutex
	objects := []map[string]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method + " " + r.URL.Path {
		case "GET /admin/realms":
			writeJSON(t, w, []any{})
		case "GET " + collection:
			writeJSON(t, w, objects)
		case "GET " + collection + "/compass":
			http.NotFound(w, r)
		case "POST " + collection:
			var data map[string]string
			if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&data)) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			assert.Equal(t, map[string]string{"name": "compass"}, data)
			data["id"] = "i1"
			objects = append(objects, data)
			w.Header().Set("Location", collection+"/i1")
			w.WriteHeader(http.StatusCreated)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv("KEYCLOAK_ACCESS_TOKEN", validAccessToken())
	client, err := kcapi.New(kcapi.Config{BaseURL: server.URL, Spec: kcapi.SpecSource{Raw: raw}})
	require.NoError(t, err)
	spec := client.Spec()
	svc, err := manifest.NewService(manifest.Config{BaseURL: server.URL, Spec: spec})
	require.NoError(t, err)

	t.Run("discovery", func(t *testing.T) {
		ops, err := client.Operations(kcapi.OpFilter{Resource: "instruments"})
		require.NoError(t, err)
		var got []string
		for _, op := range ops {
			got = append(got, string(op.Verb)+" "+op.Path)
		}
		assert.ElementsMatch(t, []string{"GET " + collection, "POST " + collection, "GET " + collection + "/{id}"}, got)
		contracts, err := spec.ResourceContracts()
		require.NoError(t, err)
		require.Contains(t, contracts, "instrument")
		assert.Equal(t, "InstrumentRepresentation", contracts["instrument"].SchemaName)
		graph, err := spec.BuildDependencyGraph()
		require.NoError(t, err)
		require.Contains(t, graph, "instrument")
		assert.Empty(t, graph["instrument"], "a global collection has no parent")
		for child, parents := range graph {
			assert.NotContains(t, parents, "instrument", "%s must not depend on instrument", child)
		}
	})

	resource := manifest.Resource{Type: "instrument", Data: map[string]any{"name": "compass"}}
	applied, err := svc.Apply(t.Context(), []manifest.Resource{resource}, nil, manifest.ApplyOptions{})
	require.NoError(t, err)
	require.Equal(t, map[string]int{"created": 1}, conformanceActions(applied))
	fetched, err := svc.Fetch(t.Context(), manifest.FetchQuery{Resources: "instrument"})
	require.NoError(t, err)
	require.Empty(t, fetched.Failures)
	resource.Data["id"] = "i1"
	require.Equal(t, []manifest.Resource{resource}, fetched.Resources)
}

// A read-only item with no collection must not appear to have an empty list
// or to have been written successfully.
func TestADR0004UnsupportedOperationsAreReported(t *testing.T) {
	spec, err := kcapi.NewSpecFromBytes([]byte(`{
 "openapi":"3.0.3", "info":{"title":"read-only probe","version":"1"},
 "paths":{"/admin/realms/{realm}/observations/{id}":{
 "parameters":[{"name":"realm","in":"path","required":true,"schema":{"type":"string"}},{"name":"id","in":"path","required":true,"schema":{"type":"string"}}],
 "get":{"responses":{"200":{"description":"one","content":{"application/json":{"schema":{"$ref":"#/components/schemas/ObservationRepresentation"}}}}}}}},
 "components":{"schemas":{"ObservationRepresentation":{"type":"object","properties":{"id":{"type":"string"}}}}}
 }`))
	require.NoError(t, err)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		http.NotFound(w, r)
	}))
	defer server.Close()
	t.Setenv("KEYCLOAK_ACCESS_TOKEN", validAccessToken())
	svc, err := manifest.NewService(manifest.Config{BaseURL: server.URL, Spec: spec})
	require.NoError(t, err)
	fetched, err := svc.Fetch(t.Context(), manifest.FetchQuery{Realm: "demo", Resources: "observation"})
	require.NoError(t, err)
	require.Len(t, fetched.Failures, 1)
	assert.Equal(t, "observation", fetched.Failures[0].Resource)
	assert.ErrorIs(t, fetched.Failures[0].Err, manifest.ErrNotListable)
	observation := manifest.Resource{Type: "observation", Realm: "demo", Data: map[string]any{"id": "one"}}
	applied, err := svc.Apply(t.Context(), []manifest.Resource{observation}, nil, manifest.ApplyOptions{})
	require.NoError(t, err)
	require.Len(t, applied.Results, 1)
	assert.Equal(t, "observation", applied.Results[0].Resource)
	assert.Equal(t, "skipped", applied.Results[0].Action)
	assert.NotEmpty(t, applied.Results[0].Warning)
}
