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

func TestAudit0062NamedCollectionItemPUT(t *testing.T) {
	const (
		template = "/admin/realms/{realm}/clients/{client-uuid}/authz/resource-server/"
		clients  = "/admin/realms/demo/clients"
		base     = clients + "/" + demoClientUUID + "/authz/resource-server/"
	)
	collections := []struct{ name, id string }{
		{"policy", conformanceID(1)},
		{"permission", conformanceID(2)},
	}

	// Both sibling collections accept updates in this spec only.
	raw, err := os.ReadFile(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(raw, &doc))
	paths := doc["paths"].(map[string]any)
	for _, collection := range collections {
		paths[template+collection.name+"/{id}"] = json.RawMessage(`{
			"parameters": [
				{"name":"realm","in":"path","required":true,"schema":{"type":"string"}},
				{"name":"client-uuid","in":"path","required":true,"schema":{"type":"string"}},
				{"name":"id","in":"path","required":true,"schema":{"type":"string"}}
			],
			"put": {
				"requestBody":{"required":true,"content":{"application/json":{"schema":{"$ref":"#/components/schemas/AbstractPolicyRepresentation"}}}},
				"responses":{"204":{"description":"Updated"}}
			}
		}`)
	}
	raw, err = json.Marshal(doc)
	require.NoError(t, err)

	parent := map[string]any{"id": demoClientUUID, "clientId": "app", "authorizationServicesEnabled": true}
	var mu sync.Mutex
	var writes []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method != http.MethodGet {
			writes = append(writes, r.Method+" "+r.URL.Path)
			var body map[string]any
			if assert.NoError(t, json.NewDecoder(r.Body).Decode(&body)) {
				assert.Equal(t, "v2", body["description"])
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		for _, collection := range collections {
			if r.URL.Path == base+collection.name {
				writeJSON(t, w, []map[string]any{
					{"id": conformanceID(3), "name": "unrelated", "type": "role"},
					{"id": collection.id, "name": "shared", "type": "role", "description": "v1"},
				})
				return
			}
		}
		switch r.URL.Path {
		case clients:
			writeJSON(t, w, []map[string]any{parent})
		case clients + "/" + demoClientUUID:
			writeJSON(t, w, parent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv("KEYCLOAK_ACCESS_TOKEN", validAccessToken())
	t.Setenv("KEYCLOAK_REFRESH_TOKEN", "")
	client, err := kcapi.New(kcapi.Config{BaseURL: server.URL, Spec: kcapi.SpecSource{Raw: raw}})
	require.NoError(t, err)
	service, err := manifest.NewService(manifest.Config{BaseURL: server.URL, Spec: client.Spec()})
	require.NoError(t, err)

	for _, collection := range collections {
		item := template + collection.name + "/{id}"
		op, err := service.Spec().OperationContract(item, http.MethodPut)
		require.NoError(t, err)
		require.Equal(t, "AbstractPolicyRepresentation", op.RequestBodySchemaName)
		for _, tc := range []struct {
			action, description string
			writes              []string
		}{
			{"unchanged", "v1", nil},
			{"updated", "v2", []string{"PUT " + base + collection.name + "/" + collection.id}},
		} {
			t.Run(collection.name+"/"+tc.action, func(t *testing.T) {
				resource := manifest.Resource{
					Type: "abstractpolicy", Realm: "demo", ParentType: "client", Collection: collection.name,
					Data: map[string]any{"clientUuid": demoClientUUID, "name": "shared", "type": "role", "description": tc.description},
				}
				report, err := service.Apply(t.Context(), []manifest.Resource{resource}, nil, manifest.ApplyOptions{ContinueOnError: true})
				require.NoError(t, err)
				assert.Equal(t, map[string]int{tc.action: 1}, conformanceActions(report), "%+v", report.Results)
				mu.Lock()
				defer mu.Unlock()
				assert.Equal(t, tc.writes, writes, "only the matched item may change")
				writes = nil
			})
		}
	}
}
