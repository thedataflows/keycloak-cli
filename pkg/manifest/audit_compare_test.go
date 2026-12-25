package manifest_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
	"github.com/thedataflows/keycloak-cli/v2/pkg/output"
)

func TestAuditClientSecretIsWriteOnly(t *testing.T) {
	const secret = "audit-marker-fd1307"
	fk := newFakeKeycloak(t)
	fk.Seed("POST", "/admin/realms", map[string]any{"realm": "demo"})
	svc := newServiceForTest(t, fk.URL())
	client := []manifest.Resource{{Type: "client", Realm: "demo", Data: map[string]any{"clientId": "app", "name": "wanted", "secret": secret}}}
	exported, _ := manifest.NormalizeForApply(svc.Spec(), client, nil)
	require.Len(t, exported, 1)
	assert.NotContains(t, exported[0].Data, "secret")
	for _, actual := range [][]manifest.Resource{nil, {{Type: "client", Realm: "demo", Data: map[string]any{"clientId": "app", "name": "other"}}}} {
		report := manifest.CompareRoundTrip(svc.Spec(), client, nil, actual, nil)
		if actual == nil {
			require.Len(t, report.MissingResources, 1)
		} else {
			require.Len(t, report.MismatchedResources, 1)
		}
		for _, format := range []string{"json", "yaml", "table"} {
			var buf bytes.Buffer
			require.NoError(t, output.WriteComparisonReport(&buf, svc.Spec(), report, format))
			assert.NotContains(t, buf.String(), secret, format)
		}
	}
	applied, err := svc.Apply(t.Context(), client, nil, manifest.ApplyOptions{})
	require.NoError(t, err)
	require.Empty(t, conformanceFailures(applied))
	for _, r := range fk.Requests() {
		if r.Method == "POST" && r.Path == "/admin/realms/demo/clients" {
			assert.Contains(t, r.Body, secret)
			return
		}
	}
	t.Fatal("no client creation request")
}

func TestAuditClientOverrideDoesNotHideRoleUpdate(t *testing.T) {
	dir := t.TempDir()
	spec := filepath.Join(dir, "keycloak.spec.json")
	raw, err := os.ReadFile(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(spec, raw, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "field-overrides.yaml"), []byte("overrides:\n  - type: client\n    addVolatile: [description]\n"), 0600))
	fk := newFakeKeycloak(t)
	fk.Seed("POST", "/admin/realms", map[string]any{"realm": "demo"})
	fk.Seed("POST", "/admin/realms/demo/roles", map[string]any{"name": "reader", "description": "old"})
	t.Setenv("KEYCLOAK_ACCESS_TOKEN", validAccessToken())
	svc, err := manifest.NewService(manifest.Config{BaseURL: fk.URL(), SpecPath: spec})
	require.NoError(t, err)
	role := manifest.Resource{Type: "role", Realm: "demo", Data: map[string]any{"name": "reader", "description": "new"}}
	client := manifest.Resource{Type: "client", Realm: "demo", Data: map[string]any{"clientId": "app", "description": "volatile"}}
	exported, _ := manifest.NormalizeForApply(svc.Spec(), []manifest.Resource{client, role}, nil)
	require.Len(t, exported, 2)
	for _, item := range exported {
		if item.Type == "client" {
			assert.NotContains(t, item.Data, "description")
		} else {
			assert.Equal(t, "new", item.Data["description"])
		}
	}
	applied, err := svc.Apply(t.Context(), []manifest.Resource{role}, nil, manifest.ApplyOptions{})
	require.NoError(t, err)
	require.Empty(t, conformanceFailures(applied))
	assert.Equal(t, []string{"PUT /admin/realms/demo/roles/reader"}, fk.Writes())
	assert.Equal(t, "new", fk.Objects("/admin/realms/demo/roles")[0]["description"])
}

func TestAuditRealmDefaultRoleUsesRoleFields(t *testing.T) {
	spec := bundledSpec(t)
	realm := func(server, description string) []manifest.Resource {
		return []manifest.Resource{{Type: "realm", Realm: "demo", Data: map[string]any{
			"realm": "demo",
			"defaultRole": map[string]any{
				"id": server + "-role", "containerId": server + "-realm",
				"name": "default-roles-demo", "description": description,
			},
		}}}
	}
	exported, _ := manifest.NormalizeForApply(spec, realm("source", "original"), nil)
	require.Len(t, exported, 1)
	assert.Equal(t, map[string]any{"name": "default-roles-demo", "description": "original"}, exported[0].Data["defaultRole"])
	assert.True(t, manifest.CompareRoundTrip(spec, exported, nil, realm("target", "original"), nil).Match)
	assert.False(t, manifest.CompareRoundTrip(spec, exported, nil, realm("target", "changed"), nil).Match)
}

func TestAuditCompareUsesRegistryListOrder(t *testing.T) {
	state := func(a, b string) []manifest.Resource {
		return []manifest.Resource{
			{Type: "realm", Realm: "demo", Data: map[string]any{"realm": "demo", "webAuthnPolicySignatureAlgorithms": []any{a, b}}},
			{Type: "client", Realm: "demo", Data: map[string]any{"clientId": "app", "redirectUris": []any{"https://example.test/" + a, "https://example.test/" + b}}},
		}
	}
	report := manifest.CompareRoundTrip(bundledSpec(t), state("ES256", "RS256"), nil, state("RS256", "ES256"), nil)
	assert.False(t, report.Match)
	require.Len(t, report.MismatchedResources, 1)
	assert.Equal(t, "realm", report.MismatchedResources[0].Expected.Type)
}

func TestAuditComparePartialUnorderedList(t *testing.T) {
	client := func(uris ...any) []manifest.Resource {
		return []manifest.Resource{{Type: "client", Realm: "demo", Data: map[string]any{"clientId": "app", "redirectUris": uris}}}
	}
	report := manifest.CompareRoundTrip(bundledSpec(t), client("b"), nil, client("a", "b"), nil)
	assert.True(t, report.Match, "%+v", report)
}

func TestAuditCompareReportsExtraCopy(t *testing.T) {
	component := manifest.Resource{Type: "component", Realm: "demo", Data: map[string]any{"name": "directory", "providerId": "ldap"}}
	report := manifest.CompareRoundTrip(bundledSpec(t), []manifest.Resource{component}, nil, []manifest.Resource{component, component}, nil)
	assert.False(t, report.Match)
	assert.Len(t, report.UnexpectedResources, 1)
}
