package manifest_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// Issue 0061: a delete run keeps the built-in client "account", so it must
// delete the listed link of that client. Each successful relationship
// removal reports "deleted", each 404 "not-found"; an addition stays "applied".
func TestAudit0061RetainedRelationshipDeletes(t *testing.T) {
	const (
		account = "61616161-0000-4000-8000-000000000001"
		myApp   = "61616161-0000-4000-8000-000000000002"
		oldID   = "61616161-0000-4000-8000-000000000003"
		newID   = "61616161-0000-4000-8000-000000000004"
	)
	accountScopes := "demo/clients/" + account + "/default-client-scopes"
	retainedLink := accountScopes + "/" + oldID
	addedLink := accountScopes + "/" + newID
	ownedLink := "demo/clients/" + myApp + "/default-client-scopes/" + oldID
	clients := []map[string]string{{"id": account, "clientId": "account"}, {"id": myApp, "clientId": "my-app"}}

	for _, status := range []struct {
		name, action string
		code         int
	}{
		{"204", "deleted", http.StatusNoContent},
		{"404", "not-found", http.StatusNotFound},
	} {
		for _, tc := range []struct {
			name      string
			resources []manifest.Resource
			links     []manifest.RelationshipOperation
			options   manifest.ApplyOptions
			writes    []string
			want      map[string]string
		}{
			{
				name: "global",
				resources: []manifest.Resource{
					{Type: "client", Realm: "demo", Data: map[string]any{"id": account, "clientId": "account"}},
					{Type: "client", Realm: "demo", Data: map[string]any{"id": myApp, "clientId": "my-app"}},
				},
				links:   []manifest.RelationshipOperation{{Path: retainedLink}, {Path: ownedLink}},
				options: manifest.ApplyOptions{Delete: true},
				// The link of the retained client goes first; the link of my-app goes with my-app.
				writes: []string{"DELETE " + retainedLink, "DELETE demo/clients/" + myApp},
				want: map[string]string{
					"DELETE " + retainedLink: status.action,
					"DELETE " + ownedLink:    "skipped",
					"account":                "skipped",
					"my-app":                 "deleted",
				},
			},
			{
				name:   "explicit",
				links:  []manifest.RelationshipOperation{{Path: retainedLink, Delete: true}, {Path: addedLink}},
				writes: []string{"DELETE " + retainedLink, "PUT " + addedLink},
				want:   map[string]string{"DELETE " + retainedLink: status.action, "PUT " + addedLink: "applied"},
			},
			{
				name:    "reconcile",
				links:   []manifest.RelationshipOperation{{Path: addedLink}},
				options: manifest.ApplyOptions{Reconcile: true},
				writes:  []string{"PUT " + addedLink, "DELETE " + retainedLink},
				want:    map[string]string{"PUT " + addedLink: "applied", "DELETE " + retainedLink: status.action},
			},
		} {
			t.Run(tc.name+"/"+status.name, func(t *testing.T) {
				var writes []string
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					path := strings.TrimPrefix(r.URL.Path, "/admin/realms/")
					if r.Method != http.MethodGet {
						writes = append(writes, r.Method+" "+path)
						if r.Method == http.MethodDelete && strings.Contains(path, "/default-client-scopes/") {
							w.WriteHeader(status.code)
						} else {
							w.WriteHeader(http.StatusNoContent)
						}
						return
					}
					switch path {
					case "demo/clients":
						writeJSON(t, w, clients)
					case "demo/clients/" + account:
						writeJSON(t, w, clients[0])
					case "demo/clients/" + myApp:
						writeJSON(t, w, clients[1])
					case "demo/client-scopes":
						writeJSON(t, w, []map[string]string{{"id": oldID, "name": "old"}, {"id": newID, "name": "new"}})
					case accountScopes:
						writeJSON(t, w, []map[string]string{{"id": oldID, "name": "old"}})
					default:
						writeJSON(t, w, []any{})
					}
				}))
				defer server.Close()

				report, err := newServiceForTest(t, server.URL).Apply(t.Context(), tc.resources, tc.links, tc.options)
				require.NoError(t, err)
				assert.Zero(t, report.Failed)
				assert.Equal(t, tc.writes, writes)
				got := make(map[string]string)
				for _, result := range report.Results {
					if result.Action != "warning" {
						got[result.Name] = result.Action
					}
				}
				assert.Equal(t, tc.want, got)
			})
		}
	}
}
