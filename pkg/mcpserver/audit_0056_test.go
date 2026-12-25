package mcpserver_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
)

// Fixed server ids: UUIDs, so apply sends them as they are.
const (
	audit0056User  = "8f9b8a3e-1c2d-4e5f-8a9b-0c1d2e3f4a5b"
	audit0056Role  = "1a2b3c4d-5e6f-4a7b-8c9d-0e1f2a3b4c5d"
	audit0056Group = "2b3c4d5e-6f7a-4b8c-9d0e-1f2a3b4c5d6e"
	audit0056Org   = "3c4d5e6f-7a8b-4c9d-8e1f-2a3b4c5d6e7f"
)

// audit0056Write is one state-changing request that reached the fake.
type audit0056Write struct {
	Method string
	Path   string
	Body   string
}

// audit0056Keycloak serves the realm, one user with one realm role mapping,
// and one organization. Other GETs get 404. Every write gets 204 and is
// recorded with its body.
type audit0056Keycloak struct {
	fake    *fakeKeycloak
	granted atomic.Bool // the user has the realm role mapping
	mu      sync.Mutex
	writes  []audit0056Write
}

func (k *audit0056Keycloak) recorded() []audit0056Write {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]audit0056Write(nil), k.writes...)
}

func newAudit0056Keycloak(t *testing.T) *audit0056Keycloak {
	t.Helper()
	k := &audit0056Keycloak{fake: &fakeKeycloak{}}
	fake := k.fake
	mux := http.NewServeMux()
	mux.HandleFunc("GET /admin/realms", fake.jsonReply(`[{"realm":"demo","id":"demo"}]`))
	mux.HandleFunc("GET /admin/realms/demo", fake.jsonReply(`{"realm":"demo","id":"demo","enabled":true}`))
	mux.HandleFunc("GET /admin/realms/demo/users", fake.jsonReply(fmt.Sprintf(`[{"id":%q,"username":"alice","enabled":true}]`, audit0056User)))
	mux.HandleFunc("GET /admin/realms/demo/users/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != audit0056User {
			fake.record(r)
			http.NotFound(w, r)
			return
		}
		fake.jsonReply(fmt.Sprintf(`{"id":%q,"username":"alice","enabled":true}`, audit0056User))(w, r)
	})
	mux.HandleFunc("GET /admin/realms/demo/users/{id}/role-mappings/realm", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != audit0056User {
			fake.record(r)
			http.NotFound(w, r)
			return
		}
		body := `[]`
		if k.granted.Load() {
			body = audit0056RoleMapping
		}
		fake.jsonReply(body)(w, r)
	})
	mux.HandleFunc("GET /admin/realms/demo/organizations", fake.jsonReply(fmt.Sprintf(`[{"id":%q,"alias":"acme","name":"Acme"}]`, audit0056Org)))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fake.record(r)
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			http.NotFound(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		k.mu.Lock()
		k.writes = append(k.writes, audit0056Write{Method: r.Method, Path: r.URL.Path, Body: string(body)})
		k.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	fake.server = httptest.NewServer(mux)
	t.Cleanup(fake.server.Close)
	return k
}

// audit0056RoleMapping is the realm role mapping of the user, as Keycloak
// returns it.
var audit0056RoleMapping = fmt.Sprintf(`[{"id":%q,"name":"admin-role","composite":false,"clientRole":false,"containerId":"demo"}]`, audit0056Role)

// newAudit0056Session connects a real MCP client session to the production
// server wiring against the fake.
func newAudit0056Session(t *testing.T, k *audit0056Keycloak) *mcp.ClientSession {
	t.Helper()
	client, err := kcapi.New(kcapi.Config{
		BaseURL: k.fake.server.URL,
		Spec:    kcapi.SpecSource{Path: testutil.KeycloakSpecPath(t)},
		Timeout: 5 * time.Second,
		Auth:    staticTokenProvider("test-token"),
	})
	require.NoError(t, err)
	return newSession(t, newTestServer(t, client, k.fake))
}

func audit0056Apply(t *testing.T, session *mcp.ClientSession, relationship map[string]any, confirm bool) *mcp.CallToolResult {
	t.Helper()
	args := map[string]any{"relationships": []any{relationship}}
	if confirm {
		args["confirm"] = true
	}
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "kc_apply", Arguments: args})
	require.NoError(t, err, "a refusal is a tool error, not a transport failure")
	return res
}

// audit0056Applied requires a successful kc_apply report with one applied
// relationship and no failure.
func audit0056Applied(t *testing.T, res *mcp.CallToolResult) {
	t.Helper()
	require.False(t, res.IsError, "the body must pass the MCP input validation and reach apply: %s", toolText(t, res))
	var report struct {
		Results []struct {
			Resource string `json:"resource"`
			Action   string `json:"action"`
			Error    string `json:"error"`
		} `json:"results"`
		Failed int `json:"failed"`
	}
	require.NoError(t, json.Unmarshal([]byte(toolText(t, res)), &report))
	assert.Zero(t, report.Failed, toolText(t, res))
	applied := 0
	for _, result := range report.Results {
		if result.Resource == "relationship" && result.Action == "applied" {
			applied++
		}
	}
	assert.Equal(t, 1, applied, "one relationship must be applied: %s", toolText(t, res))
}

// audit0056RejectedByMCPSchema reports whether the SDK rejected the arguments
// before the kc_apply handler ran.
func audit0056RejectedByMCPSchema(res *mcp.CallToolResult) bool {
	for _, content := range res.Content {
		if text, ok := content.(*mcp.TextContent); ok && strings.Contains(text.Text, `validating "arguments"`) {
			return true
		}
	}
	return false
}

// TestAudit0056AcceptFetchedRelationshipBodiesInMCPApply (ISSUE 0056): the
// relationship data of kc_apply is any JSON value at the MCP boundary. The
// OpenAPI check of the manifest service decides if the body is valid, and the
// confirm gate decides if anything is sent.
func TestAudit0056AcceptFetchedRelationshipBodiesInMCPApply(t *testing.T) {
	t.Run("fetched realm role mapping applies unchanged", func(t *testing.T) {
		k := newAudit0056Keycloak(t)
		k.granted.Store(true)
		session := newAudit0056Session(t, k)

		res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "kc_fetch", Arguments: map[string]any{
			"realm":                "demo",
			"resources":            "user",
			"includeRelationships": true,
		}})
		require.NoError(t, err)
		require.False(t, res.IsError, toolText(t, res))
		var fetched struct {
			Relationships []map[string]any `json:"relationships"`
		}
		require.NoError(t, json.Unmarshal([]byte(toolText(t, res)), &fetched))
		wantPath := "demo/users/" + audit0056User + "/role-mappings/realm"
		var mapping map[string]any
		for _, relationship := range fetched.Relationships {
			if relationship["path"] == wantPath {
				mapping = relationship
			}
		}
		require.NotNil(t, mapping, "kc_fetch must return the realm role mapping: %s", toolText(t, res))
		data, err := json.Marshal(mapping["data"])
		require.NoError(t, err)
		require.Contains(t, string(data), `"admin-role"`, "kc_fetch returns the role objects as data")
		require.Empty(t, k.recorded(), "kc_fetch is read-only")

		// The role mapping is gone on the server: apply must add it again.
		k.granted.Store(false)
		res = audit0056Apply(t, session, mapping, true)
		assert.False(t, audit0056RejectedByMCPSchema(res), "the MCP input schema must accept the fetched array of objects: %s", toolText(t, res))
		audit0056Applied(t, res)
		writes := k.recorded()
		require.Len(t, writes, 1, "%v", writes)
		assert.Equal(t, http.MethodPost, writes[0].Method)
		assert.Equal(t, "/admin/realms/"+wantPath, writes[0].Path)
		assert.JSONEq(t, string(data), writes[0].Body, "the fetched body reaches Keycloak unchanged")
	})

	// Declared bodies of each JSON kind, and a link without a body. Each one
	// passes the MCP boundary and gets one write.
	valid := []struct {
		name         string
		relationship map[string]any
		want         audit0056Write // Body empty: not checked
	}{
		{
			name: "documented realm role mapping array",
			relationship: map[string]any{
				"path": "demo/users/" + audit0056User + "/role-mappings/realm",
				"data": []any{map[string]any{"id": audit0056Role, "name": "admin-role"}},
			},
			want: audit0056Write{Method: http.MethodPost, Path: "/admin/realms/demo/users/" + audit0056User + "/role-mappings/realm",
				Body: fmt.Sprintf(`[{"id":%q,"name":"admin-role"}]`, audit0056Role)},
		},
		{
			name: "declared object body",
			relationship: map[string]any{
				"path": "demo/users/" + audit0056User + "/federated-identity/corp",
				"data": map[string]any{"identityProvider": "corp", "userId": "ext-1", "userName": "alice-ext"},
			},
			want: audit0056Write{Method: http.MethodPost, Path: "/admin/realms/demo/users/" + audit0056User + "/federated-identity/corp",
				Body: `{"identityProvider":"corp","userId":"ext-1","userName":"alice-ext"}`},
		},
		{
			name: "declared string body",
			relationship: map[string]any{
				"path": "demo/organizations/" + audit0056Org + "/members",
				"data": audit0056User,
			},
			want: audit0056Write{Method: http.MethodPost, Path: "/admin/realms/demo/organizations/" + audit0056Org + "/members",
				Body: fmt.Sprintf(`%q`, audit0056User)},
		},
		{
			// Positive control: no data, so the current schema accepts it too.
			name: "bodyless link",
			relationship: map[string]any{
				"path": "demo/users/" + audit0056User + "/groups/" + audit0056Group,
			},
			want: audit0056Write{Method: http.MethodPut, Path: "/admin/realms/demo/users/" + audit0056User + "/groups/" + audit0056Group},
		},
	}
	for _, tc := range valid {
		t.Run(tc.name, func(t *testing.T) {
			k := newAudit0056Keycloak(t)
			session := newAudit0056Session(t, k)

			res := audit0056Apply(t, session, tc.relationship, true)
			assert.False(t, audit0056RejectedByMCPSchema(res), "the MCP input schema must accept the body: %s", toolText(t, res))
			audit0056Applied(t, res)
			writes := k.recorded()
			require.Len(t, writes, 1, "%v", writes)
			assert.Equal(t, tc.want.Method, writes[0].Method)
			assert.Equal(t, tc.want.Path, writes[0].Path)
			if tc.want.Body != "" {
				assert.JSONEq(t, tc.want.Body, writes[0].Body, "the body reaches Keycloak unchanged")
			}
		})
	}

	// Bodies that the operation does not declare. The MCP boundary lets them
	// through; the OpenAPI check of the service rejects them before a write.
	invalid := []struct {
		name         string
		relationship map[string]any
	}{
		{
			name: "object body for role mapping array",
			relationship: map[string]any{
				"path": "demo/users/" + audit0056User + "/role-mappings/realm",
				"data": map[string]any{"name": "admin-role"},
			},
		},
		{
			name: "object body for organization member string",
			relationship: map[string]any{
				"path": "demo/organizations/" + audit0056Org + "/members",
				"data": map[string]any{"id": audit0056User},
			},
		},
	}
	for _, tc := range invalid {
		t.Run("invalid "+tc.name, func(t *testing.T) {
			k := newAudit0056Keycloak(t)
			session := newAudit0056Session(t, k)

			res := audit0056Apply(t, session, tc.relationship, true)
			require.True(t, res.IsError, "an undeclared body must fail: %s", toolText(t, res))
			assert.False(t, audit0056RejectedByMCPSchema(res), "the OpenAPI check of the service, not the MCP input schema, must reject it: %s", toolText(t, res))
			assert.Contains(t, toolText(t, res), "relationships[0]", "the manifest validation names the relationship")
			assert.Empty(t, k.recorded(), "no write before validation passes")
		})
	}

	t.Run("role mapping without confirm sends no write", func(t *testing.T) {
		k := newAudit0056Keycloak(t)
		session := newAudit0056Session(t, k)

		res := audit0056Apply(t, session, map[string]any{
			"path": "demo/users/" + audit0056User + "/role-mappings/realm",
			"data": []any{map[string]any{"name": "admin-role"}},
		}, false)
		require.True(t, res.IsError, "apply without confirm must be a tool error: %s", toolText(t, res))
		assert.False(t, audit0056RejectedByMCPSchema(res), "the confirm gate, not the MCP input schema, must refuse it: %s", toolText(t, res))
		assert.Contains(t, toolText(t, res), "confirm")
		assert.Empty(t, k.recorded(), "nothing may reach Keycloak without confirm")
	})
}
