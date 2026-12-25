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

// The guide (Listing executions for a flow) uses three distinct keys: the
// flow alias, the execution ID for creation and the linked config ID for GET/PUT.
func executionConfigServer(t *testing.T, prefix, initial, executionAlias string) (manifest.Service, func() []string) {
	t.Helper()
	const base = "/admin/realms/demo/authentication/"
	flowID := prefix + "-0000-4000-8000-000000000001"
	execID := prefix + "-0000-4000-8000-000000000002"
	configID := prefix + "-0000-4000-8000-000000000003"
	flow := map[string]any{"id": flowID, "alias": "browser"}
	var mu sync.Mutex
	var writes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		path := r.URL.Path
		if r.Method == http.MethodGet {
			switch path {
			case base + "flows":
				fakeWrite(w, http.StatusOK, []any{flow})
			case base + "flows/" + flowID:
				fakeWrite(w, http.StatusOK, flow)
			case base + "flows/browser/executions":
				info := map[string]any{
					"id": execID, "providerId": "auth-x509-client-username-form",
					"configurable": true, "requirement": "REQUIRED",
				}
				if executionAlias != "" {
					info["alias"] = executionAlias
				}
				if initial != "" {
					info["authenticationConfig"] = configID
				}
				fakeWrite(w, http.StatusOK, []any{info})
			case base + "config/" + configID:
				if initial == "" {
					http.NotFound(w, r)
					return
				}
				fakeWrite(w, http.StatusOK, map[string]any{
					"id": configID, "alias": "cert-policy",
					"config": map[string]string{"x509-cert-auth.crl-relative-path": initial},
				})
			default:
				http.NotFound(w, r)
			}
			return
		}
		writes = append(writes, r.Method+" "+path)
		create := r.Method == http.MethodPost && path == base+"executions/"+execID+"/config" && initial == ""
		update := r.Method == http.MethodPut && path == base+"config/"+configID && initial != ""
		if !create && !update {
			http.Error(w, "unexpected write", http.StatusBadRequest)
			return
		}
		var body struct {
			ID, Alias string
			Config    map[string]string
		}
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if decoder.Decode(&body) != nil || body.Alias != "cert-policy" || body.Config["x509-cert-auth.crl-relative-path"] == "" || (body.ID != "" && (!update || body.ID != configID)) {
			http.Error(w, "invalid config representation", http.StatusBadRequest)
			return
		}
		initial = body.Config["x509-cert-auth.crl-relative-path"]
		if create {
			w.Header().Set("Location", base+"config/"+configID)
			w.WriteHeader(http.StatusCreated)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	return newServiceForTest(t, srv.URL), func() []string {
		mu.Lock()
		defer mu.Unlock()
		result := writes
		writes = nil
		return result
	}
}

func TestADR3ExecutionConfigRoundTrip(t *testing.T) {
	executionConfigRoundTrip(t, "check-cert")
}

func TestADR3ExecutionConfigWithoutAlias(t *testing.T) {
	// The provider ID is unique within the flow, but execution IDs differ.
	executionConfigRoundTrip(t, "")
}

func executionConfigRoundTrip(t *testing.T, executionAlias string) {
	t.Helper()
	source, sourceWrites := executionConfigServer(t, "aaaaaaaa", "crl.pem", executionAlias)
	target, targetWrites := executionConfigServer(t, "bbbbbbbb", "", executionAlias)
	ctx := t.Context()
	fetch := func(s manifest.Service) []manifest.Resource {
		t.Helper()
		report, err := s.Fetch(ctx, manifest.FetchQuery{Realm: "demo", Resources: "authenticationflow,authenticationexecutioninfo,authenticatorconfig"})
		require.NoError(t, err)
		require.Empty(t, report.Failures)
		resources, _ := manifest.NormalizeExport(report)
		require.ElementsMatch(t, []string{"authenticationflow", "authenticationexecutioninfo", "authenticatorconfig"}, resourceTypes(resources))
		raw, err := json.Marshal(resources)
		require.NoError(t, err)
		require.NotContains(t, string(raw), "aaaaaaaa-")
		require.NotContains(t, string(raw), "bbbbbbbb-")
		return resources
	}
	exported := fetch(source)
	var config map[string]any
	for _, resource := range exported {
		if resource.Type == "authenticatorconfig" {
			require.Equal(t, "cert-policy", resource.Data["alias"])
			config, _ = resource.Data["config"].(map[string]any)
		}
	}
	require.Equal(t, "crl.pem", config["x509-cert-auth.crl-relative-path"])
	path := filepath.Join(t.TempDir(), "export.json")
	apply := func(s manifest.Service, writes func() []string, want ...string) {
		t.Helper()
		liveWriteJSON(t, path, exported)
		loaded, err := manifest.LoadPaths(s.Spec(), []string{path})
		require.NoError(t, err)
		report, err := s.Apply(ctx, loaded.Resources, loaded.Relationships, manifest.ApplyOptions{})
		require.NoError(t, err, "%v", report.Results)
		require.Zero(t, report.Failed)
		require.Zero(t, conformanceActions(report)["warning"], "%v", report.Results)
		if len(want) == 0 {
			require.Zero(t, conformanceActions(report)["created"])
		}
		require.Equal(t, want, writes())
		require.ElementsMatch(t, exported, fetch(s))
		diff, err := s.Compare(ctx, "demo", exported, nil)
		require.NoError(t, err)
		require.True(t, diff.Match, "%+v", diff)
	}
	apply(source, sourceWrites)
	apply(target, targetWrites, "POST /admin/realms/demo/authentication/executions/bbbbbbbb-0000-4000-8000-000000000002/config")
	apply(target, targetWrites)
	config["x509-cert-auth.crl-relative-path"] = "rotated.pem"
	diff, err := target.Compare(ctx, "demo", exported, nil)
	require.NoError(t, err)
	require.False(t, diff.Match, "changed config was not compared")
	apply(target, targetWrites, "PUT /admin/realms/demo/authentication/config/bbbbbbbb-0000-4000-8000-000000000003")
	apply(target, targetWrites)
}
