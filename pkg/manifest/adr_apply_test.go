package manifest_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// The server supplies nested defaults, keeps false and "0", but drops an
// empty description. Applying the same values must not change its state.
func TestADRStoredAndOmittedZeroValues(t *testing.T) {
	fk, apply := partialManifestServer(t)
	fk.dropZeroFields = []string{"description"}
	client := func() manifest.Resource {
		return manifest.Resource{Type: "client", Realm: "demo", Data: map[string]any{
			"clientId": "app", "enabled": false, "attributes": map[string]any{"timeout": "0"},
		}}
	}
	initial := client()
	initial.Data["enabled"] = true
	initial.Data["description"] = "remove me"
	require.Equal(t, 1, conformanceActions(apply(initial))["created"])

	// Clearing a stored value is a real update, even when the new value is zero.
	clear := client()
	clear.Data["description"] = ""
	require.Equal(t, 1, conformanceActions(apply(clear))["updated"])
	stored := fk.Objects("/admin/realms/demo/clients")
	require.Len(t, stored, 1)
	assert.NotContains(t, stored[0], "description")
	assert.Equal(t, false, stored[0]["enabled"])
	assert.Subset(t, stored[0]["attributes"], map[string]any{"timeout": "0", "backchannel.logout.session.required": "true"})
	before := fk.Snapshot()

	repeat := apply(clear)
	require.Len(t, repeat.Results, 1)
	assert.Equal(t, "updated", repeat.Results[0].Action)
	assert.Contains(t, repeat.Results[0].Warning, "does not store")
	assert.Contains(t, repeat.Results[0].Warning, `"description"`)
	assert.NotContains(t, repeat.Results[0].Warning, "enabled")
	assert.Len(t, fk.Writes(), 1)
	assert.Equal(t, before, fk.Snapshot())

	// Once the unobservable field is omitted, the stored zeros suffice.
	assert.Equal(t, map[string]int{"unchanged": 1}, conformanceActions(apply(client())))
	assert.Empty(t, fk.Writes())
	assert.Equal(t, before, fk.Snapshot())
}

// A GET cannot distinguish the current credential from a rotated one. Check
// both the public export and the private state of the fake after each write.
func TestADRWriteOnlyReplayAndRotation(t *testing.T) {
	fk := newFakeKeycloak(t)
	gapRealm(t, fk)
	apply := func(secret string) manifest.ApplyResult {
		t.Helper()
		user := manifest.Resource{Type: "user", Realm: "demo", Data: map[string]any{"username": "alice"}}
		if secret != "" {
			user.Data["credentials"] = []any{map[string]any{"type": "password", "value": secret}}
		}
		fk.ResetRequests()
		service := newServiceForTest(t, fk.URL())
		report, err := service.Apply(t.Context(), []manifest.Resource{user}, nil, manifest.ApplyOptions{})
		require.NoError(t, err)
		require.Zero(t, report.Failed)
		require.Len(t, report.Results, 1)
		if secret != "" {
			data, err := json.Marshal(report)
			require.NoError(t, err)
			assert.NotContains(t, string(data), secret)
		}
		return report.Results[0]
	}
	export := func() manifest.Resource {
		t.Helper()
		service := newServiceForTest(t, fk.URL())
		fetched, err := service.Fetch(t.Context(), manifest.FetchQuery{Realm: "demo", Resources: "user"})
		require.NoError(t, err)
		require.Empty(t, fetched.Failures)
		resources, _ := manifest.NormalizeExport(fetched)
		require.Len(t, resources, 1)
		assert.NotContains(t, resources[0].Data, "credentials")
		return resources[0]
	}

	const original = "test-password-a"
	require.Equal(t, "created", apply(original).Action)
	before := export()
	private := fk.Snapshot()
	for _, value := range []string{original, "test-password-b"} {
		result := apply(value)
		assert.Equal(t, "updated", result.Action)
		assert.Contains(t, result.Warning, "write-only")
		assert.Contains(t, result.Warning, "credentials")
		assert.Len(t, fk.Writes(), 1)
		assert.Equal(t, before, export())
		stored := fk.Objects("/admin/realms/demo/users")
		require.Len(t, stored, 1)
		assert.Equal(t, []any{map[string]any{"type": "password", "value": value}}, stored[0]["credentials"])
		if value == original {
			assert.Equal(t, private, fk.Snapshot())
		}
	}
	rotated := fk.Snapshot()
	assert.Equal(t, "unchanged", apply("").Action)
	assert.Empty(t, fk.Writes())
	assert.Equal(t, rotated, fk.Snapshot(), "omitting credentials must not clear them")
}
