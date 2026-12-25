package manifest_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestADR0004ClientDepthAuthorizationCollections(t *testing.T) {
	// Both paths list AbstractPolicyRepresentation but declare a string POST body.
	const clients = "/admin/realms/demo/clients"
	const authz = clients + "/c1/authz/resource-server/"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET " + clients:
			writeJSON(t, w, []map[string]any{{"id": "c1", "clientId": "app", "authorizationServicesEnabled": true}})
		case "GET " + authz + "policy":
			writeJSON(t, w, []map[string]string{{"name": "policy-a", "type": "role"}})
		case "GET " + authz + "permission":
			writeJSON(t, w, []map[string]string{{"name": "permission-a", "type": "scope"}})
		default:
			writeJSON(t, w, []any{})
		}
	}))
	defer server.Close()

	report, err := newServiceForTest(t, server.URL).Fetch(t.Context(), manifest.FetchQuery{
		Realm: "demo", Resources: "client", Depth: 1,
	})
	require.NoError(t, err)
	require.Empty(t, report.Failures)
	var got []string
	for _, resource := range report.Resources {
		if resource.Type == "abstractpolicy" {
			require.Equal(t, "client", resource.ParentType)
			require.Equal(t, resource.Collection+"-a", resource.Data["name"])
			got = append(got, resource.Collection)
		}
	}
	require.ElementsMatch(t, []string{"policy", "permission"}, got)
}

func TestADR0003FilteredUserDepthDoesNotRelistUsers(t *testing.T) {
	const users = "/admin/realms/demo/users"
	fk := newFakeKeycloak(t)
	status, _ := fk.Seed(http.MethodPost, "/admin/realms", map[string]any{"realm": "demo"})
	require.Equal(t, http.StatusCreated, status)
	status, id := fk.Seed(http.MethodPost, users, map[string]any{"username": "alice"})
	require.Equal(t, http.StatusCreated, status)
	require.NotEmpty(t, id)

	report, err := newServiceForTest(t, fk.URL()).Fetch(t.Context(), manifest.FetchQuery{
		Realm: "demo", Resources: "user", Search: "alice", Filter: "alice", Depth: 1,
	})
	require.NoError(t, err)
	require.Empty(t, report.Failures)
	require.Len(t, report.Resources, 1)
	require.Equal(t, id, report.Resources[0].Data["id"])

	// The returned UUID is already in the result. It is not a missing reference.
	var queries []string
	for _, req := range fk.Requests() {
		if req.Method == http.MethodGet && req.Path == users {
			queries = append(queries, req.Query)
		}
	}
	require.Len(t, queries, 1, "unexpected user collection reads: %v", queries)
	require.Contains(t, queries[0], "search=alice")
}
