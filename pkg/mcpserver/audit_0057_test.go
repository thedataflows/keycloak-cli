package mcpserver_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
)

// audit0057CreatedID is the id that the fake sends in the Location header of a
// created user.
const audit0057CreatedID = "8f9b8a3e-1c2d-4e5f-8a9b-0c1d2e3f4a5b"

func audit0057JSON(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}
}

// newAudit0057Session connects a real MCP client session to the production
// server wiring. The fake serves the realm "demo" plus the routes of the test.
func newAudit0057Session(t *testing.T, routes func(mux *http.ServeMux)) *mcp.ClientSession {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /admin/realms/demo", audit0057JSON(`{"realm":"demo","id":"demo","enabled":true}`))
	routes(mux)
	fake := &fakeKeycloak{server: httptest.NewServer(mux)}
	t.Cleanup(fake.server.Close)
	client, err := kcapi.New(kcapi.Config{
		BaseURL: fake.server.URL,
		Spec:    kcapi.SpecSource{Path: testutil.KeycloakSpecPath(t)},
		Timeout: 5 * time.Second,
		Auth:    staticTokenProvider("test-token"),
	})
	require.NoError(t, err)
	return newSession(t, newTestServer(t, client, fake))
}

// audit0057Text joins every text content of a tool result.
func audit0057Text(res *mcp.CallToolResult) string {
	var texts []string
	for _, content := range res.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			texts = append(texts, text.Text)
		}
	}
	return strings.Join(texts, "\n")
}

// audit0057Decode returns the first text content that is the JSON payload
// that found accepts. The error text may come before or after the payload.
func audit0057Decode[T any](res *mcp.CallToolResult, found func(T) bool) (T, bool) {
	for _, content := range res.Content {
		text, ok := content.(*mcp.TextContent)
		if !ok {
			continue
		}
		var value T
		if json.Unmarshal([]byte(text.Text), &value) == nil && found(value) {
			return value, true
		}
	}
	var zero T
	return zero, false
}

type audit0057ApplyReport struct {
	Results []struct {
		Resource string `json:"resource"`
		Name     string `json:"name"`
		Action   string `json:"action"`
		Status   int    `json:"status"`
		Error    string `json:"error"`
	} `json:"results"`
	Failed int `json:"failed"`
}

// TestAudit0057ReturnPartialMCPResultsWithErrorIndication (ISSUE 0057): an
// incomplete kc_apply, kc_fetch or kc_list keeps each result that it has and
// sets isError. A complete result keeps its shape and isError false.
func TestAudit0057ReturnPartialMCPResultsWithErrorIndication(t *testing.T) {
	t.Run("apply", func(t *testing.T) {
		// alice and carol are created. The create of bob fails with 500.
		tests := []struct {
			name            string
			users           []string
			continueOnError bool
			wantPosts       []string
			wantActions     map[string]string // user name: action; a user not here has no result
			wantError       bool
			wantFailed      int
		}{
			{
				name:        "stop mode returns the create before the failure",
				users:       []string{"alice", "bob", "carol"},
				wantPosts:   []string{"alice", "bob"},
				wantActions: map[string]string{"alice": "created", "bob": "failed"},
				wantError:   true,
				wantFailed:  1,
			},
			{
				name:            "continue mode flags the failure beside the creates",
				users:           []string{"alice", "bob", "carol"},
				continueOnError: true,
				wantPosts:       []string{"alice", "bob", "carol"},
				wantActions:     map[string]string{"alice": "created", "bob": "failed", "carol": "created"},
				wantError:       true,
				wantFailed:      1,
			},
			{
				// Positive control: no failure, so the report is complete.
				name:        "complete success keeps the report shape",
				users:       []string{"alice", "carol"},
				wantPosts:   []string{"alice", "carol"},
				wantActions: map[string]string{"alice": "created", "carol": "created"},
			},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				var mu sync.Mutex
				var posts []string
				session := newAudit0057Session(t, func(mux *http.ServeMux) {
					mux.HandleFunc("GET /admin/realms/demo/users", audit0057JSON(`[]`))
					mux.HandleFunc("POST /admin/realms/demo/users", func(w http.ResponseWriter, r *http.Request) {
						var body struct {
							Username string `json:"username"`
						}
						_ = json.NewDecoder(r.Body).Decode(&body)
						mu.Lock()
						posts = append(posts, body.Username)
						mu.Unlock()
						if body.Username == "bob" {
							http.Error(w, `{"errorMessage":"bob create rejected"}`, http.StatusInternalServerError)
							return
						}
						w.Header().Set("Location", "http://"+r.Host+"/admin/realms/demo/users/"+audit0057CreatedID)
						w.WriteHeader(http.StatusCreated)
					})
				})
				resources := make([]map[string]any, 0, len(tc.users))
				for _, user := range tc.users {
					resources = append(resources, map[string]any{"type": "user", "realm": "demo", "data": map[string]any{"username": user}})
				}

				res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "kc_apply", Arguments: map[string]any{
					"resources": resources,
					"options":   map[string]any{"continueOnError": tc.continueOnError},
					"confirm":   true,
				}})
				require.NoError(t, err)
				assert.Equal(t, tc.wantError, res.IsError, "isError must show an incomplete apply: %s", audit0057Text(res))
				mu.Lock()
				assert.Equal(t, tc.wantPosts, posts, "writes sent")
				mu.Unlock()

				report, ok := audit0057Decode(res, func(r audit0057ApplyReport) bool { return r.Results != nil })
				require.True(t, ok, "the report of the finished work must be in the result: %s", audit0057Text(res))
				assert.Equal(t, tc.wantFailed, report.Failed)
				actions := make(map[string]string, len(report.Results))
				for _, result := range report.Results {
					actions[result.Name] = result.Action
					if result.Action == "failed" {
						assert.Equal(t, http.StatusInternalServerError, result.Status, "the failing entry names its status")
						assert.NotEmpty(t, result.Error, "the failing entry names its cause")
						continue
					}
					assert.Empty(t, result.Error, "%s: a success must not need a retry", result.Name)
					assert.Less(t, result.Status, 400, "%s: a success must not need a retry", result.Name)
				}
				for _, user := range []string{"alice", "bob", "carol"} {
					if want, listed := tc.wantActions[user]; listed {
						assert.Equal(t, want, actions[user], user)
					} else {
						assert.NotContains(t, actions, user, "a user that was not sent has no result")
					}
				}
			})
		}
	})

	t.Run("fetch", func(t *testing.T) {
		// The users collection is required. The organizations collection is
		// optional: a realm without the feature answers 404.
		tests := []struct {
			name         string
			usersStatus  int
			orgsStatus   int
			wantError    bool
			wantTypes    []string
			wantFailures map[string]bool // resource: notFound
		}{
			{
				name:        "complete success has no failure",
				usersStatus: http.StatusOK,
				orgsStatus:  http.StatusOK,
				wantTypes:   []string{"clientscope", "user"},
			},
			{
				name:         "optional 404 alone does not fail the tool",
				usersStatus:  http.StatusOK,
				orgsStatus:   http.StatusNotFound,
				wantTypes:    []string{"clientscope", "user"},
				wantFailures: map[string]bool{"organization": true},
			},
			{
				name:         "required 500 returns the other resources and an error",
				usersStatus:  http.StatusInternalServerError,
				orgsStatus:   http.StatusOK,
				wantError:    true,
				wantTypes:    []string{"clientscope"},
				wantFailures: map[string]bool{"user": false},
			},
			{
				name:         "optional 404 does not hide a required 500",
				usersStatus:  http.StatusInternalServerError,
				orgsStatus:   http.StatusNotFound,
				wantError:    true,
				wantTypes:    []string{"clientscope"},
				wantFailures: map[string]bool{"user": false, "organization": true},
			},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				session := newAudit0057Session(t, func(mux *http.ServeMux) {
					mux.HandleFunc("GET /admin/realms/demo/client-scopes", audit0057JSON(`[{"id":"cs-1","name":"profile","protocol":"openid-connect"}]`))
					mux.HandleFunc("GET /admin/realms/demo/users", func(w http.ResponseWriter, r *http.Request) {
						if tc.usersStatus != http.StatusOK {
							http.Error(w, "users read failed", tc.usersStatus)
							return
						}
						audit0057JSON(`[{"id":"`+audit0057CreatedID+`","username":"alice"}]`)(w, r)
					})
					mux.HandleFunc("GET /admin/realms/demo/organizations", func(w http.ResponseWriter, r *http.Request) {
						if tc.orgsStatus != http.StatusOK {
							http.Error(w, "organizations disabled", tc.orgsStatus)
							return
						}
						audit0057JSON(`[]`)(w, r)
					})
				})

				res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "kc_fetch", Arguments: map[string]any{
					"realm":     "demo",
					"resources": "clientscope,organization,user",
				}})
				require.NoError(t, err)
				assert.Equal(t, tc.wantError, res.IsError, "isError must show a required failure and only that: %s", audit0057Text(res))

				type failure struct {
					Resource string `json:"resource"`
					NotFound bool   `json:"notFound"`
					Error    string `json:"error"`
				}
				type fetched struct {
					Resources []struct {
						Type string `json:"type"`
					} `json:"resources"`
					Failures []failure `json:"failures"`
				}
				out, ok := audit0057Decode(res, func(f fetched) bool { return f.Resources != nil && f.Failures != nil })
				require.True(t, ok, "the available resources and failures must be in the result: %s", audit0057Text(res))
				var types []string
				for _, resource := range out.Resources {
					types = append(types, resource.Type)
				}
				assert.ElementsMatch(t, tc.wantTypes, types, "every available resource is kept")
				notFound := make(map[string]bool)
				causes := make(map[string]string)
				for _, f := range out.Failures {
					if f.NotFound {
						notFound[f.Resource] = true
						continue
					}
					causes[f.Resource] = f.Error
					assert.NotEmpty(t, f.Error, "%s: a real failure names its cause", f.Resource)
					assert.Contains(t, tc.wantFailures, f.Resource, "unexpected real failure")
				}
				for resource, wantNotFound := range tc.wantFailures {
					assert.Equal(t, wantNotFound, notFound[resource], "%s: notFound flag", resource)
					if !wantNotFound {
						require.Contains(t, causes, resource, "missing required collection failure")
						assert.Contains(t, causes[resource], "users read failed", "%s: required collection failure cause", resource)
					}
				}
			})
		}
	})

	t.Run("list", func(t *testing.T) {
		session := newAudit0057Session(t, func(mux *http.ServeMux) {
			mux.HandleFunc("GET /admin/realms/demo/users", audit0057JSON(`[{"id":"u1","username":"alice"}]`))
			mux.HandleFunc("GET /admin/realms/demo/clients", audit0057JSON(`[{"clientId":5}]`)) // not as the spec declares
		})
		list := func(t *testing.T, resource string) *mcp.CallToolResult {
			t.Helper()
			res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "kc_list", Arguments: map[string]any{
				"resource": resource, "verb": "GET", "realm": "demo",
			}})
			require.NoError(t, err)
			return res
		}
		isArray := func(items []json.RawMessage) bool { return items != nil }

		t.Run("schema mismatch keeps the items and the typed error", func(t *testing.T) {
			res := list(t, "clients")
			assert.True(t, res.IsError, "isError must show the mismatch: %s", audit0057Text(res))
			assert.Contains(t, audit0057Text(res), "[validation]", "the error keeps its kind")
			assert.Contains(t, audit0057Text(res), "clientId", "the error names the field")
			items, ok := audit0057Decode(res, isArray)
			require.True(t, ok, "the items that Keycloak returned must be in the result: %s", audit0057Text(res))
			data, err := json.Marshal(items)
			require.NoError(t, err)
			assert.JSONEq(t, `[{"clientId":5}]`, string(data))
		})

		// Positive control: the complete list keeps the array shape.
		t.Run("complete success keeps the array shape", func(t *testing.T) {
			res := list(t, "users")
			require.False(t, res.IsError, audit0057Text(res))
			items, ok := audit0057Decode(res, isArray)
			require.True(t, ok, audit0057Text(res))
			data, err := json.Marshal(items)
			require.NoError(t, err)
			assert.JSONEq(t, `[{"id":"u1","username":"alice"}]`, string(data))
		})
	})
}
