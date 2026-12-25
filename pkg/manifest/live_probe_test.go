package manifest_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestLive_ServerVersion(t *testing.T) {
	env := newLiveEnv(t)
	var info struct {
		SystemInfo struct{ Version string }
	}
	env.directGET(t, "/admin/serverinfo", http.StatusOK, &info)
	t.Logf("Keycloak %s, OpenAPI %s", info.SystemInfo.Version, env.specPath)
	require.Equal(t, liveExpectedVersion(t), info.SystemInfo.Version)
	spec := map[string]string{"26.6.2": "26.6.2.spec.json", "26.7.1": "26.7.4.spec.json"}
	require.Equal(t, spec[info.SystemInfo.Version], filepath.Base(env.specPath))
}

func liveExpectedVersion(t *testing.T) string {
	t.Helper()
	version := os.Getenv("KEYCLOAK_LIVE_VERSION")
	if version == "" {
		return "26.7.1"
	}
	require.Contains(t, []string{"26.6.2", "26.7.1"}, version)
	return version
}

// Bypass spec resolution, not the live authentication, rate limit or write guard.
func (e *liveEnv) directGET(t *testing.T, path string, status int, out any) {
	t.Helper()
	base := strings.TrimRight(os.Getenv("KEYCLOAK_LIVE_BASE_URL"), "/")
	token, err := e.auth.AccessToken(t.Context(), base, "", "")
	require.NoError(t, err)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base+path, nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := e.auth.http.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	t.Logf("direct GET %s: %d", path, resp.StatusCode)
	require.Equal(t, status, resp.StatusCode, "GET %s", path)
	require.NoError(t, json.NewDecoder(resp.Body).Decode(out), "GET %s", path)
}

type liveProbe struct {
	parentField string
	successes   []string
	path        string
	status      int
	body        string
}

// Use the same master administrator for the positive and negative controls.
func (e *liveEnv) collectionProbes(t *testing.T) map[string]liveProbe {
	t.Helper()
	const actions = "/admin/realms/master/authentication/required-actions"
	var providers []struct{ Alias string }
	e.directGET(t, actions, http.StatusOK, &providers)
	require.Contains(t, providers, struct{ Alias string }{"delete_account"})
	var config struct{ Config map[string]string }
	e.directGET(t, actions+"/UPDATE_PASSWORD/config", http.StatusOK, &config)
	require.NotNil(t, config.Config)
	action := liveProbe{parentField: "alias", path: actions + "/delete_account/config", status: http.StatusBadRequest, body: `{"error":"RequiredAction is not configurable"}`}
	for _, provider := range providers {
		if provider.Alias != "delete_account" {
			action.successes = append(action.successes, provider.Alias)
		}
	}
	require.Contains(t, action.successes, "UPDATE_PASSWORD")
	action.checkError(t, e)

	const clients = "/admin/realms/master/clients"
	var list []struct {
		ID, ClientID string
		Access       map[string]bool
	}
	e.directGET(t, clients, http.StatusOK, &list)
	nodes := liveProbe{parentField: "clientUuid"}
	var controls []string
	for _, client := range list {
		name, id := client.ClientID, client.ID
		require.NotEmpty(t, id, name)
		canConfigure := name != "master-realm" || liveExpectedVersion(t) == "26.6.2"
		if canConfigure {
			nodes.successes = append(nodes.successes, id)
		}
		if name != "account" && name != "master-realm" {
			continue
		}
		controls = append(controls, name)
		require.Contains(t, client.Access, "configure")
		require.Equal(t, canConfigure, client.Access["configure"], name)
		t.Logf("client %s (%s): configure=%t", name, id, canConfigure)
		path := clients + "/" + url.PathEscape(id) + "/test-nodes-available"
		if !canConfigure {
			nodes.path, nodes.status, nodes.body = path, http.StatusForbidden, `{"error":"HTTP 403 Forbidden"}`
			nodes.checkError(t, e)
			continue
		}
		var result map[string]any
		e.directGET(t, path, http.StatusOK, &result)
		require.NotNil(t, result)
		require.NotContains(t, result, "error")
	}
	require.ElementsMatch(t, []string{"account", "master-realm"}, controls)
	return map[string]liveProbe{"requiredactionconfig": action, "globalrequestresult": nodes}
}

func (p liveProbe) checkError(t *testing.T, e *liveEnv) {
	t.Helper()
	var body json.RawMessage
	e.directGET(t, p.path, p.status, &body)
	require.JSONEq(t, p.body, string(body))
	t.Logf("GET %s: %d %s", p.path, p.status, p.body)
}

func (p liveProbe) checkFetch(t *testing.T, kind string, report manifest.FetchReport) {
	t.Helper()
	var parents []string
	for _, resource := range report.Resources {
		require.Equal(t, kind, resource.Type)
		id, _ := resource.Data[p.parentField].(string)
		require.NotEmpty(t, id, "%s parent %s", kind, p.parentField)
		parents = append(parents, id)
	}
	require.ElementsMatch(t, p.successes, parents, kind)
	if p.status == 0 {
		require.Empty(t, report.Failures, kind)
		return
	}
	require.Len(t, report.Failures, 1, kind)
	failure := report.Failures[0]
	require.Equal(t, kind, failure.Resource)
	require.Equal(t, p.path, failure.Detail)
	var response *kcapi.Error
	require.ErrorAs(t, failure.Err, &response)
	require.Equal(t, p.status, response.Status)
	require.JSONEq(t, p.body, response.Body)
}
