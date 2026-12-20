package kcapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAuditNeighborsReadsEveryPage(t *testing.T) {
	var mu sync.Mutex
	var requests []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		first := r.URL.Query().Get("first")
		mu.Lock()
		requests = append(requests, r.URL.Path+":"+first)
		mu.Unlock()
		if first == "100" {
			_, _ = w.Write([]byte(`[{"id":"u100"}]`))
			return
		}
		items := make([]map[string]string, 100)
		for i := range items {
			items[i] = map[string]string{"id": fmt.Sprintf("u%d", i)}
		}
		_ = json.NewEncoder(w).Encode(items)
	}))
	defer srv.Close()
	c := newInvokeClient(t, srv.URL, realSpecBytes(t))
	realm := Node{Ref: Ref{Type: "realms", ID: "demo", Realm: "demo"}}
	nodes, edges, err := c.Neighbors(t.Context(), realm, EdgeFilter{Child: "users"})
	require.NoError(t, err)
	require.Len(t, edges, 1)
	require.Len(t, nodes, 101)
	require.Equal(t, "u100", nodes[100].Resource.Data["id"])

	// Client scopes do not declare first/max, even for a full page.
	scopes, _, err := c.Neighbors(t.Context(), realm, EdgeFilter{Child: "client-scopes"})
	require.NoError(t, err)
	require.Len(t, scopes, 100)
	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, []string{"/admin/realms/demo/users:0", "/admin/realms/demo/users:100", "/admin/realms/demo/client-scopes:"}, requests)
}

func TestAuditInvokeRejectsRedirectedWrite(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /admin/realms/demo/groups/g", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/login", http.StatusFound)
	})
	mux.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		t.Error("followed PUT to login page")
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("PUT /admin/realms/demo/groups/direct", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := newInvokeClient(t, srv.URL, realSpecBytes(t))
	call := Call{Path: "/admin/realms/{realm}/groups/{group-id}", Verb: Put, Realm: "demo", Params: P{"group-id": "g"}, Body: map[string]any{"name": "devs"}}
	_, err := c.InvokeResponse(t.Context(), call)
	require.Error(t, err)
	call.Params["group-id"] = "direct"
	resp, err := c.InvokeResponse(t.Context(), call)
	require.NoError(t, err)
	require.Equal(t, http.StatusNoContent, resp.Status)
}
