package manifest_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// TestAudit0050SubsetExportsResolveParentAndFieldReferences is the acceptance
// test of ISSUE 0050. A subset export must name the objects that its fields
// and parents refer to, also when those objects are not selected, and must not
// add them to the export. A failed realm read for such a name is a failure.
func TestAudit0050SubsetExportsResolveParentAndFieldReferences(t *testing.T) {
	const realm = "/admin/realms/demo"
	const sourceIDs = "00000000-0000-4000-8000-"
	seeder := func(t *testing.T, fk *fakeKeycloak) func(path string, body any) string {
		return func(path string, body any) string {
			t.Helper()
			status, id := fk.Seed(http.MethodPost, path, body)
			require.Less(t, status, 300, "seed %s", path)
			return id
		}
	}
	ldap := map[string]any{"name": "ldap", "providerId": "ldap", "providerType": "org.keycloak.storage.UserStorageProvider"}

	t.Run("federation link", func(t *testing.T) {
		tests := []struct {
			name      string
			resources string
			linked    bool
			// componentReads is the number of GETs of the component list.
			componentReads int
		}{
			// Positive control: the component is selected. Passes before the fix.
			{name: "control user and component at depth zero", resources: "user,component", linked: true, componentReads: 1},
			// Negative control: no link, so no component lookup.
			{name: "control user without link at depth zero", resources: "user", componentReads: 0},
			{name: "user alone at depth zero", resources: "user", linked: true, componentReads: 1},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				source := newFakeKeycloak(t)
				seed := seeder(t, source)
				seed("/admin/realms", map[string]any{"realm": "demo"})
				sourceLDAP := seed(realm+"/components", maps.Clone(ldap))
				for _, username := range []string{"alice", "bob"} {
					user := map[string]any{"username": username}
					if tt.linked {
						user["federationLink"] = sourceLDAP
					}
					seed(realm+"/users", user)
				}

				source.ResetRequests()
				fetched, err := newServiceForTest(t, source.URL()).Fetch(t.Context(), manifest.FetchQuery{Realm: "demo", Resources: tt.resources, FullRepresentation: true})
				require.NoError(t, err)
				require.Empty(t, fetched.Failures)
				reads := 0
				for _, request := range source.Requests() {
					if request.Method == http.MethodGet && request.Path == realm+"/components" {
						reads++
					}
				}
				assert.Equal(t, tt.componentReads, reads, "GETs of the component list, one for each type and realm")

				resources, relationships := manifest.NormalizeExport(fetched)
				users := 0
				for _, resource := range resources {
					switch resource.Type {
					case "user":
						users++
						if tt.linked {
							assert.Equal(t, "ldap", resource.Data["federationLink"], "user %v", resource.Data["username"])
						} else {
							assert.NotContains(t, resource.Data, "federationLink")
						}
					case "component":
						assert.Contains(t, tt.resources, "component", "a lookup-only component is not exported")
					}
				}
				assert.Equal(t, 2, users)
				data, err := json.Marshal(resources)
				require.NoError(t, err)
				assert.NotContains(t, string(data), sourceIDs, "the canonical export has no id of its server")

				// Replay on a server where the component has an other id.
				target, targetService := emptyServer(t)
				targetSeed := seeder(t, target)
				targetSeed("/admin/realms", map[string]any{"realm": "demo"})
				if tt.resources == "user" {
					targetSeed(realm+"/components", maps.Clone(ldap))
				}
				report, err := targetService.Apply(t.Context(), resources, relationships, manifest.ApplyOptions{ContinueOnError: true})
				require.NoError(t, err)
				assert.Empty(t, conformanceFailures(report))
				assert.Zero(t, conformanceActions(report)["warning"], "%+v", report.Results)
				if !tt.linked {
					return
				}
				var targetLDAP any
				for _, component := range target.Objects(realm + "/components") {
					if component["name"] == "ldap" {
						require.Nil(t, targetLDAP, "one ldap component on the target")
						targetLDAP = component["id"]
					}
				}
				require.NotNil(t, targetLDAP)
				require.NotEqual(t, sourceLDAP, targetLDAP, "the fixture needs differing component ids")
				targetUsers := target.Objects(realm + "/users")
				require.Len(t, targetUsers, 2)
				for _, user := range targetUsers {
					assert.Equal(t, targetLDAP, user["federationLink"], "user %v links the target component", user["username"])
				}
			})
		}
	})

	t.Run("parent names", func(t *testing.T) {
		source := newFakeKeycloak(t)
		seed := seeder(t, source)
		seed("/admin/realms", map[string]any{"realm": "demo"})
		app := seed(realm+"/clients", map[string]any{"clientId": "app"})
		scope := seed(realm+"/client-scopes", map[string]any{"name": "profile-x"})
		mapper := func(name string) map[string]any {
			return map[string]any{"name": name, "protocol": "openid-connect", "protocolMapper": "oidc-usermodel-attribute-mapper"}
		}
		seed(realm+"/clients/"+app+"/protocol-mappers/models", mapper("of-app"))
		seed(realm+"/client-scopes/"+scope+"/protocol-mappers/models", mapper("of-scope"))
		service := newServiceForTest(t, source.URL())
		parent := func(t *testing.T, resourceType, collection string) manifest.Resource {
			objects := source.Objects(realm + collection)
			require.Len(t, objects, 1)
			return manifest.Resource{Type: resourceType, Realm: "demo", Data: maps.Clone(objects[0])}
		}
		fetch := func(resources string) func(*testing.T) manifest.FetchReport {
			return func(t *testing.T) manifest.FetchReport {
				report, err := service.Fetch(t.Context(), manifest.FetchQuery{Realm: "demo", Resources: resources, FullRepresentation: true})
				require.NoError(t, err)
				return report
			}
		}
		children := func(resourceType, collection string) func(*testing.T) manifest.FetchReport {
			return func(t *testing.T) manifest.FetchReport {
				report, err := service.FetchChildren(t.Context(), parent(t, resourceType, collection), "protocolmapper", manifest.ChildFetchQuery{FullRepresentation: true})
				require.NoError(t, err)
				return report
			}
		}
		bothMappers := map[string][2]string{"of-app": {"clientUuid", "app"}, "of-scope": {"clientScopeId", "profile-x"}}
		tests := []struct {
			name  string
			fetch func(*testing.T) manifest.FetchReport
			// mappers gives, by mapper name, its parent field and parent name.
			mappers map[string][2]string
			parents bool // the parents are selected resources
		}{
			// Positive control: the parents are selected. Passes before the fix.
			{name: "control parents and mappers at depth zero", fetch: fetch("client,clientscope,protocolmapper"), mappers: bothMappers, parents: true},
			{name: "mappers only at depth zero", fetch: fetch("protocolmapper"), mappers: bothMappers},
			{name: "direct children of the client", fetch: children("client", "/clients"), mappers: map[string][2]string{"of-app": bothMappers["of-app"]}},
			{name: "direct children of the client scope", fetch: children("clientscope", "/client-scopes"), mappers: map[string][2]string{"of-scope": bothMappers["of-scope"]}},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				fetched := tt.fetch(t)
				require.Empty(t, fetched.Failures)
				resources, _ := manifest.NormalizeExport(fetched)
				got := map[string][2]string{}
				parents := 0
				for _, resource := range resources {
					if resource.Type != "protocolmapper" {
						parents++
						continue
					}
					name, _ := resource.Data["name"].(string)
					field := tt.mappers[name][0]
					value, _ := resource.Data[field].(string)
					got[name] = [2]string{field, value}
				}
				assert.Equal(t, tt.mappers, got, "each mapper names its parent")
				if tt.parents {
					assert.Equal(t, 2, parents)
				} else {
					assert.Zero(t, parents, "a lookup-only parent is not exported")
				}
				data, err := json.Marshal(resources)
				require.NoError(t, err)
				assert.NotContains(t, string(data), sourceIDs, "the canonical export has no id of its server")
			})
		}

		for _, tt := range []struct {
			collection, id, field, parentName string
		}{
			{"clients", app, "clientUuid", "app"},
			{"client-scopes", scope, "clientScopeId", "profile-x"},
		} {
			t.Run("mapper literals matching "+tt.field, func(t *testing.T) {
				data := mapper(tt.id)
				data["config"] = map[string]any{"claim.name": tt.id, "user.attribute": tt.id}
				seed(realm+"/"+tt.collection+"/"+tt.id+"/protocol-mappers/models", data)

				fetched, err := service.Fetch(t.Context(), manifest.FetchQuery{
					Realm: "demo", Resources: "protocolmapper", Filter: tt.id, FullRepresentation: true,
				})
				require.NoError(t, err)
				require.Empty(t, fetched.Failures)
				resources, _ := manifest.NormalizeExport(fetched)
				require.Len(t, resources, 1)
				require.Equal(t, "protocolmapper", resources[0].Type)
				got := resources[0].Data
				assert.Equal(t, tt.parentName, got[tt.field])
				assert.Equal(t, tt.id, got["name"], "the mapper name is not a parent reference")
				assert.Equal(t, data["config"], got["config"])
			})
		}
	})

	t.Run("realm lookup", func(t *testing.T) {
		for _, tt := range []struct {
			name string
			fail bool
		}{
			// Positive control: the realm read works, so the realm parent is removed.
			{name: "control realm read succeeds", fail: false},
			{name: "realm read fails with 500", fail: true},
		} {
			t.Run(tt.name, func(t *testing.T) {
				source := newFakeKeycloak(t)
				seed := seeder(t, source)
				seed("/admin/realms", map[string]any{"realm": "demo"})
				seed(realm+"/components", maps.Clone(ldap))
				var realmReads atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method == http.MethodGet && r.URL.Path == realm {
						realmReads.Add(1)
						if tt.fail {
							http.Error(w, "realm read failed", http.StatusInternalServerError)
							return
						}
					}
					source.serve(w, r)
				}))
				t.Cleanup(server.Close)

				fetched, err := newServiceForTest(t, server.URL).Fetch(t.Context(), manifest.FetchQuery{Realm: "demo", Resources: "component", FullRepresentation: true})
				require.NoError(t, err)
				require.Positive(t, realmReads.Load(), "the realm parent of the component needs a realm read")
				if !tt.fail {
					assert.Empty(t, fetched.Failures)
					resources, _ := manifest.NormalizeExport(fetched)
					require.Len(t, resources, 1)
					assert.NotContains(t, resources[0].Data, "parentId", "the realm parent is the default")
					return
				}
				require.NotEmpty(t, fetched.Failures, "a failed realm read is not a clean export")
				for _, failure := range fetched.Failures {
					assert.False(t, failure.NotFound, "%s", failure)
				}
			})
		}
	})
}
