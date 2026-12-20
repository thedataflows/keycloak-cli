package manifest_test

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/pkg/manifest"
)

// TestConformance_RoundTripSubsets is the compliance check of ADR 0003 for
// mixed subsets of object types: each type of the conformance manifest alone
// and each pair of its types, with relationships. The canonical export of
// the subset is applied on its server (no create, no failure, no write) and
// on an other server that has the same objects with other ids (no failure,
// no warning, and a second apply sends no write): the export has names, so
// the other server finds the objects that are not in the subset.
func TestConformance_RoundTripSubsets(t *testing.T) {
	ctx := context.Background()
	seedResources, _ := conformanceManifest(true)
	seen := map[string]struct{}{}
	for _, resource := range seedResources {
		seen[resource.Type] = struct{}{}
	}
	delete(seen, "realm")
	types := slices.Sorted(maps.Keys(seen))
	var subsets []string
	for i, first := range types {
		subsets = append(subsets, first)
		for _, second := range types[i+1:] {
			subsets = append(subsets, first+","+second)
		}
	}

	// The subsets are in groups that run in parallel. Each group has its own
	// two servers: server A with the objects, and server B with the same
	// objects and other ids. An export of a subset changes nothing on the two
	// servers, so a group can share them. The services are made here, before
	// the parallel part: a new service sets the token of the test process.
	const groups = 4
	for group := 0; group < groups; group++ {
		serverA := newFakeKeycloak(t)
		serviceA := newServiceForTest(t, serverA.URL())
		serverB, serviceB := emptyServer(t)

		t.Run(fmt.Sprintf("group-%d", group), func(t *testing.T) {
			t.Parallel()
			resources, relationships := conformanceManifest(true)
			seeded, err := serviceA.Apply(ctx, resources, relationships, manifest.ApplyOptions{})
			require.NoError(t, err)
			require.Empty(t, conformanceFailures(seeded))
			otherResources, otherRelationships := conformanceManifest(false)
			other, err := serviceB.Apply(ctx, otherResources, otherRelationships, manifest.ApplyOptions{})
			require.NoError(t, err)
			require.Empty(t, conformanceFailures(other))

			for i, subset := range subsets {
				if i%groups != group {
					continue
				}
				t.Run(subset, func(t *testing.T) {
					query := manifest.FetchQuery{Realm: "demo", Resources: subset, IncludeRelationships: true, FullRepresentation: true, Depth: 1}
					fetched, err := serviceA.Fetch(ctx, query)
					require.NoError(t, err)
					require.Empty(t, fetched.Failures)
					resources, relationships := manifest.NormalizeExport(fetched)
					require.NotEmpty(t, resources)

					ownResources, ownRelationships := cloneManifest(t, resources, relationships)
					before := serverA.Snapshot()
					serverA.ResetRequests()
					own, err := serviceA.Apply(ctx, ownResources, ownRelationships, manifest.ApplyOptions{ContinueOnError: true})
					require.NoError(t, err, "apply must accept the export")
					assert.Empty(t, conformanceFailures(own), "own server")
					assert.Zero(t, conformanceActions(own)["created"], "own server: %v", conformanceActions(own))
					assert.Empty(t, serverA.Writes(), "own server")
					assert.Equal(t, before, serverA.Snapshot(), "the import of an export must not change its server")

					for run := 1; run <= 2; run++ {
						copyResources, copyRelationships := cloneManifest(t, resources, relationships)
						serverB.ResetRequests()
						report, err := serviceB.Apply(ctx, copyResources, copyRelationships, manifest.ApplyOptions{ContinueOnError: true})
						require.NoError(t, err)
						assert.Empty(t, conformanceFailures(report), "other server, run %d", run)
						assert.Zero(t, conformanceActions(report)["warning"], "other server, run %d: %v", run, report.Results)
						if run == 2 {
							assert.Empty(t, serverB.Writes(), "other server, run 2 sends no write")
						}
					}
					exported, err := serviceB.Fetch(ctx, query)
					require.NoError(t, err)
					copyResources, copyRelationships := manifest.NormalizeExport(exported)
					comparison := manifest.CompareRoundTrip(serviceB.Spec(), resources, relationships, copyResources, copyRelationships)
					assert.True(t, comparison.Match, "missing %v, mismatched %v, unexpected %v, missing relationships %v, unexpected relationships %v",
						comparison.MissingResources, comparison.MismatchedResources, comparison.UnexpectedResources, comparison.MissingRelationships, comparison.UnexpectedRelationships)
				})
			}
		})
	}
	t.Logf("%d subsets: %s", len(subsets), strings.Join(subsets, " "))
}
