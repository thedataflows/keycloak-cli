package manifest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/internal/testutil"
	"github.com/thedataflows/keycloak-cli/pkg/kcapi"
	"github.com/thedataflows/keycloak-cli/pkg/manifest"
)

// newServiceWithOverrides returns a service on the bundled spec with the
// given relationship-overrides.yaml next to it. The registry is process-wide:
// the cleanup installs the registry of the bundled spec again.
func newServiceWithOverrides(t *testing.T, baseURL, overrides string) manifest.Service {
	t.Helper()
	newServiceForTest(t, baseURL) // sets the token of the test
	bundled := testutil.KeycloakSpecPath(t)
	specPath := filepath.Join(t.TempDir(), filepath.Base(bundled))
	require.NoError(t, os.Symlink(bundled, specPath))
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(specPath), "relationship-overrides.yaml"), []byte(overrides), 0o600))
	t.Cleanup(func() {
		_, err := manifest.NewService(manifest.Config{BaseURL: baseURL, SpecPath: bundled, Timeout: time.Second})
		require.NoError(t, err)
	})
	service, err := manifest.NewService(manifest.Config{BaseURL: baseURL, SpecPath: specPath, Timeout: time.Second})
	require.NoError(t, err)
	return service
}

// TestApply_ClientTimeoutAttributesFollowTheRegistry (ADR 0005): the client
// attributes that apply does not copy to an other realm are a rule of the
// registry. The override file disables the rule for one key: apply sends it.
func TestApply_ClientTimeoutAttributesFollowTheRegistry(t *testing.T) {
	fk := newFakeKeycloak(t)
	fk.Seed("POST", "/admin/realms", map[string]interface{}{"realm": "demo"})
	service := newServiceWithOverrides(t, fk.URL(), "fieldRules:\n  - role: not-portable\n    type: client\n    field: attributes\n    key: client.session.idle.timeout\n    disabled: true\n")

	report, err := service.Apply(context.Background(), []manifest.Resource{{Type: "client", Realm: "demo", Data: map[string]interface{}{
		"clientId": "app", "attributes": map[string]interface{}{"client.session.idle.timeout": "60", "client.session.max.lifespan": "120"},
	}}}, nil, manifest.ApplyOptions{})
	require.NoError(t, err)
	require.Empty(t, conformanceFailures(report))
	var body struct {
		Attributes map[string]interface{} `json:"attributes"`
	}
	for _, request := range fk.Requests() {
		if request.Method == http.MethodPost {
			require.NoError(t, json.Unmarshal([]byte(request.Body), &body))
		}
	}
	assert.Equal(t, map[string]interface{}{"client.session.idle.timeout": "60"}, body.Attributes)
}

// TestRoundTrip_ScalarPayloadKindFromOverrideFile (ADR 0005): the shape of a
// relationship payload comes from the registry, not from the name of the
// kind. A kind that the override file adds, with the id of an object as its
// payload, gets the name of that object in the canonical form.
func TestRoundTrip_ScalarPayloadKindFromOverrideFile(t *testing.T) {
	spec := newServiceWithOverrides(t, "http://unused.invalid", "overrides:\n  - name: x-y\n    resourceA: organization\n    resourceB: user\n    readPath: /organizations/{org-id}/x\n    writeTemplate: \"{realm}/organizations/{org-id}/x\"\n    writeMethod: POST\n    payloadField: id\n").Spec()
	const userID = "aaaaaaaa-0000-4000-8000-000000000001"
	resources := []manifest.Resource{{Type: "user", Realm: "demo", Data: map[string]interface{}{"id": userID, "username": "alice"}}}
	relationships := []manifest.RelationshipOperation{{Kind: "x-y", Method: "POST", Path: "demo/organizations/acme/x", Data: json.RawMessage(`"` + userID + `"`)}}
	_, normalized := manifest.NormalizeRoundTrip(spec, resources, relationships)
	require.Len(t, normalized, 1)
	assert.JSONEq(t, `"alice"`, string(normalized[0].Data))
}

// TestService_KeepsItsOwnRegistry (ADR 0005): each service reads the registry
// of its own spec directory. The override file of the first service disables
// the kind user-group-membership. A second service on the bundled spec does
// not change the first one: its fetch still sends no request for the groups
// of a user, and the second service still sends it.
func TestService_KeepsItsOwnRegistry(t *testing.T) {
	fk := newFakeKeycloak(t)
	fk.Seed("POST", "/admin/realms", map[string]interface{}{"realm": "demo"})
	_, userID := fk.Seed("POST", "/admin/realms/demo/users", map[string]interface{}{"username": "alice"})
	first := newServiceWithOverrides(t, fk.URL(), "overrides:\n  - name: user-group-membership\n    disabled: true\n")
	second := newServiceForTest(t, fk.URL())

	groupReads := func(service manifest.Service) int {
		t.Helper()
		fk.ResetRequests()
		fetched, err := service.Fetch(context.Background(), manifest.FetchQuery{Realm: "demo", Resources: "user", IncludeRelationships: true})
		require.NoError(t, err)
		require.Empty(t, fetched.Failures)
		count := 0
		for _, request := range fk.Requests() {
			if request.Path == "/admin/realms/demo/users/"+userID+"/groups" {
				count++
			}
		}
		return count
	}
	assert.Zero(t, groupReads(first), "the first service has the kind disabled")
	assert.Equal(t, 1, groupReads(second), "the second service has the kind of the bundled registry")
	assert.Zero(t, groupReads(first), "the first service again")
}

// TestTwoServices_ExportAndCompareUseTheirOwnRegistry (ADR 0005): a function
// with no service gets the spec as a parameter, and uses the registry of
// that spec, not the registry of the last load. The first service has an
// override directory: redirectUris of a client is not a set, and the kind
// x-y has the id of a user as its payload. The second service is on the
// bundled spec and is loaded last.
func TestTwoServices_ExportAndCompareUseTheirOwnRegistry(t *testing.T) {
	overrides := "overrides:\n  - name: x-y\n    resourceA: organization\n    resourceB: user\n    readPath: /organizations/{org-id}/x\n    writeTemplate: \"{realm}/organizations/{org-id}/x\"\n    writeMethod: POST\n    payloadField: id\n" +
		"fieldRules:\n  - role: unordered\n    type: client\n    field: redirectUris\n    disabled: true\n"
	first := newServiceWithOverrides(t, "http://unused.invalid", overrides).Spec()
	second := newServiceForTest(t, "http://unused.invalid").Spec()

	client := func() []manifest.Resource {
		return []manifest.Resource{{Type: "client", Realm: "demo", Data: map[string]interface{}{"clientId": "app", "redirectUris": []interface{}{"https://b.test/*", "https://a.test/*"}}}}
	}
	export := func(spec *kcapi.Spec) interface{} {
		resources, _ := manifest.NormalizeForApply(spec, client(), nil)
		require.Len(t, resources, 1)
		return resources[0].Data["redirectUris"]
	}
	assert.Equal(t, []interface{}{"https://b.test/*", "https://a.test/*"}, export(first), "the first spec keeps the order: its rule is disabled")
	assert.Equal(t, []interface{}{"https://a.test/*", "https://b.test/*"}, export(second), "the second spec sorts the set")
	assert.Equal(t, []interface{}{"https://b.test/*", "https://a.test/*"}, export(first), "the first spec again, after the load of the second")

	const userID = "aaaaaaaa-0000-4000-8000-000000000001"
	user := []manifest.Resource{{Type: "user", Realm: "demo", Data: map[string]interface{}{"id": userID, "username": "alice"}}}
	relationship := func(payload string) []manifest.RelationshipOperation {
		return []manifest.RelationshipOperation{{Kind: "x-y", Method: "POST", Path: "demo/organizations/acme/x", Data: json.RawMessage(`"` + payload + `"`)}}
	}
	assert.True(t, manifest.CompareRoundTrip(first, user, relationship("alice"), user, relationship(userID)).Match, "the first spec knows the payload of the kind x-y")
	assert.False(t, manifest.CompareRoundTrip(second, user, relationship("alice"), user, relationship(userID)).Match, "the second spec does not have the kind")
}
