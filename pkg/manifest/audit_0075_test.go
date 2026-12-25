package manifest_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestAudit0075ReconcileReadsOnlyRequestedRelationships(t *testing.T) {
	const groups = "demo/users/" + auditAlice + "/groups"
	const roles = "demo/users/" + auditAlice + "/role-mappings/realm"
	mappings := json.RawMessage(`[{"id":"a","name":"A"},{"id":"b","name":"B"}]`)
	keepNew := manifest.RelationshipOperation{Path: "demo/users/alice/groups/new"}
	wantMembership := []string{"GET " + groups, "DELETE " + auditGroups + auditOld}

	for _, tc := range []struct {
		name       string
		otherUsers int
		desired    manifest.RelationshipOperation
		want       []string
	}{
		{"one user", 0, keepNew, wantMembership},
		{"many users", 16, keepNew, wantMembership},
		{"explicit delete only", 16, manifest.RelationshipOperation{Path: auditGroups + auditNew, Delete: true}, []string{"DELETE " + auditGroups + auditNew}},
		{"unchanged bulk list", 16, manifest.RelationshipOperation{Kind: "user-realm-role-mapping", Path: roles, Method: "POST", Data: mappings}, []string{"GET " + roles}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			users := []map[string]string{{"id": auditAlice, "username": "alice"}}
			for i := range tc.otherUsers {
				name := fmt.Sprintf("other-%d", i)
				users = append(users, map[string]string{"id": name, "username": name})
			}
			var requests []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path := strings.TrimPrefix(r.URL.Path, "/admin/realms/")
				// Count owner collections and writes, not lookups that resolve names to IDs.
				if r.Method != http.MethodGet || strings.Count(path, "/") >= 3 {
					requests = append(requests, r.Method+" "+path)
				}
				if r.Method != http.MethodGet {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				switch path {
				case "demo/users":
					writeJSON(t, w, users)
				case "demo/groups", groups:
					writeJSON(t, w, []map[string]string{{"id": auditOld, "name": "old"}, {"id": auditNew, "name": "new"}})
				case roles:
					writeJSON(t, w, mappings)
				default:
					writeJSON(t, w, []any{})
				}
			}))
			defer server.Close()

			service := newServiceForTest(t, server.URL)
			report, err := service.Apply(t.Context(), nil, []manifest.RelationshipOperation{tc.desired}, manifest.ApplyOptions{Reconcile: true})
			require.NoError(t, err)
			assert.Zero(t, report.Failed)
			assert.Equal(t, tc.want, requests)
		})
	}
}
