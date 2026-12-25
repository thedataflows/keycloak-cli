package manifest_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestAudit0051FilterRelationshipOwners(t *testing.T) {
	server := newFakeKeycloak(t)
	service := newServiceForTest(t, server.URL())
	post := func(path string, body any) string {
		t.Helper()
		status, id := server.Seed("POST", path, body)
		require.Less(t, status, 300, "seed %s", path)
		return id
	}

	const realm = "/admin/realms/demo"
	post("/admin/realms", map[string]string{"realm": "demo"})
	appID := post(realm+"/clients", map[string]string{"clientId": "app"})
	apiID := post(realm+"/clients", map[string]string{"clientId": "api"})
	app, api := realm+"/clients/"+appID, realm+"/clients/"+apiID
	post(app+"/roles", map[string]string{"name": "viewer"})
	post(api+"/roles", map[string]string{"name": "writer"})
	post(app+"/scope-mappings/clients/"+apiID, server.Objects(api+"/roles"))
	post(api+"/scope-mappings/clients/"+appID, server.Objects(app+"/roles"))

	post(realm+"/roles", map[string]string{"name": "viewer"})
	viewer := server.Objects(realm + "/roles")
	require.Len(t, viewer, 1)
	post(realm+"/roles-by-id/"+viewer[0]["id"].(string)+"/composites", server.Objects(api+"/roles"))
	post(app+"/roles/viewer/composites", server.Objects(api+"/roles"))

	group := post(realm+"/groups", map[string]string{"name": "devs"})
	post(realm+"/groups/"+group+"/role-mappings/realm", viewer)
	org := post(realm+"/organizations", map[string]string{"name": "acme", "alias": "acme"})
	groups := realm + "/organizations/" + org + "/groups"
	orgGroup := post(groups, map[string]string{"name": "devs"})
	post(groups+"/"+orgGroup+"/children", map[string]string{"name": "team"})

	for _, tc := range []struct {
		name, resource, filter    string
		kind, path, forbiddenRead string
	}{
		{"client", "client", "app", "client-client-scope-mapping", "demo/clients/app/scope-mappings/clients/api", api + "/scope-mappings"},
		{"realm_role", "role", "viewer", "role-composite-mapping", "demo/roles-by-id/viewer/composites", app + "/roles/viewer/composites"},
		{"realm_group", "group", "devs", "group-realm-role-mapping", "demo/groups/devs/role-mappings/realm", groups + "/" + orgGroup + "/"},
		{"empty", "client", "missing", "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server.ResetRequests()
			report, err := service.Fetch(t.Context(), manifest.FetchQuery{
				Realm: "demo", Resources: tc.resource, Filter: tc.filter, Depth: 0, IncludeRelationships: true,
			})
			require.NoError(t, err)
			require.Empty(t, report.Failures)
			if tc.kind == "" {
				assert.Empty(t, report.Resources)
				assert.Empty(t, report.Relationships)
				return
			}
			require.Len(t, report.Resources, 1)
			assert.Equal(t, tc.filter, service.Spec().NameOf(report.Resources[0]))
			for _, req := range server.Requests() {
				if req.Method == "GET" {
					assert.NotContains(t, req.Path, tc.forbiddenRead)
				}
			}
			_, links := manifest.NormalizeExport(report)
			require.Len(t, links, 1, "got %v", relationshipKinds(links))
			assert.Equal(t, tc.kind, links[0].Kind)
			assert.Equal(t, tc.path, links[0].Path)
			if tc.resource == "client" {
				assert.JSONEq(t, `[{"name":"writer","clientRole":true,"client":"api"}]`, string(links[0].Data))
			}
		})
	}
}
