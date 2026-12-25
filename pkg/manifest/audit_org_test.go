package manifest_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestAuditReconcileOrganizationMembers(t *testing.T) {
	const members = "demo/organizations/" + auditAlice + "/members"
	const old = members + "/" + auditOld
	for _, tc := range []struct {
		name                 string
		postStatus, failures int
		writes               []string
	}{
		{"failed replacement", http.StatusForbidden, 1, []string{"POST " + members}},
		{"remove once", http.StatusCreated, 0, []string{"POST " + members, "DELETE " + old}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var writes []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path := strings.TrimPrefix(r.URL.Path, "/admin/realms/")
				if r.Method != http.MethodGet {
					writes = append(writes, r.Method+" "+path)
					if r.Method == http.MethodPost {
						w.WriteHeader(tc.postStatus)
					} else {
						w.WriteHeader(http.StatusNoContent)
					}
					return
				}
				switch path {
				case "demo/organizations":
					writeJSON(t, w, []map[string]string{{"id": auditAlice, "name": "office"}})
				case members:
					writeJSON(t, w, []map[string]string{{"id": auditOld, "username": "old"}})
				default:
					writeJSON(t, w, []any{})
				}
			}))
			defer server.Close()

			service := newServiceForTest(t, server.URL)
			ops := []manifest.RelationshipOperation{
				{Path: members, Data: []byte(`"` + auditNew + `"`)},
				{Path: old, Delete: true},
			}
			report, err := service.Apply(t.Context(), nil, ops, manifest.ApplyOptions{Reconcile: true, ContinueOnError: true})
			require.NoError(t, err)
			require.Equal(t, tc.failures, report.Failed, "%v", report.Results)
			require.Equal(t, tc.writes, writes)
		})
	}
}
