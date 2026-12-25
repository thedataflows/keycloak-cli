package manifest_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestAudit0045VerifyMembershipBeforeSuccess(t *testing.T) {
	const target = auditGroups + auditNew
	for _, mode := range []struct {
		name      string
		reconcile bool
	}{
		{"ordinary", false},
		{"reconcile", true},
	} {
		for _, tc := range []struct {
			name         string
			lookupFails  bool
			putStatus    int
			recheckFails bool
			member       string
			action       string
		}{
			{name: "shared lookup fails", lookupFails: true, putStatus: 204, action: "failed"},
			{name: "empty lookup", putStatus: 204, action: "applied"},
			{name: "conflict still empty", putStatus: 409, action: "failed"},
			{name: "conflict with other membership", putStatus: 409, member: auditOld, action: "failed"},
			{name: "conflict verification fails", putStatus: 409, recheckFails: true, action: "failed"},
			{name: "conflict confirms membership", putStatus: 409, member: auditNew, action: "unchanged"},
		} {
			t.Run(mode.name+"/"+tc.name, func(t *testing.T) {
				var mu sync.Mutex
				var writes []string
				var lookedUp, rechecked bool
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					mu.Lock()
					defer mu.Unlock()
					path := strings.TrimPrefix(r.URL.Path, "/admin/realms/")
					switch {
					case r.Method != http.MethodGet:
						writes = append(writes, r.Method+" "+path)
						w.WriteHeader(tc.putStatus)
					case path == "demo/users":
						writeJSON(t, w, []map[string]string{{"id": auditAlice, "username": "alice"}})
					case path+"/" == auditGroups:
						if len(writes) == 0 {
							lookedUp = true
						} else {
							rechecked = true
						}
						switch {
						case tc.lookupFails || (rechecked && tc.recheckFails):
							http.Error(w, "groups unavailable", http.StatusInternalServerError)
						case rechecked && tc.member != "":
							writeJSON(t, w, []map[string]string{{"id": tc.member}})
						default:
							writeJSON(t, w, []any{})
						}
					default:
						writeJSON(t, w, []any{})
					}
				}))
				defer server.Close()

				links := []manifest.RelationshipOperation{{Path: target}}
				want := []string{"PUT " + target}
				if tc.lookupFails {
					links = append(links, manifest.RelationshipOperation{Path: auditGroups + auditOld})
					want = append(want, "PUT "+auditGroups+auditOld)
				}
				options := manifest.ApplyOptions{Reconcile: mode.reconcile, ContinueOnError: tc.lookupFails}
				report, err := newServiceForTest(t, server.URL).Apply(t.Context(), nil, links, options)
				mu.Lock()
				defer mu.Unlock()
				assert.True(t, lookedUp, "expected a membership lookup before any write")
				if tc.lookupFails {
					assert.Empty(t, writes)
				} else {
					assert.Equal(t, want, writes)
				}
				if tc.putStatus == http.StatusConflict {
					assert.True(t, rechecked, "expected a fresh membership lookup after 409")
				}
				if tc.action == "failed" && !options.ContinueOnError {
					assert.Error(t, err)
				} else {
					require.NoError(t, err)
				}
				if tc.action == "failed" {
					assert.Equal(t, len(report.Results), report.Failed)
				} else {
					assert.Zero(t, report.Failed)
				}
				var names []string
				for _, result := range report.Results {
					assert.Equal(t, tc.action, result.Action, result.Name)
					assert.Equal(t, tc.action == "failed", result.Error != "", result.Name)
					// Reconciliation can also report the collection failure without a link name.
					if mode.reconcile && tc.lookupFails && result.Name == "" {
						continue
					}
					names = append(names, result.Name)
				}
				assert.ElementsMatch(t, want, names)
			})
		}
	}
}
