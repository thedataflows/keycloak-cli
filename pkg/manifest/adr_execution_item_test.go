package manifest_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// The flow list gives execution info. The item GET and POST use the execution
// representation instead. Only the flow alias is shared by the two servers.
func TestADR3ExecutionReplay(t *testing.T) {
	const base = "/admin/realms/demo/authentication/"
	server := func(prefix string, present bool) (manifest.Service, func() []string) {
		flowID := prefix + "-0000-4000-8000-000000000001"
		executionID := prefix + "-0000-4000-8000-000000000002"
		flow := map[string]any{"id": flowID, "alias": "employee-login", "providerId": "basic-flow", "topLevel": true, "builtIn": false}
		var mu sync.Mutex
		var writes []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			if r.Method == http.MethodGet {
				switch r.URL.Path {
				case base + "flows":
					fakeWrite(w, http.StatusOK, []any{flow})
				case base + "flows/" + flowID:
					fakeWrite(w, http.StatusOK, flow)
				case base + "flows/employee-login/executions":
					list := []any{}
					if present {
						list = append(list, map[string]any{
							"id": executionID, "providerId": "auth-cookie", "displayName": "Cookie",
							"requirement": "ALTERNATIVE", "priority": 10, "level": 0, "index": 0,
							"configurable": false, "authenticationFlow": false,
							"requirementChoices": []string{"REQUIRED", "ALTERNATIVE", "DISABLED"},
						})
					}
					fakeWrite(w, http.StatusOK, list)
				case base + "executions/" + executionID:
					if !present {
						http.NotFound(w, r)
						return
					}
					fakeWrite(w, http.StatusOK, map[string]any{
						"id": executionID, "parentFlow": flowID, "authenticator": "auth-cookie",
						"authenticatorFlow": false, "requirement": "ALTERNATIVE", "priority": 10,
					})
				default:
					http.NotFound(w, r)
				}
				return
			}
			writes = append(writes, r.Method+" "+r.URL.Path)
			if r.Method != http.MethodPost || r.URL.Path != base+"executions" || present {
				http.Error(w, "unexpected execution write", http.StatusBadRequest)
				return
			}
			var body struct {
				ParentFlow, Authenticator, Requirement string
				AuthenticatorFlow                      bool
				Priority                               int
			}
			decoder := json.NewDecoder(r.Body)
			decoder.DisallowUnknownFields()
			if decoder.Decode(&body) != nil || body.ParentFlow != flowID || body.Authenticator != "auth-cookie" ||
				body.AuthenticatorFlow || body.Requirement != "ALTERNATIVE" || body.Priority != 10 {
				http.Error(w, "invalid execution or wrong local parent flow", http.StatusBadRequest)
				return
			}
			present = true
			w.Header().Set("Location", base+"executions/"+executionID)
			w.WriteHeader(http.StatusCreated)
		}))
		t.Cleanup(srv.Close)
		return newServiceForTest(t, srv.URL), func() []string {
			mu.Lock()
			defer mu.Unlock()
			got := writes
			writes = nil
			return got
		}
	}

	source, sourceWrites := server("aaaaaaaa", true)
	target, targetWrites := server("bbbbbbbb", false)
	fetch := func(s manifest.Service) []manifest.Resource {
		t.Helper()
		report, err := s.Fetch(t.Context(), manifest.FetchQuery{Realm: "demo", Resources: "authenticationexecution"})
		require.NoError(t, err)
		require.Empty(t, report.Failures)
		resources, _ := manifest.NormalizeExport(report)
		require.Len(t, resources, 1)
		require.Equal(t, "authenticationexecution", resources[0].Type)
		return resources
	}
	exported := fetch(source)
	path := filepath.Join(t.TempDir(), "execution.json")
	liveWriteJSON(t, path, exported)
	replay := func(s manifest.Service, writes func() []string, want ...string) {
		t.Helper()
		loaded, err := manifest.LoadPaths(s.Spec(), []string{path})
		require.NoError(t, err)
		report, err := s.Apply(t.Context(), loaded.Resources, loaded.Relationships, manifest.ApplyOptions{})
		require.NoError(t, err, "%v", report.Results)
		require.Zero(t, report.Failed, "%v", report.Results)
		require.Equal(t, len(want), conformanceActions(report)["created"], "%v", report.Results)
		require.Equal(t, want, writes())
		require.Equal(t, exported, fetch(s))
	}
	replay(source, sourceWrites)
	replay(target, targetWrites, "POST "+base+"executions")
	replay(target, targetWrites)
}
