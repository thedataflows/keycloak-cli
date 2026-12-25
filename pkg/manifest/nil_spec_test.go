package manifest_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// TestExportedFunctionsRefuseANilSpec: a function that needs the registry
// does not work with no spec. The functions with an error result return an
// error. The functions with no error result stop with a message that says
// what to pass: a nil spec is a mistake of the caller, not a state of the data.
func TestExportedFunctionsRefuseANilSpec(t *testing.T) {
	_, err := manifest.LoadPaths(nil, []string{t.TempDir()})
	require.ErrorContains(t, err, "spec is nil")
	_, _, err = manifest.ParseRelationshipManifest(nil, []byte(`{"relationships":[]}`))
	require.ErrorContains(t, err, "spec is nil")

	for name, call := range map[string]func(){
		"NormalizeForApply":  func() { manifest.NormalizeForApply(nil, nil, nil) },
		"NormalizeRoundTrip": func() { manifest.NormalizeRoundTrip(nil, nil, nil) },
		"CompareRoundTrip":   func() { manifest.CompareRoundTrip(nil, nil, nil, nil, nil) },
		"NormalizeExport":    func() { manifest.NormalizeExport(manifest.FetchReport{}) },
	} {
		assert.PanicsWithValue(t, "manifest."+name+": spec is nil: pass the Spec of the service (Service.Spec), or a report of Service.Fetch", call, name)
	}
}

// TestFetchChildren_ReportHasTheSpecOfItsService: the report of
// FetchChildren gives a canonical export, as the report of Fetch does.
func TestFetchChildren_ReportHasTheSpecOfItsService(t *testing.T) {
	fk := newFakeKeycloak(t)
	fk.Seed("POST", "/admin/realms", map[string]interface{}{"realm": "demo"})
	_, clientID := fk.Seed("POST", "/admin/realms/demo/clients", map[string]interface{}{"clientId": "app"})
	fk.Seed("POST", "/admin/realms/demo/clients/"+clientID+"/roles", map[string]interface{}{"name": "reader"})
	service := newServiceForTest(t, fk.URL())

	parent := manifest.Resource{Type: "client", Realm: "demo", Data: map[string]interface{}{"id": clientID, "clientId": "app"}}
	report, err := service.FetchChildren(context.Background(), parent, "role", manifest.ChildFetchQuery{})
	require.NoError(t, err)
	require.Empty(t, report.Failures)
	var resources []manifest.Resource
	require.NotPanics(t, func() { resources, _ = manifest.NormalizeExport(report) })
	require.Len(t, resources, 1)
	assert.Equal(t, "reader", resources[0].Data["name"])

	// The report of a fetch that fails has the spec too.
	missing, err := service.FetchChildren(context.Background(), manifest.Resource{Type: "client", Realm: "demo", Data: map[string]interface{}{"id": "no-such-id"}}, "role", manifest.ChildFetchQuery{})
	require.NoError(t, err)
	require.NotEmpty(t, missing.Failures)
	require.NotPanics(t, func() { manifest.NormalizeExport(missing) })
}
