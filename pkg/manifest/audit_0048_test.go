package manifest_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// TestAudit0048SameNameRolesKeepTheirParents is the acceptance test of ISSUE
// 0048: the realm and two clients each have a role with the same name. A
// depth fetch must export each role one time with its own parent, and the
// canonical export must replay all roles and all three user role mappings on
// an empty server. The cases change the order of the clients and of the
// requested types, so each parent is reached first one time.
//
// The ownID cases rename the role of the first client to its own server id,
// and give that name to the other roles. A key without the parent then
// matches the realm role of the same name.
func TestAudit0048SameNameRolesKeepTheirParents(t *testing.T) {
	const realm = "/admin/realms/demo"
	tests := []struct {
		name      string
		clients   []string // seed order, which is the list order of the fake
		realmRole bool
		resources string
		roleName  func(scope string) string
		ownID     bool // the role of the first client has its own id as name
	}{
		{
			// Positive control: no name is shared, so the duplicate key cannot
			// drop a role. This case passes before the fix.
			name: "distinct names control", clients: []string{"alpha", "beta"}, realmRole: true,
			resources: "user,client,role", roleName: func(scope string) string { return "reader-" + scope },
		},
		{
			name: "realm and clients alpha then beta", clients: []string{"alpha", "beta"}, realmRole: true,
			resources: "user,client,role", roleName: func(string) string { return "reader" },
		},
		{
			name: "realm and clients beta then alpha", clients: []string{"beta", "alpha"}, realmRole: true,
			resources: "user,role,client", roleName: func(string) string { return "reader" },
		},
		{
			name: "clients alpha then beta", clients: []string{"alpha", "beta"},
			resources: "user,client,role", roleName: func(string) string { return "reader" },
		},
		{
			name: "clients beta then alpha", clients: []string{"beta", "alpha"},
			resources: "user,role,client", roleName: func(string) string { return "reader" },
		},
		{
			// Positive control on the current source: only client roles, so
			// the second client role keeps its parent in the key.
			name: "own id clients alpha then beta", clients: []string{"alpha", "beta"}, ownID: true,
			resources: "user,client,role", roleName: func(string) string { return "reader" },
		},
		{
			name: "own id realm and clients alpha then beta", clients: []string{"alpha", "beta"}, realmRole: true, ownID: true,
			resources: "user,client,role", roleName: func(string) string { return "reader" },
		},
		{
			name: "own id realm and clients alpha then beta, roles first", clients: []string{"alpha", "beta"}, realmRole: true, ownID: true,
			resources: "user,role,client", roleName: func(string) string { return "reader" },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := newFakeKeycloak(t)
			seed := func(method, path string, body any) string {
				t.Helper()
				status, id := source.Seed(method, path, body)
				require.Less(t, status, 300, "seed %s %s", method, path)
				return id
			}
			seed("POST", "/admin/realms", map[string]any{"realm": "demo"})
			user := seed("POST", realm+"/users", map[string]any{"username": "alice"})
			// Each role has its scope as description, so a role with the wrong
			// parent does not match.
			var wantRoles, wantMappings []string
			sharedName := "" // with ownID: the server id of the first client role
			roleName := func(scope string) string {
				if sharedName != "" {
					return sharedName
				}
				return tt.roleName(scope)
			}
			for i, clientID := range tt.clients {
				name := roleName(clientID)
				id := seed("POST", realm+"/clients", map[string]any{"clientId": clientID})
				seed("POST", realm+"/clients/"+id+"/roles", map[string]any{"name": name, "description": clientID})
				role := source.Objects(realm + "/clients/" + id + "/roles")[0]
				if tt.ownID && i == 0 {
					sharedName = role["id"].(string)
					seed("PUT", realm+"/clients/"+id+"/roles/"+name, map[string]any{"name": sharedName, "description": clientID})
					name = sharedName
					require.Equal(t, role["id"], source.Objects(realm + "/clients/" + id + "/roles")[0]["name"], "role name is its own id")
				}
				seed("POST", realm+"/users/"+user+"/role-mappings/clients/"+id, []any{map[string]any{"id": role["id"], "name": name}})
				wantRoles = append(wantRoles, "client "+clientID+"/"+name+"="+clientID)
				wantMappings = append(wantMappings, "demo/users/alice/role-mappings/clients/"+clientID+":"+name)
			}
			if tt.realmRole {
				name := roleName("realm")
				seed("POST", realm+"/roles", map[string]any{"name": name, "description": "realm"})
				role := source.Objects(realm + "/roles")[0]
				seed("POST", realm+"/users/"+user+"/role-mappings/realm", []any{map[string]any{"id": role["id"], "name": name}})
				wantRoles = append(wantRoles, "realm/"+name+"="+"realm")
				wantMappings = append(wantMappings, "demo/users/alice/role-mappings/realm:"+name)
			}
			query := manifest.FetchQuery{Realm: "demo", Resources: tt.resources, IncludeRelationships: true, FullRepresentation: true, Depth: 1}

			// Traversal: each role one time, with its own parent.
			sourceService := newServiceForTest(t, source.URL())
			fetched, err := sourceService.Fetch(t.Context(), query)
			require.NoError(t, err)
			require.Empty(t, fetched.Failures)
			names := audit0048Names(source, realm)
			assert.ElementsMatch(t, wantRoles, audit0048Roles(fetched.Resources, names), "fetched roles")
			if tt.ownID {
				// A role name in the form of a server id is not portable; the
				// replay of ISSUE 0048 uses the cases above.
				return
			}

			// Canonical export: the same roles and the three mappings.
			resources, links := manifest.NormalizeExport(fetched)
			assert.ElementsMatch(t, wantRoles, audit0048Roles(resources, names), "canonical roles")
			assert.ElementsMatch(t, wantMappings, audit0048Mappings(t, links, names), "canonical mappings")

			// Replay on an empty server, then export that server again.
			target, targetService := emptyServer(t)
			target.Seed("POST", "/admin/realms", map[string]any{"realm": "demo"})
			report, err := targetService.Apply(t.Context(), resources, links, manifest.ApplyOptions{ContinueOnError: true})
			require.NoError(t, err)
			assert.Empty(t, conformanceFailures(report))
			replayed, err := targetService.Fetch(t.Context(), query)
			require.NoError(t, err)
			require.Empty(t, replayed.Failures)
			targetNames := audit0048Names(target, realm)
			againResources, againLinks := manifest.NormalizeExport(replayed)
			assert.ElementsMatch(t, wantRoles, audit0048Roles(againResources, targetNames), "replayed roles")
			assert.ElementsMatch(t, wantMappings, audit0048Mappings(t, againLinks, targetNames), "replayed mappings")
		})
	}
}

// audit0048Names maps the server ids of the clients and users to their names,
// so raw and canonical exports give the same scope text.
func audit0048Names(fk *fakeKeycloak, realm string) map[string]string {
	names := map[string]string{}
	for _, client := range fk.Objects(realm + "/clients") {
		names[client["id"].(string)] = client["clientId"].(string)
	}
	for _, user := range fk.Objects(realm + "/users") {
		names[user["id"].(string)] = user["username"].(string)
	}
	return names
}

func audit0048Name(names map[string]string, value string) string {
	if name, ok := names[value]; ok {
		return name
	}
	return value
}

// audit0048Roles gives "scope/name=description" for each fixture role: its
// description is its scope.
func audit0048Roles(resources []manifest.Resource, names map[string]string) []string {
	var roles []string
	for _, r := range resources {
		name, _ := r.Data["name"].(string)
		description, _ := r.Data["description"].(string)
		if r.Type != "role" || !slices.Contains([]string{"realm", "alpha", "beta"}, description) {
			continue
		}
		scope := "realm"
		if r.ParentType == "client" {
			parent, _ := r.Data["clientUuid"].(string)
			scope = "client " + audit0048Name(names, parent)
		}
		roles = append(roles, scope+"/"+name+"="+description)
	}
	return roles
}

// audit0048Mappings gives "path:role" for each user role mapping, with ids in
// the path replaced by names.
func audit0048Mappings(t *testing.T, links []manifest.RelationshipOperation, names map[string]string) []string {
	t.Helper()
	var mappings []string
	for _, link := range links {
		if link.Kind != "user-realm-role-mapping" && link.Kind != "user-client-role-mapping" {
			continue
		}
		segments := strings.Split(link.Path, "/")
		for i, segment := range segments {
			segments[i] = audit0048Name(names, segment)
		}
		var roles []map[string]any
		require.NoError(t, json.Unmarshal(link.Data, &roles), "data of %s", link.Path)
		for _, role := range roles {
			name, _ := role["name"].(string)
			mappings = append(mappings, strings.Join(segments, "/")+":"+name)
		}
	}
	return mappings
}
