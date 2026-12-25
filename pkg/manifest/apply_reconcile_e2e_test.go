package manifest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestApplyReconcileRemovesUnexpectedRelationships(t *testing.T) {
	var requests []struct {
		method string
		path   string
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, struct {
			method string
			path   string
		}{method: r.Method, path: r.URL.Path})
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/admin/realms/demo/users/alice/groups":
			writeJSON(t, w, []map[string]interface{}{{"id": "old-group", "name": "old"}})
		case r.Method == http.MethodGet && r.URL.Path == "/admin/realms/demo/users":
			writeJSON(t, w, []map[string]interface{}{{"id": "alice", "username": "alice"}})
		case r.Method == http.MethodGet && r.URL.Path == "/admin/realms/demo/groups":
			writeJSON(t, w, []map[string]interface{}{{"id": "old-group", "name": "old"}})
		case r.Method == http.MethodDelete && r.URL.Path == "/admin/realms/demo/users/alice/groups/old-group":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPut && r.URL.Path == "/admin/realms/demo/users/alice/groups/new-group":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/admin/realms/demo/"):
			writeJSON(t, w, []map[string]interface{}{})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.RequestURI())
		}
	}))
	defer server.Close()

	service := newServiceForTest(t, server.URL)
	relationships := []manifest.RelationshipOperation{{
		Kind:   "user-group-membership",
		Path:   "demo/users/alice/groups/new-group",
		Method: "PUT",
	}}

	report, err := service.Apply(context.Background(), nil, relationships, manifest.ApplyOptions{Reconcile: true})
	require.NoError(t, err)
	assert.Zero(t, report.Failed)

	var sawDelete, sawPut bool
	for _, req := range requests {
		if req.method == http.MethodDelete && req.path == "/admin/realms/demo/users/alice/groups/old-group" {
			sawDelete = true
		}
		if req.method == http.MethodPut && req.path == "/admin/realms/demo/users/alice/groups/new-group" {
			sawPut = true
		}
	}
	assert.True(t, sawDelete, "expected DELETE for unexpected relationship")
	assert.True(t, sawPut, "expected PUT for desired relationship")
}

func TestApplyReconcileLeavesUnmentionedParentsUntouched(t *testing.T) {
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/admin/realms/demo/users":
			writeJSON(t, w, []map[string]interface{}{{"id": "alice", "username": "alice"}, {"id": "bob", "username": "bob"}})
		case r.Method == http.MethodGet && r.URL.Path == "/admin/realms/demo/users/alice/groups":
			writeJSON(t, w, []map[string]interface{}{{"id": "old-group", "name": "old"}})
		case r.Method == http.MethodGet && r.URL.Path == "/admin/realms/demo/users/bob/groups":
			writeJSON(t, w, []map[string]interface{}{{"id": "g1", "name": "g1"}})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/admin/realms/demo/"):
			writeJSON(t, w, []map[string]interface{}{})
		case r.Method == http.MethodDelete || r.Method == http.MethodPut:
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.RequestURI())
		}
	}))
	defer server.Close()

	service := newServiceForTest(t, server.URL)
	relationships := []manifest.RelationshipOperation{{
		Kind:   "user-group-membership",
		Path:   "demo/users/alice/groups/g2",
		Method: "PUT",
	}}

	report, err := service.Apply(context.Background(), nil, relationships, manifest.ApplyOptions{Reconcile: true})
	require.NoError(t, err)
	assert.Zero(t, report.Failed)

	var writes []string
	for _, req := range requests {
		if !strings.HasPrefix(req, "GET ") {
			writes = append(writes, req)
		}
	}
	// Only the parent named in the manifest is reconciled, and the add runs first.
	assert.Equal(t, []string{
		"PUT /admin/realms/demo/users/alice/groups/g2",
		"DELETE /admin/realms/demo/users/alice/groups/old-group",
	}, writes)
}

func TestApplyReconcileReportsRelationshipFetchFailures(t *testing.T) {
	tests := []struct {
		name       string
		failingGET string
	}{
		{name: "relationship collection", failingGET: "/admin/realms/demo/users/alice/groups"},
		{name: "parent index", failingGET: "/admin/realms/demo/users"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodGet && r.URL.Path == tt.failingGET:
					http.Error(w, "boom", http.StatusInternalServerError)
				case r.Method == http.MethodGet && r.URL.Path == "/admin/realms/demo/users":
					writeJSON(t, w, []map[string]interface{}{{"id": "alice", "username": "alice"}})
				case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/admin/realms/demo/"):
					writeJSON(t, w, []map[string]interface{}{})
				default:
					t.Fatalf("unexpected request: %s %s", r.Method, r.URL.RequestURI())
				}
			}))
			defer server.Close()

			service := newServiceForTest(t, server.URL)
			relationships := []manifest.RelationshipOperation{{
				Kind:   "user-group-membership",
				Path:   "demo/users/alice/groups/g2",
				Method: "PUT",
			}}

			report, err := service.Apply(context.Background(), nil, relationships, manifest.ApplyOptions{Reconcile: true})
			require.Error(t, err)
			assert.NotZero(t, report.Failed)
		})
	}
}

// A 400 blocks reconciliation only when the manifest needs that collection.
func TestApplyReconcileBadRequestOnRelationshipGet(t *testing.T) {
	const members = "/admin/realms/demo/organizations/org-1/groups/g1/members"
	const roles = "/admin/realms/demo/users/alice/role-mappings/realm"
	membership := manifest.RelationshipOperation{Kind: "user-group-membership", Path: "demo/users/alice/groups/g2", Method: "PUT"}
	tests := []struct {
		name       string
		failingGET string
		desired    manifest.RelationshipOperation
		wantErr    bool
	}{
		{name: "unrelated organization", failingGET: members, desired: membership},
		{name: "unrelated kind for Alice", failingGET: roles, desired: membership},
		{name: "requested organization group members", failingGET: members, wantErr: true,
			desired: manifest.RelationshipOperation{Kind: "organization-group-member", Path: "demo/organizations/org-1/groups/g1/members/alice", Method: "PUT"}},
		{name: "requested realm roles", failingGET: roles, wantErr: true,
			desired: manifest.RelationshipOperation{Kind: "user-realm-role-mapping", Path: "demo/users/alice/role-mappings/realm", Method: "POST", Data: json.RawMessage(`[{"id":"a","name":"A"}]`)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var sawFailingGET bool
			var writes []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/admin/realms/demo/users":
					writeJSON(t, w, []map[string]interface{}{{"id": "alice", "username": "alice"}})
				case r.Method == http.MethodGet && r.URL.Path == "/admin/realms/demo/organizations":
					writeJSON(t, w, []map[string]interface{}{{"id": "org-1", "name": "org-1", "alias": "org-1"}})
				case r.Method == http.MethodGet && (r.URL.Path == "/admin/realms/demo/groups" || r.URL.Path == "/admin/realms/demo/organizations/org-1/groups"):
					writeJSON(t, w, []map[string]interface{}{{"id": "g1", "name": "g1"}})
				case r.Method == http.MethodGet && r.URL.Path == tt.failingGET:
					sawFailingGET = true
					http.Error(w, `{"errorMessage":"Group does not belong to the organization"}`, http.StatusBadRequest)
				case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/admin/realms/demo/"):
					writeJSON(t, w, []map[string]interface{}{})
				case r.Method != http.MethodGet:
					writes = append(writes, r.Method+" "+r.URL.Path)
					w.WriteHeader(http.StatusNoContent)
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.RequestURI())
				}
			}))
			defer server.Close()

			service := newServiceForTest(t, server.URL)
			report, err := service.Apply(context.Background(), nil, []manifest.RelationshipOperation{tt.desired}, manifest.ApplyOptions{Reconcile: true})
			assert.Equal(t, tt.wantErr, sawFailingGET, "GET %s", tt.failingGET)
			if tt.wantErr {
				assert.Empty(t, writes)
				require.Error(t, err)
				assert.NotZero(t, report.Failed)
				return
			}
			require.NoError(t, err)
			assert.Zero(t, report.Failed)
			assert.Equal(t, []string{"PUT /admin/realms/demo/users/alice/groups/g2"}, writes)
		})
	}
}

// shortcut limit under test: client role composites are not fetched, because
// the role index holds realm roles only.
func TestApplyReconcileSkipsClientRoleCompositeFetch(t *testing.T) {
	var composites []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/admin/realms/demo/clients":
			writeJSON(t, w, []map[string]interface{}{{"id": "c1", "clientId": "app"}})
		case r.Method == http.MethodGet && r.URL.Path == "/admin/realms/demo/roles":
			writeJSON(t, w, []map[string]interface{}{{"id": "r1", "name": "realm-role"}})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/admin/realms/demo/"):
			if strings.Contains(r.URL.Path, "/clients/") && strings.HasSuffix(r.URL.Path, "/composites") {
				composites = append(composites, r.URL.Path)
			}
			writeJSON(t, w, []map[string]interface{}{})
		case r.Method == http.MethodPut && r.URL.Path == "/admin/realms/demo/users/alice/groups/g2":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.RequestURI())
		}
	}))
	defer server.Close()

	service := newServiceForTest(t, server.URL)
	_, err := service.Apply(context.Background(), nil, []manifest.RelationshipOperation{{
		Kind:   "user-group-membership",
		Path:   "demo/users/alice/groups/g2",
		Method: "PUT",
	}}, manifest.ApplyOptions{Reconcile: true})
	require.NoError(t, err)
	assert.Empty(t, composites)
}

// For a bulk kind the DELETE must carry only the server items that the manifest
// does not list; the full server list would remove the items just added.
func TestApplyReconcileBulkDeletesOnlyItemsNotDesired(t *testing.T) {
	const mapping = "/admin/realms/demo/users/alice/role-mappings/realm"
	var writes []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/admin/realms/demo/users":
			writeJSON(t, w, []map[string]interface{}{{"id": "alice", "username": "alice"}})
		case r.Method == http.MethodGet && r.URL.Path == mapping:
			writeJSON(t, w, []map[string]interface{}{{"id": "id-a", "name": "A"}, {"id": "id-c", "name": "C"}})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/admin/realms/demo/"):
			writeJSON(t, w, []map[string]interface{}{})
		case (r.Method == http.MethodPost || r.Method == http.MethodDelete) && r.URL.Path == mapping:
			var items []map[string]interface{}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&items))
			names := make([]string, 0, len(items))
			for _, item := range items {
				names = append(names, item["name"].(string))
			}
			writes = append(writes, r.Method+" "+strings.Join(names, ","))
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.RequestURI())
		}
	}))
	defer server.Close()

	service := newServiceForTest(t, server.URL)
	report, err := service.Apply(context.Background(), nil, []manifest.RelationshipOperation{{
		Kind:   "user-realm-role-mapping",
		Path:   "demo/users/alice/role-mappings/realm",
		Method: "POST",
		Data:   json.RawMessage(`[{"id":"id-a","name":"A"},{"id":"id-b","name":"B"}]`),
	}}, manifest.ApplyOptions{Reconcile: true})
	require.NoError(t, err)
	assert.Zero(t, report.Failed)
	assert.Equal(t, []string{"POST A,B", "DELETE C"}, writes)
}
