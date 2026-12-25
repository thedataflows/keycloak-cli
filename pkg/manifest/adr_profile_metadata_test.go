package manifest_test

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestADRUserProfileMetadata(t *testing.T) {
	const users = "/admin/realms/demo/users"
	id := conformanceID(1)
	attributes := map[string]any{"userProfileMetadata": []any{"user value"}}
	clientRoles := map[string]any{"userProfileMetadata": []any{"reader"}, "access": []any{"writer"}}
	applicationRoles := map[string]any{"userProfileMetadata": []any{"legacy"}}
	user := map[string]any{
		"id": id, "username": "alice", "firstName": "Alice",
		"attributes": attributes, "clientRoles": clientRoles, "applicationRoles": applicationRoles,
	}

	// The list includes profile metadata that the individual GET omits.
	listed := maps.Clone(user)
	metadata := map[string]any{"attributes": []any{map[string]any{"name": "firstName"}}}
	listed["userProfileMetadata"] = metadata
	var itemReads, writes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method != http.MethodGet:
			writes.Add(1)
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == users:
			writeJSON(t, w, []any{listed})
		case r.URL.Path == users+"/"+id:
			itemReads.Add(1)
			writeJSON(t, w, user)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service := newServiceForTest(t, server.URL)
	raw, err := service.Fetch(t.Context(), manifest.FetchQuery{Realm: "demo", Resources: "user", FullRepresentation: true})
	require.NoError(t, err)
	require.Empty(t, raw.Failures)
	require.Len(t, raw.Resources, 1)
	resources, links := manifest.NormalizeExport(raw)
	require.Len(t, resources, 1)
	assert.Equal(t, metadata, raw.Resources[0].Data["userProfileMetadata"], "raw API data must stay intact")
	assert.NotContains(t, resources[0].Data, "userProfileMetadata", "server metadata is not desired state")
	assert.Equal(t, attributes, resources[0].Data["attributes"])
	assert.Equal(t, clientRoles, resources[0].Data["clientRoles"], "client IDs are not profile metadata")
	assert.Equal(t, applicationRoles, resources[0].Data["applicationRoles"], "legacy client IDs must survive export")
	assert.Equal(t, "Alice", resources[0].Data["firstName"])

	for range 2 {
		before := itemReads.Load()
		report, err := service.Apply(t.Context(), resources, links, manifest.ApplyOptions{})
		require.NoError(t, err)
		require.Greater(t, itemReads.Load(), before, "apply must compare the item GET with the exported user")
		assert.Equal(t, map[string]int{"unchanged": 1}, conformanceActions(report))
		assert.Zero(t, writes.Load(), "profile metadata alone must not trigger a write")
	}
}
