package manifest_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// Fixture ids for ISSUE 0052. The same flow id exists in realm a and realm b.
const (
	audit0052SharedFlow  = "11111111-1111-4111-8111-111111111111"
	audit0052EarlyFlow   = "22222222-2222-4222-8222-222222222222"
	audit0052LateFlow    = "33333333-3333-4333-8333-333333333333"
	audit0052MissingID   = "99999999-9999-4999-8999-999999999999"
	audit0052ClientA     = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	audit0052ClientB     = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	audit0052Org         = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	audit0052GroupTop    = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	audit0052GroupMiddle = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee"
	audit0052GroupLeaf   = "ffffffff-ffff-4fff-8fff-ffffffffffff"
	audit0052Binding     = "authenticationFlowBindingOverrides"
)

// audit0052Server serves fixed answers and counts the GET requests by path.
// A path with no fixed answer gives an empty list.
type audit0052Server struct {
	*httptest.Server
	mu    sync.Mutex
	reads map[string]int
}

func newAudit0052Server(t *testing.T, routes map[string]any) *audit0052Server {
	t.Helper()
	server := &audit0052Server{reads: map[string]int{}}
	server.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		server.mu.Lock()
		server.reads[r.URL.Path]++
		server.mu.Unlock()
		payload, ok := routes[r.URL.Path]
		if !ok {
			payload = []any{}
		}
		writeJSON(t, w, payload)
	}))
	t.Cleanup(server.Close)
	return server
}

func (s *audit0052Server) count(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reads[path]
}

func audit0052Flow(id, alias string) map[string]any {
	return map[string]any{"id": id, "alias": alias, "providerId": "basic-flow", "topLevel": true, "builtIn": false}
}

func audit0052Client(id, clientID, flow string) map[string]any {
	client := map[string]any{"id": id, "clientId": clientID}
	if flow != "" {
		client[audit0052Binding] = map[string]any{"browser": flow}
	}
	return client
}

// audit0052Flows lists the flows of a report as "realm/alias", sorted.
func audit0052Flows(report manifest.FetchReport) []string {
	flows := []string{}
	for _, resource := range report.Resources {
		if resource.Type == "authenticationflow" {
			flows = append(flows, resource.Realm+"/"+fmt.Sprint(resource.Data["alias"]))
		}
	}
	slices.Sort(flows)
	return flows
}

// audit0052CollectionReads counts the GET requests for each realm collection
// that a reference can name: the types below the root type of the spec.
func audit0052CollectionReads(t *testing.T, service manifest.Service, server *audit0052Server, realm string) map[string]int {
	t.Helper()
	graph, err := service.Spec().BuildDownwardGraph()
	require.NoError(t, err)
	reads := map[string]int{}
	for _, child := range graph[service.Spec().RootType()] {
		path := strings.ReplaceAll(child.Path, "{"+service.Spec().RealmParam()+"}", realm)
		if !strings.Contains(path, "{") {
			reads[path] = server.count(path)
		}
	}
	return reads
}

// TestAudit0052ScopeReferenceDiscoveryByRealm pins ISSUE 0052: a reference is
// looked up in the realm of the object that holds it, and a collection is not
// read again at each depth level.
func TestAudit0052ScopeReferenceDiscoveryByRealm(t *testing.T) {
	t.Run("same id in another realm", func(t *testing.T) {
		for _, tc := range []struct {
			name         string
			inA, inB     []map[string]any
			wantFlows    []string
			wantBindings map[string]string // clientId to flow alias, after NormalizeExport
		}{
			{
				name:         "referenced in realm a only",
				inA:          []map[string]any{audit0052Client(audit0052ClientA, "app", audit0052SharedFlow)},
				wantFlows:    []string{"a/browser-a"},
				wantBindings: map[string]string{"app": "browser-a"},
			},
			{
				name:         "referenced in realm b only",
				inB:          []map[string]any{audit0052Client(audit0052ClientB, "app-b", audit0052SharedFlow)},
				wantFlows:    []string{"b/browser-b"},
				wantBindings: map[string]string{"app-b": "browser-b"},
			},
			{
				name:         "referenced in both realms",
				inA:          []map[string]any{audit0052Client(audit0052ClientA, "app", audit0052SharedFlow)},
				inB:          []map[string]any{audit0052Client(audit0052ClientB, "app-b", audit0052SharedFlow)},
				wantFlows:    []string{"a/browser-a", "b/browser-b"},
				wantBindings: map[string]string{"app": "browser-a", "app-b": "browser-b"},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				server := newAudit0052Server(t, map[string]any{
					"/admin/realms":                        []any{map[string]any{"realm": "a"}, map[string]any{"realm": "b"}},
					"/admin/realms/a/clients":              append([]map[string]any{}, tc.inA...),
					"/admin/realms/b/clients":              append([]map[string]any{}, tc.inB...),
					"/admin/realms/a/authentication/flows": []any{audit0052Flow(audit0052SharedFlow, "browser-a")},
					"/admin/realms/b/authentication/flows": []any{audit0052Flow(audit0052SharedFlow, "browser-b")},
				})
				service := newServiceForTest(t, server.URL)
				report, err := service.Fetch(t.Context(), manifest.FetchQuery{Resources: "client", Depth: 1})
				require.NoError(t, err)
				assert.Equal(t, tc.wantFlows, audit0052Flows(report), "only the flow of the realm of the client is selected")

				resources, _ := manifest.NormalizeExport(report)
				for clientID, alias := range tc.wantBindings {
					index := slices.IndexFunc(resources, func(r manifest.Resource) bool { return r.Type == "client" && r.Data["clientId"] == clientID })
					require.NotEqual(t, -1, index, "client %s", clientID)
					overrides, _ := resources[index].Data[audit0052Binding].(map[string]any)
					assert.Equal(t, alias, overrides["browser"], "client %s names the flow of its own realm", clientID)
				}
			})
		}
	})

	t.Run("object id alone", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			flow      string
			wantFlows []string
			wantReads int // reads of the flow collection
		}{
			{name: "own id only", wantFlows: []string{}, wantReads: 0},
			{name: "reference to a flow", flow: audit0052SharedFlow, wantFlows: []string{"a/browser-a"}, wantReads: 1},
		} {
			t.Run(tc.name, func(t *testing.T) {
				server := newAudit0052Server(t, map[string]any{
					"/admin/realms/a/clients":              []any{audit0052Client(audit0052ClientA, "app", tc.flow)},
					"/admin/realms/a/authentication/flows": []any{audit0052Flow(audit0052SharedFlow, "browser-a")},
				})
				service := newServiceForTest(t, server.URL)
				report, err := service.Fetch(t.Context(), manifest.FetchQuery{Realm: "a", Resources: "client", Depth: 1})
				require.NoError(t, err)
				assert.Equal(t, tc.wantFlows, audit0052Flows(report))

				reads := audit0052CollectionReads(t, service, server, "a")
				require.Contains(t, reads, "/admin/realms/a/clients")
				require.Contains(t, reads, "/admin/realms/a/authentication/flows")
				assert.Equal(t, tc.wantReads, reads["/admin/realms/a/authentication/flows"], "reads of the flow collection")
				if tc.flow != "" {
					return
				}
				delete(reads, "/admin/realms/a/clients") // The requested type.
				for path, count := range reads {
					assert.Zero(t, count, "the id of an object is not a reference: %s", path)
				}
			})
		}
	})

	t.Run("later levels", func(t *testing.T) {
		const org = "/admin/realms/a/organizations/" + audit0052Org
		// A chain of three levels. The first object names a flow and an absent id;
		// an object of the second level names another flow.
		fetchAt := func(depth int) (map[string]int, []string) {
			server := newAudit0052Server(t, map[string]any{
				"/admin/realms/a/organizations": []any{map[string]any{
					"id": audit0052Org, "name": "acme", "alias": "acme",
					"attributes": map[string]any{"refs": []any{audit0052EarlyFlow, audit0052MissingID}},
				}},
				org + "/groups": []any{map[string]any{"id": audit0052GroupTop, "name": "top"}},
				org + "/groups/" + audit0052GroupTop + "/children": []any{map[string]any{
					"id": audit0052GroupMiddle, "name": "middle",
					"attributes": map[string]any{"refs": []any{audit0052LateFlow}},
				}},
				org + "/groups/" + audit0052GroupMiddle + "/children": []any{map[string]any{"id": audit0052GroupLeaf, "name": "leaf"}},
				"/admin/realms/a/authentication/flows": []any{
					audit0052Flow(audit0052EarlyFlow, "early"),
					audit0052Flow(audit0052LateFlow, "late"),
				},
			})
			service := newServiceForTest(t, server.URL)
			report, err := service.Fetch(t.Context(), manifest.FetchQuery{Realm: "a", Resources: "organization", Depth: depth})
			require.NoError(t, err)
			reads := audit0052CollectionReads(t, service, server, "a")
			require.Contains(t, reads, "/admin/realms/a/organizations")
			require.Contains(t, reads, "/admin/realms/a/authentication/flows")
			return reads, audit0052Flows(report)
		}

		twoReads, twoFlows := fetchAt(2)
		threeReads, threeFlows := fetchAt(3)
		want := []string{"a/early", "a/late"}
		assert.Equal(t, want, twoFlows, "a reference found at the second level is resolved")
		assert.Equal(t, want, threeFlows, "a reference found at the second level is resolved")
		assert.Equal(t, twoReads, threeReads, "a deeper level does not read a collection again")
	})
}
