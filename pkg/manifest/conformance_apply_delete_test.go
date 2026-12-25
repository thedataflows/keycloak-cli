package manifest_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// TestConformance_DeleteTwice is the delete part of ADR 0002: an explicit
// delete removes each object of the manifest (found by name when the manifest
// has no id or the id of another server), and a second delete reports
// not-found and fails nothing.
func TestConformance_DeleteTwice(t *testing.T) {
	for _, foreignIDs := range []bool{true, false} {
		t.Run(fmt.Sprintf("foreignIDs=%v", foreignIDs), func(t *testing.T) {
			fk := newFakeKeycloak(t)
			service := newServiceForTest(t, fk.URL())
			resources, relationships := conformanceManifest(foreignIDs)
			applied, err := service.Apply(context.Background(), resources, relationships, manifest.ApplyOptions{ContinueOnError: true})
			require.NoError(t, err)
			require.Zero(t, applied.Failed)

			// The realm stays: its delete removes all the rest in one step.
			inRealm := func() []manifest.Resource {
				all, _ := conformanceManifest(foreignIDs)
				return all[1:]
			}
			options := manifest.ApplyOptions{Delete: true, ContinueOnError: true}
			first, err := service.Apply(context.Background(), inRealm(), nil, options)
			require.NoError(t, err, "a manifest with a protocol mapper must pass the delete validation")
			assert.Empty(t, conformanceFailures(first), "run 1")
			assert.Zero(t, first.Failed, "run 1")
			for _, result := range first.Results {
				// An object below a parent that run 1 deleted before it is gone with the parent.
				assert.Contains(t, []string{"deleted", "not-found"}, result.Action, "%s %s", result.Resource, result.Name)
			}
			assert.GreaterOrEqual(t, conformanceActions(first)["deleted"], 9, "the objects without a deleted parent: %v", first.Results)
			for _, path := range []string{"users", "clients", "groups", "roles", "client-scopes", "identity-provider/instances", "organizations", "components", "authentication/flows"} {
				assert.Empty(t, fk.Objects("/admin/realms/demo/"+path), path)
			}

			fk.ResetRequests()
			second, err := service.Apply(context.Background(), inRealm(), nil, options)
			require.NoError(t, err)
			assert.Zero(t, second.Failed, "run 2")
			assert.Equal(t, map[string]int{"not-found": len(second.Results)}, conformanceActions(second), "run 2")
		})
	}
}

// TestConformance_FailedResultWithoutStatusIsCounted: a request that fails
// before the server gives a status (status 0) is a failure in the report.
func TestConformance_FailedResultWithoutStatusIsCounted(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		// Cut the connection: the create has no HTTP status.
		connection, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = connection.Close()
		}
	}))
	defer server.Close()

	service := newServiceForTest(t, server.URL)
	report, err := service.Apply(context.Background(), []manifest.Resource{{
		Type: "role", Realm: "demo", Data: map[string]interface{}{"name": "auditor"},
	}}, nil, manifest.ApplyOptions{ContinueOnError: true})
	require.NoError(t, err)
	require.Len(t, report.Results, 1)
	assert.Equal(t, "failed", report.Results[0].Action)
	assert.Zero(t, report.Results[0].Status, "the failure has no HTTP status")
	assert.Equal(t, 1, report.Failed)
}
