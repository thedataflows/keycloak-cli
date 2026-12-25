package manifest_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// TestConformance_WriteOnlyValueGivesWarning (ADR 0003): the server does not
// return a write-only value, so apply cannot compare it and sends it on each
// run. The result of that update has a warning that says so.
func TestConformance_WriteOnlyValueGivesWarning(t *testing.T) {
	fk := newFakeKeycloak(t)
	service := newServiceForTest(t, fk.URL())
	resources := func() []manifest.Resource {
		return []manifest.Resource{
			{Type: "realm", Realm: "demo", Data: map[string]interface{}{"realm": "demo", "enabled": true}},
			{Type: "user", Realm: "demo", Data: map[string]interface{}{"username": "alice", "credentials": []interface{}{map[string]interface{}{"type": "password", "value": "pw"}}}},
			{Type: "user", Realm: "demo", Data: map[string]interface{}{"username": "bob"}},
			{Type: "identityprovider", Realm: "demo", Data: map[string]interface{}{"alias": "corp", "providerId": "oidc", "config": map[string]interface{}{"clientId": "kc", "clientSecret": "s3cret"}}},
		}
	}
	first, err := service.Apply(context.Background(), resources(), nil, manifest.ApplyOptions{})
	require.NoError(t, err)
	require.Empty(t, conformanceFailures(first))

	second, err := service.Apply(context.Background(), resources(), nil, manifest.ApplyOptions{})
	require.NoError(t, err)
	results := map[string]manifest.ApplyResult{}
	for _, result := range second.Results {
		results[result.Resource+" "+result.Name] = result
	}
	for name, field := range map[string]string{"user alice": "credentials", "identityprovider corp": "clientSecret"} {
		assert.Equal(t, "updated", results[name].Action, name)
		assert.Contains(t, results[name].Warning, "write-only", name)
		assert.Contains(t, results[name].Warning, field, name)
		assert.Equal(t, http.StatusNoContent, results[name].Status, name)
	}
	assert.Equal(t, "unchanged", results["user bob"].Action)
	assert.Empty(t, results["user bob"].Warning)
	assert.Zero(t, second.Failed)
}
