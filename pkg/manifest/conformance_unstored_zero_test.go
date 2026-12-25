package manifest_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// TestConformance_ZeroValueThatTheServerDoesNotStoreGivesAWarning (ADR 0002):
// the manifest has a zero value (an empty description) that the server does
// not store. Apply cannot know this before the write: the value of the user
// is sent. After the write the server still does not have the field, so the
// result has a warning that names the field. An apply has no memory of an
// earlier run, so each run sends the value again: the warning says so.
func TestConformance_ZeroValueThatTheServerDoesNotStoreGivesAWarning(t *testing.T) {
	fk := newFakeKeycloak(t)
	fk.dropZeroFields = []string{"description"}
	fk.Seed("POST", "/admin/realms", map[string]interface{}{"realm": "demo"})
	service := newServiceForTest(t, fk.URL())
	client := func(description string) []manifest.Resource {
		return []manifest.Resource{{Type: "client", Realm: "demo", Data: map[string]interface{}{"clientId": "app", "description": description, "attributes": map[string]interface{}{"use.refresh.tokens": "false"}}}}
	}
	first, err := service.Apply(context.Background(), client(""), nil, manifest.ApplyOptions{})
	require.NoError(t, err)
	require.Equal(t, map[string]int{"created": 1}, conformanceActions(first))

	for run := 2; run <= 3; run++ {
		report, err := service.Apply(context.Background(), client(""), nil, manifest.ApplyOptions{})
		require.NoError(t, err)
		require.Len(t, report.Results, 1, "run %d", run)
		result := report.Results[0]
		assert.Equal(t, "updated", result.Action, "run %d: the value of the user is sent", run)
		assert.Contains(t, result.Warning, `"description"`, "run %d: the warning names the field", run)
		assert.Contains(t, result.Warning, "does not store", "run %d", run)
		assert.NotContains(t, result.Warning, "attributes", "run %d: the server stores this zero value", run)
		assert.Zero(t, report.Failed)
	}

	// A value that the server stores gives no warning.
	report, err := service.Apply(context.Background(), client("my app"), nil, manifest.ApplyOptions{})
	require.NoError(t, err)
	assert.Equal(t, "updated", report.Results[0].Action)
	assert.Empty(t, report.Results[0].Warning)
}
