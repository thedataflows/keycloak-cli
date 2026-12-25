package mcpserver_test

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
)

// TestAudit0081KcInvokePreservesResponseTextAndErrors (ISSUE 0081): through a
// real MCP session, kc_invoke returns a reply that is not JSON as the exact
// text, also when it looks like JSON. A malformed JSON reply returns the
// received text and the original error with its kind and HTTP status, and sets isError.
// Valid JSON and an empty reply keep their current result.
func TestAudit0081KcInvokePreservesResponseTextAndErrors(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		status      int
		body        string
		wantText    string // exact text of the first content; empty: wantJSON applies
		wantJSON    string
		wantError   bool
	}{
		{name: "spaced JSON-shaped text keeps its text", contentType: "text/plain", body: `{ "a" : 1 }`, wantText: `{ "a" : 1 }`},
		{name: "JSON-shaped download keeps its text", contentType: "application/octet-stream", body: "[1, 2]\n", wantText: "[1, 2]\n"},
		{name: "malformed JSON returns the text and the original error", contentType: "application/json", status: http.StatusOK, body: `{"a":`, wantText: `{"a":`, wantError: true},
		// Controls: current behavior that must stay.
		{name: "numeric text keeps its text", contentType: "text/plain", body: "123", wantText: "123"},
		{name: "plain text keeps its text", contentType: "text/plain", body: "Hello: world", wantText: "Hello: world"},
		{name: "valid JSON is returned as JSON", contentType: "application/json", body: `{ "a" : 1 }`, wantJSON: `{"a":1}`},
		{name: "empty reply is null", contentType: "application/json", status: http.StatusNoContent, wantJSON: `null`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			session := newAudit0081Session(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", tc.contentType)
				if tc.status != 0 {
					w.WriteHeader(tc.status)
				}
				_, _ = w.Write([]byte(tc.body))
			})

			res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "kc_invoke", Arguments: map[string]any{
				"path":   "/admin/realms/{realm}/localization/{locale}/{key}",
				"verb":   "GET",
				"realm":  "demo",
				"params": map[string]any{"locale": "en", "key": "greeting"},
			}})

			require.NoError(t, err, "a tool error is a result, not a transport failure")
			all := audit0081Texts(res)
			require.NotEmpty(t, all, "the result must have text content")
			assert.Equal(t, tc.wantError, res.IsError, "isError: %q", all)
			if tc.wantText != "" {
				assert.Equal(t, tc.wantText, all[0], "the received text must come first, unchanged")
			} else {
				assert.JSONEq(t, tc.wantJSON, all[0])
			}
			if !tc.wantError {
				assert.Len(t, all, 1, "a success has one content")
				return
			}
			require.Len(t, all, 2, "the received text, then the error")
			assert.Contains(t, all[1], "[server]", "the error keeps its normal kind")
			assert.Contains(t, all[1], strconv.Itoa(tc.status), "the error keeps the original HTTP status")
			assert.Contains(t, all[1], "not valid JSON", "the original error must not be replaced")
			assert.NotContains(t, all[1], "marshal result", "the original error must not be replaced")
		})
	}
}

// newAudit0081Session connects a real MCP client session to the production
// server wiring. reply answers the localization text of realm "demo".
func newAudit0081Session(t *testing.T, reply http.HandlerFunc) *mcp.ClientSession {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /admin/realms/demo/localization/en/greeting", reply)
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

// audit0081Texts returns the text of each text content of a tool result.
func audit0081Texts(res *mcp.CallToolResult) []string {
	var texts []string
	for _, content := range res.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			texts = append(texts, text.Text)
		}
	}
	return texts
}
