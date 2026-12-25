package manifest_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestAudit0042OnlyDeclaredReferences(t *testing.T) {
	t.Run("flow_bindings", func(t *testing.T) {
		const source = "client-flow-id"
		fk := newFakeKeycloak(t)
		service := newServiceForTest(t, fk.URL())
		realms := []string{"east", "west"}
		var resources []manifest.Resource
		for _, realm := range realms {
			status, _ := fk.Seed("POST", "/admin/realms", map[string]any{"realm": realm})
			require.Equal(t, 201, status)
			resources = append(resources,
				manifest.Resource{Type: "authenticationflow", Realm: realm, Data: map[string]any{
					"id": source, "alias": "login", "providerId": "basic-flow",
				}},
				manifest.Resource{Type: "client", Realm: realm, Data: map[string]any{
					"clientId": "app", "description": source, "attributes": map[string]any{"note": source},
					"authenticationFlowBindingOverrides": map[string]any{"browser": source},
				}},
			)
		}

		report, err := service.Apply(t.Context(), resources, nil, manifest.ApplyOptions{})
		require.NoError(t, err)
		require.Zero(t, report.Failed)
		for _, realm := range realms {
			base := "/admin/realms/" + realm
			flows := fk.Objects(base + "/authentication/flows")
			clients := fk.Objects(base + "/clients")
			require.Len(t, flows, 1, realm)
			require.Len(t, clients, 1, realm)
			assert.Equal(t, map[string]any{"browser": flows[0]["id"]}, clients[0]["authenticationFlowBindingOverrides"], realm)
			assert.Equal(t, source, clients[0]["description"], realm)
			assert.Equal(t, map[string]any{"note": source}, clients[0]["attributes"], realm)
		}

		fk.ResetRequests()
		report, err = service.Apply(t.Context(), resources, nil, manifest.ApplyOptions{})
		require.NoError(t, err)
		assert.Zero(t, report.Failed)
		assert.Empty(t, fk.Writes())
	})

	const roleID = "source-role"
	for _, tc := range []struct{ name, realm, userID, roleName string }{
		{"distinct_ids", "demo", "source-user", "reader"},
		{"literal_label", "demo", "source-user", roleID},
		{"literal_realm", "source-user", "source-user", "reader"},
		{"same_id_across_types", "demo", roleID, "reader"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fk := newFakeKeycloak(t)
			service := newServiceForTest(t, fk.URL())
			status, _ := fk.Seed("POST", "/admin/realms", map[string]any{"realm": tc.realm})
			require.Equal(t, 201, status)
			resources := []manifest.Resource{
				{Type: "user", Realm: tc.realm, Data: map[string]any{"id": tc.userID, "username": "alice"}},
				{Type: "role", Realm: tc.realm, Data: map[string]any{"id": roleID, "name": tc.roleName}},
			}
			body, err := json.Marshal([]map[string]string{{"id": roleID, "name": tc.roleName}})
			require.NoError(t, err)
			links := []manifest.RelationshipOperation{{
				Kind: "user-realm-role-mapping",
				Path: tc.realm + "/users/" + tc.userID + "/role-mappings/realm",
				Data: body,
			}}

			report, err := service.Apply(t.Context(), resources, links, manifest.ApplyOptions{})
			assert.NoError(t, err)
			assert.Zero(t, report.Failed)
			base := "/admin/realms/" + tc.realm
			users, roles := fk.Objects(base+"/users"), fk.Objects(base+"/roles")
			require.Len(t, users, 1)
			require.Len(t, roles, 1)
			i := conformanceCreateIndex(fk, "/role-mappings/realm", "")
			require.GreaterOrEqual(t, i, 0, "writes: %v", fk.Writes())
			request := fk.Requests()[i]
			assert.Equal(t, base+"/users/"+users[0]["id"].(string)+"/role-mappings/realm", request.Path)
			var payload []map[string]any
			require.NoError(t, json.Unmarshal([]byte(request.Body), &payload))
			require.Len(t, payload, 1)
			assert.Equal(t, roles[0]["id"], payload[0]["id"])
			assert.Equal(t, tc.roleName, payload[0]["name"])

			fk.ResetRequests()
			report, err = service.Apply(t.Context(), resources, links, manifest.ApplyOptions{})
			require.NoError(t, err)
			assert.Zero(t, report.Failed)
			assert.Empty(t, fk.Writes())
		})
	}
}

func TestAudit0042RoleMappingNameCollisions(t *testing.T) {
	const base = "/admin/realms/demo"
	for _, tc := range []struct {
		name, payload, wantRole string
		clientRole              bool
	}{
		{"role_name", `[{"name":"reader"}]`, "reader", false},
		{"explicit_id", `[{"id":"reader","name":"admin"}]`, "admin", false},
		{"client_name", `[{"name":"reader","clientRole":true,"client":"app"}]`, "reader", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fk := newFakeKeycloak(t)
			service := newServiceForTest(t, fk.URL())
			status, _ := fk.Seed("POST", "/admin/realms", map[string]any{"realm": "demo"})
			require.Equal(t, 201, status)
			status, userID := fk.Seed("POST", base+"/users", map[string]any{"username": "alice"})
			require.Equal(t, 201, status)
			path := "demo/users/" + userID + "/role-mappings/"
			link := manifest.RelationshipOperation{Kind: "user-realm-role-mapping", Path: path + "realm", Data: json.RawMessage(tc.payload)}
			resources := []manifest.Resource{
				{Type: "role", Realm: "demo", Data: map[string]any{"id": "source-reader", "name": "reader"}},
				{Type: "role", Realm: "demo", Data: map[string]any{"id": "reader", "name": "admin"}},
			}
			if tc.clientRole {
				link.Kind, link.Path = "user-client-role-mapping", path+"clients/source-app"
				resources = []manifest.Resource{
					{Type: "client", Realm: "demo", Data: map[string]any{"id": "source-app", "clientId": "app"}},
					{Type: "client", Realm: "demo", Data: map[string]any{"id": "app", "clientId": "other"}},
					{Type: "role", Realm: "demo", ParentType: "client", Data: map[string]any{"name": "reader", "clientUuid": "source-app"}},
					{Type: "role", Realm: "demo", ParentType: "client", Data: map[string]any{"name": "reader", "clientUuid": "other"}},
				}
			}

			links := []manifest.RelationshipOperation{link}
			report, err := service.Apply(t.Context(), resources, links, manifest.ApplyOptions{})
			require.NoError(t, err)
			require.Zero(t, report.Failed)
			idFor := func(collection, field, name string) string {
				t.Helper()
				for _, obj := range fk.Objects(base + collection) {
					if obj[field] == name {
						return obj["id"].(string)
					}
				}
				t.Fatalf("no %s %q in %s", field, name, collection)
				return ""
			}
			roles, suffix := "/roles", "/role-mappings/realm"
			var owner string
			if tc.clientRole {
				owner = idFor("/clients", "clientId", "app")
				roles, suffix = "/clients/"+owner+"/roles", "/role-mappings/clients/"+owner
			}
			i := conformanceCreateIndex(fk, suffix, "")
			require.GreaterOrEqual(t, i, 0, "writes: %v", fk.Writes())
			var payload []map[string]any
			require.NoError(t, json.Unmarshal([]byte(fk.Requests()[i].Body), &payload))
			require.Len(t, payload, 1)
			assert.Equal(t, idFor(roles, "name", tc.wantRole), payload[0]["id"])
			assert.Equal(t, tc.wantRole, payload[0]["name"])
			if tc.clientRole {
				assert.Equal(t, owner, payload[0]["containerId"])
			}

			fk.ResetRequests()
			report, err = service.Apply(t.Context(), resources, links, manifest.ApplyOptions{})
			require.NoError(t, err)
			assert.Zero(t, report.Failed)
			assert.Empty(t, fk.Writes())
		})
	}
}
