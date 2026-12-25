package manifest_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"path"
	"sync"
	"testing"

	v3 "github.com/pb33f/libopenapi/datamodel/high/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// Issue 0062: an abstractpolicy selected by "collection: policy" or
// "collection: permission" is created, replayed and then changed. The other
// collection has an object with the same name and must stay untouched. The
// loaded spec decides the update: here it declares no item update under
// either route, so a changed setting must be reported as not supported,
// with no write and no duplicate create.
func TestAudit0062NamedAuthorizationCollectionUpdates(t *testing.T) {
	const (
		clientID  = "62620000-0000-4000-8000-000000000001"
		siblingID = "62620000-0000-4000-8000-000000000099"
	)
	spec := bundledSpec(t)
	resolver := spec.Resolver()
	list, err := resolver.ResolveResourceOperation("abstractpolicy", "client", http.MethodGet, kcapi.OperationCollection)
	require.NoError(t, err)
	templates := make(map[string]string)
	for _, route := range resolver.CollectionRoutes("abstractpolicy", list.Path) {
		templates[path.Base(route)] = route
	}
	require.Contains(t, templates, "policy")
	require.Contains(t, templates, "permission")
	params := map[string]string{spec.RealmParam(): "demo", "client-uuid": clientID}

	for _, tc := range []struct{ collection, other string }{
		{collection: "policy", other: "permission"},
		{collection: "permission", other: "policy"},
	} {
		t.Run(tc.collection, func(t *testing.T) {
			// Item updates that the spec declares under this route.
			var updates []string
			spec.ForEachOperation(func(p, method string, _ *v3.Operation, _ *v3.PathItem) {
				if (method == http.MethodPut || method == http.MethodPatch) && path.Dir(p) == templates[tc.collection] {
					updates = append(updates, method+" "+p)
				}
			})
			require.Empty(t, updates, "the spec now declares an item update: assert that the change reaches the matched ID")

			selected := kcapi.RenderPath(templates[tc.collection], params)
			sibling := kcapi.RenderPath(templates[tc.other], params)
			require.NotContains(t, selected+sibling, "{")
			var mu sync.Mutex
			var writes []string
			store := map[string][]map[string]any{
				selected: {},
				sibling:  {{"id": siblingID, "name": "shared", "type": "role"}},
			}
			client := map[string]any{"id": clientID, "clientId": "app", "authorizationServicesEnabled": true}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				if r.Method != http.MethodGet {
					writes = append(writes, r.Method+" "+r.URL.Path)
					if r.Method != http.MethodPost || r.URL.Path != selected {
						http.Error(w, "route not declared", http.StatusMethodNotAllowed)
						return
					}
					// The declared create body is a JSON string with the representation.
					var raw json.RawMessage
					var text string
					var item map[string]any
					if json.NewDecoder(r.Body).Decode(&raw) == nil && json.Unmarshal(raw, &text) == nil {
						_ = json.Unmarshal([]byte(text), &item)
					}
					if item == nil {
						http.Error(w, "bad body", http.StatusBadRequest)
						return
					}
					item["id"] = fmt.Sprintf("62620000-0000-4000-8000-%012d", len(store[selected])+2)
					store[selected] = append(store[selected], item)
					w.Header().Set("Location", selected+"/"+item["id"].(string))
					w.WriteHeader(http.StatusCreated)
					return
				}
				switch r.URL.Path {
				case "/admin/realms/demo/clients":
					writeJSON(t, w, []map[string]any{client})
				case "/admin/realms/demo/clients/" + clientID:
					writeJSON(t, w, client)
				case selected, sibling:
					writeJSON(t, w, store[r.URL.Path])
				default:
					writeJSON(t, w, []any{})
				}
			}))
			defer server.Close()
			service := newServiceForTest(t, server.URL)

			// Derive the manifest object from the fetched same-name sibling.
			fetched, err := service.Fetch(t.Context(), manifest.FetchQuery{Realm: "demo", Resources: "client", Depth: 1})
			require.NoError(t, err)
			require.Empty(t, fetched.Failures)
			var base manifest.Resource
			for _, resource := range fetched.Resources {
				if resource.Type == "abstractpolicy" && resource.Collection == tc.other {
					base = resource
				}
			}
			require.Equal(t, "shared", base.Data["name"], "fetched sibling in %s", tc.other)
			desired := func(description string) manifest.Resource {
				resource := base
				resource.Collection = tc.collection
				resource.Data = maps.Clone(base.Data)
				delete(resource.Data, "id")
				resource.Data["description"] = description
				return resource
			}

			for _, step := range []struct {
				name, description, action string
				writes                    []string
			}{
				// Positive control: the same name in the other collection does not match.
				{name: "create", description: "v1", action: "created", writes: []string{"POST " + selected}},
				// Positive control: a replay of the same settings writes nothing.
				{name: "unchanged replay", description: "v1", action: "unchanged"},
				// The bug: lookup matches, then apply tries a PUT the route does not declare.
				{name: "changed setting", description: "v2", action: "not-supported"},
			} {
				if !t.Run(step.name, func(t *testing.T) {
					mu.Lock()
					writes = nil
					mu.Unlock()
					report, err := service.Apply(t.Context(), []manifest.Resource{desired(step.description)}, nil, manifest.ApplyOptions{ContinueOnError: true})
					require.NoError(t, err)
					var got []manifest.ApplyResult
					for _, result := range report.Results {
						if result.Resource == "abstractpolicy" {
							got = append(got, result)
						}
					}
					require.Len(t, got, 1)
					assert.Equal(t, step.action, got[0].Action, "result: %+v", got[0])
					mu.Lock()
					defer mu.Unlock()
					assert.Equal(t, step.writes, writes, "never write an undeclared route or a duplicate")
					require.Len(t, store[selected], 1, "one object in %s", tc.collection)
					assert.Equal(t, "v1", store[selected][0]["description"])
					assert.Equal(t, []map[string]any{{"id": siblingID, "name": "shared", "type": "role"}}, store[sibling], "same-name sibling in %s", tc.other)
				}) {
					return
				}
			}
		})
	}
}
