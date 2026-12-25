package manifest_test

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// conformanceExport seeds server A with the manifest of the round-trip test
// (ids of another server, lists of strings) and returns its canonical export,
// and a function that makes the canonical export of any server.
func conformanceExport(t *testing.T) (resources []manifest.Resource, relationships []manifest.RelationshipOperation, export func(manifest.Service) ([]manifest.Resource, []manifest.RelationshipOperation)) {
	t.Helper()
	ctx := context.Background()
	serverA := newFakeKeycloak(t)
	serverA.serverDefaults = true
	serviceA := newServiceForTest(t, serverA.URL())
	seedResources, seedRelationships := conformanceManifest(true)
	seen := map[string]struct{}{}
	for _, resource := range seedResources {
		seen[resource.Type] = struct{}{}
		switch bundledSpec(t).NameOf(resource) {
		case "app":
			resource.Data["redirectUris"] = []interface{}{"https://b.test/*", "https://a.test/*"}
			resource.Data["webOrigins"] = []interface{}{"https://b.test", "https://a.test"}
		case "ldap":
			resource.Data["config"] = map[string]interface{}{"connectionUrl": []interface{}{"ldap://b.test", "ldap://a.test"}}
		}
	}
	seeded, err := serviceA.Apply(ctx, seedResources, seedRelationships, manifest.ApplyOptions{})
	require.NoError(t, err)
	require.Empty(t, conformanceFailures(seeded))

	query := manifest.FetchQuery{
		Realm:                "demo",
		Resources:            strings.Join(slices.Sorted(maps.Keys(seen)), ","),
		IncludeRelationships: true,
		FullRepresentation:   true,
		Depth:                1, // the nested objects: client role, child group
	}
	export = func(service manifest.Service) ([]manifest.Resource, []manifest.RelationshipOperation) {
		fetched, err := service.Fetch(ctx, query)
		require.NoError(t, err)
		require.Empty(t, fetched.Failures)
		return manifest.NormalizeForApply(serviceA.Spec(), fetched.Resources, fetched.Relationships)
	}
	resources, relationships = export(serviceA)
	for _, seed := range seedResources {
		require.True(t, slices.ContainsFunc(resources, func(r manifest.Resource) bool {
			return r.Type == seed.Type && r.ParentType == seed.ParentType && bundledSpec(t).NameOf(r) == bundledSpec(t).NameOf(seed)
		}), "the export has no %s %s (parent type %q)", seed.Type, bundledSpec(t).NameOf(seed), seed.ParentType)
	}
	require.NotEmpty(t, relationships)
	return resources, relationships, export
}

// cloneManifest returns a deep copy: an apply changes the data of its manifest.
func cloneManifest(t *testing.T, resources []manifest.Resource, relationships []manifest.RelationshipOperation) ([]manifest.Resource, []manifest.RelationshipOperation) {
	t.Helper()
	data, err := json.Marshal(map[string]interface{}{"resources": resources, "relationships": relationships})
	require.NoError(t, err)
	var copied struct {
		Resources     []manifest.Resource              `json:"resources"`
		Relationships []manifest.RelationshipOperation `json:"relationships"`
	}
	require.NoError(t, json.Unmarshal(data, &copied))
	return copied.Resources, copied.Relationships
}

// emptyServer starts server B: an empty server with other ids than server A,
// that shows its set fields (fakeSetFields) in an other order.
func emptyServer(t *testing.T) (*fakeKeycloak, manifest.Service) {
	t.Helper()
	serverB := newFakeKeycloak(t)
	serverB.idPrefix, serverB.serverDefaults, serverB.reorderLists = "bbbbbbbb", true, true
	return serverB, newServiceForTest(t, serverB.URL())
}

// TestConformance_ExportAppliesToEmptyServer is the second part of the
// compliance check of ADR 0003: the canonical export of server A is applied
// on the empty server B. A second apply creates nothing, fails nothing and
// sends no write, and the export of B has all that the export of A has. B
// shows its set fields in an other order: that is not a difference, also for
// the built-in client that refuses an update.
func TestConformance_ExportAppliesToEmptyServer(t *testing.T) {
	ctx := context.Background()
	resources, relationships, export := conformanceExport(t)
	data, err := json.Marshal(map[string]interface{}{"resources": resources, "relationships": relationships})
	require.NoError(t, err)
	assert.NotContains(t, string(data), "00000000-0000-4000-8000-", "the canonical export has no id of its server")
	assert.NotContains(t, string(data), conformanceID(0)[:9], "the canonical export has no id of the seed")

	serverB, serviceB := emptyServer(t)
	firstResources, firstRelationships := cloneManifest(t, resources, relationships)
	first, err := serviceB.Apply(ctx, firstResources, firstRelationships, manifest.ApplyOptions{ContinueOnError: true})
	require.NoError(t, err, "apply must accept the export")
	assert.Empty(t, conformanceFailures(first), "run 1")
	assert.Zero(t, first.Failed, "run 1")
	assert.Zero(t, conformanceActions(first)["warning"], "run 1: %v", first.Results)

	before := serverB.Snapshot()
	serverB.ResetRequests()
	secondResources, secondRelationships := cloneManifest(t, resources, relationships)
	second, err := serviceB.Apply(ctx, secondResources, secondRelationships, manifest.ApplyOptions{ContinueOnError: true})
	require.NoError(t, err)
	assert.Empty(t, conformanceFailures(second), "run 2")
	assert.Zero(t, second.Failed, "run 2")
	assert.Zero(t, conformanceActions(second)["created"], "run 2: %v", conformanceActions(second))
	assert.Empty(t, serverB.Writes(), "run 2 sends no write")
	assert.Equal(t, before, serverB.Snapshot(), "run 2 must not change the server")

	// The export of B has each object and each value of the export of A (the
	// subset rule of compare: B can add values by itself).
	copyResources, copyRelationships := export(serviceB)
	assert.Len(t, copyResources, len(resources))
	comparison := manifest.CompareRoundTrip(serviceB.Spec(), resources, relationships, copyResources, copyRelationships)
	assert.True(t, comparison.Match, "missing %v, mismatched %v, unexpected %v, missing relationships %v, unexpected relationships %v",
		comparison.MissingResources, comparison.MismatchedResources, comparison.UnexpectedResources, comparison.MissingRelationships, comparison.UnexpectedRelationships)
}

// TestConformance_DeleteOfExportOnOtherServer (ADR 0002): a delete run with
// the export of server A, without the realm, on server B that has the same
// objects with other ids. Run 1 deletes each object that is not built-in,
// children before parents, with no failure and no not-found. Run 2 finds nothing.
func TestConformance_DeleteOfExportOnOtherServer(t *testing.T) {
	for _, form := range []string{"canonical", "ids of server A"} {
		t.Run(form, func(t *testing.T) {
			ctx := context.Background()
			resources, relationships, _ := conformanceExport(t)
			serverB, serviceB := emptyServer(t)
			appliedResources, appliedRelationships := cloneManifest(t, resources, relationships)
			applied, err := serviceB.Apply(ctx, appliedResources, appliedRelationships, manifest.ApplyOptions{ContinueOnError: true})
			require.NoError(t, err)
			require.Zero(t, applied.Failed, "%v", conformanceFailures(applied))

			inRealm := func() ([]manifest.Resource, []manifest.RelationshipOperation) {
				all, links := cloneManifest(t, resources, relationships)
				all = slices.DeleteFunc(all, func(r manifest.Resource) bool { return r.Type == "realm" })
				if form != "canonical" {
					// Each object has an id that server B does not know (an identity provider has no id).
					for i := range all {
						if all[i].Type != "identityprovider" {
							all[i].Data["id"] = conformanceID(100 + i)
						}
					}
				}
				return all, links
			}
			options := manifest.ApplyOptions{Delete: true, ContinueOnError: true}
			deleteResources, deleteRelationships := inRealm()
			first, err := serviceB.Apply(ctx, deleteResources, deleteRelationships, options)
			require.NoError(t, err)
			assert.Empty(t, conformanceFailures(first), "run 1")
			assert.Zero(t, first.Failed, "run 1")
			for _, result := range first.Results {
				switch {
				case result.Resource == "relationship":
					assert.Equal(t, "skipped", result.Action, "%s goes with its object", result.Name)
				case result.Name == fakeBuiltInClient:
					assert.Equal(t, "skipped", result.Action, "a built-in object stays")
				default:
					assert.Equal(t, "deleted", result.Action, "%s %s", result.Resource, result.Name)
				}
			}
			for _, path := range []string{"users", "groups", "roles", "client-scopes", "identity-provider/instances", "organizations", "components", "authentication/flows"} {
				assert.Empty(t, serverB.Objects("/admin/realms/demo/"+path), path)
			}
			assert.Len(t, serverB.Objects("/admin/realms/demo/clients"), 1, "only the built-in client stays")

			deleteResources, deleteRelationships = inRealm()
			second, err := serviceB.Apply(ctx, deleteResources, deleteRelationships, options)
			require.NoError(t, err)
			assert.Zero(t, second.Failed, "run 2: %v", conformanceFailures(second))
			for _, result := range second.Results {
				if result.Resource != "relationship" && result.Name != fakeBuiltInClient {
					assert.Equal(t, "not-found", result.Action, "run 2: %s %s", result.Resource, result.Name)
				}
			}
		})
	}
}
