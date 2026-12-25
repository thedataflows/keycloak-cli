package cmd

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestAuditCompareRejectsFailedMembershipRead(t *testing.T) {
	const failed = "/admin/realms/demo/users/u2/groups"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/admin/realms/demo/users":
			writeCompareJSON(t, w, []map[string]any{{"id": "u1", "username": "alice"}, {"id": "u2", "username": "bob"}})
		case "/admin/realms/demo/groups", "/admin/realms/demo/users/u1/groups":
			writeCompareJSON(t, w, []map[string]any{{"id": "g1", "name": "devs"}})
		case failed:
			http.Error(w, "cannot list groups", http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	cli := testCLI(t, server.URL)
	input := writeTestFile(t, "memberships.json", `{
 "resources":[
 {"type":"user","realm":"demo","data":{"username":"alice"}},
 {"type":"user","realm":"demo","data":{"username":"bob"}},
 {"type":"group","realm":"demo","data":{"name":"devs"}}
 ],
 "relationships":[{"kind":"user-group-membership","method":"PUT","path":"demo/users/alice/groups/devs"}]
 }`)
	svc, err := cli.adminClient()
	require.NoError(t, err)
	loaded, err := manifest.LoadPaths(svc.Spec(), []string{input})
	require.NoError(t, err)
	report, err := svc.Compare(t.Context(), "demo", loaded.Resources, loaded.Relationships)
	assert.False(t, report.Match)
	assert.ErrorContains(t, err, "500")
	cmd := &CompareCmd{InputFiles: []string{input}, Realm: "demo", Format: "json", Output: filepath.Join(t.TempDir(), "report.json")}
	err = cmd.Run(nil, cli)
	assert.ErrorContains(t, err, "users/u2/groups")
	assert.ErrorContains(t, err, "500")
}
