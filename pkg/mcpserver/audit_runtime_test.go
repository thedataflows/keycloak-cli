package mcpserver_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestAuditApplyRejectsRedirectedWrite(t *testing.T) {
	fake := &fakeKeycloak{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /admin/realms/demo/groups/g", fake.jsonReply(`{"id":"g","name":"devs"}`))
	mux.HandleFunc("PUT /admin/realms/demo/groups/g", func(w http.ResponseWriter, r *http.Request) {
		fake.record(r)
		http.Redirect(w, r, "/login", http.StatusFound)
	})
	mux.HandleFunc("GET /login", fake.jsonReply(`{"login":true}`))
	fake.server = httptest.NewServer(mux)
	defer fake.server.Close()
	svc := newManifestService(t, fake)
	group := manifest.Resource{Type: "group", Realm: "demo", Data: map[string]any{"id": "g", "name": "devs", "description": "Developers"}}
	report, err := svc.Apply(t.Context(), []manifest.Resource{group}, nil, manifest.ApplyOptions{})
	assert.Error(t, err)
	assert.Equal(t, 1, report.Failed)
	require.Len(t, report.Results, 1)
	assert.Equal(t, "failed", report.Results[0].Action)
	assert.Equal(t, []string{"GET /admin/realms/demo/groups/g", "PUT /admin/realms/demo/groups/g"}, fake.requests())
}

func TestAuditMCPListPinsCheckedOperationAcrossReload(t *testing.T) {
	// The operation ID is reused for a DELETE while the GET is in flight.
	const spec = `{"openapi":"3.0.3", "info":{"title":"reload","version":"1"}, "paths":{
        "%s":{"%s":{"operationId":"accounts", "parameters":[
            {"name":"first","in":"query","schema":{"type":"integer"}},
            {"name":"max","in":"query","schema":{"type":"integer"}}
        ], "responses":{"200":{"description":"OK"}}}}}}`
	var changed atomic.Bool
	var active atomic.Pointer[kcapi.Client]
	fake := &fakeKeycloak{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /spec", func(w http.ResponseWriter, r *http.Request) {
		if changed.Load() {
			_, _ = fmt.Fprintf(w, spec, "/new", "delete")
		} else {
			_, _ = fmt.Fprintf(w, spec, "/old", "get")
		}
	})
	mux.HandleFunc("GET /old", func(w http.ResponseWriter, r *http.Request) {
		fake.record(r)
		if r.URL.Query().Get("first") == "100" {
			_, _ = w.Write([]byte(`[{"id":"last"}]`))
			return
		}
		changed.Store(true)
		if err := active.Load().Reload(r.Context()); err != nil {
			t.Errorf("reload: %v", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(make([]struct{}, 100))
	})
	mux.HandleFunc("DELETE /new", fake.jsonReply(`[]`))
	fake.server = httptest.NewServer(mux)
	defer fake.server.Close()
	client, err := kcapi.New(kcapi.Config{BaseURL: fake.server.URL, Spec: kcapi.SpecSource{URL: fake.server.URL + "/spec"}, Auth: staticTokenProvider("test")})
	require.NoError(t, err)
	active.Store(client)
	session := newSession(t, newTestServer(t, client, fake))
	call := &mcp.CallToolParams{Name: "kc_list", Arguments: map[string]any{"op": "accounts"}}
	result, err := session.CallTool(t.Context(), call)
	require.NoError(t, err)
	require.False(t, result.IsError, toolText(t, result))
	assert.Equal(t, []string{"GET /old", "GET /old"}, fake.requests())
	var items []map[string]string
	require.NoError(t, json.Unmarshal([]byte(toolText(t, result)), &items))
	require.Len(t, items, 101)
	assert.Equal(t, "last", items[100]["id"])

	call.Name = "kc_invoke"
	result, err = session.CallTool(t.Context(), call)
	require.NoError(t, err)
	require.True(t, result.IsError)
	require.Contains(t, toolText(t, result), "confirm")
	call.Arguments = map[string]any{"op": "accounts", "confirm": true}
	result, err = session.CallTool(t.Context(), call)
	require.NoError(t, err)
	require.False(t, result.IsError, toolText(t, result))
	require.Equal(t, []string{"GET /old", "GET /old", "DELETE /new"}, fake.requests())
}
