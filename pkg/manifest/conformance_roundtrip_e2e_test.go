package manifest_test

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// TestConformance_RoundTripIsIdempotent is the compliance check of ADR 0003,
// end to end: fetch, write the export to a file, load the file, apply it on
// the server that it came from, fetch again. The canonical export and the raw
// export must both come back with no create, no failure and no change.
func TestConformance_RoundTripIsIdempotent(t *testing.T) {
	for _, form := range []string{"canonical", "raw"} {
		t.Run(form, func(t *testing.T) {
			ctx := context.Background()
			fk := newFakeKeycloak(t)
			service := newServiceForTest(t, fk.URL())
			seedResources, seedRelationships := conformanceManifest(true)
			seeded, err := service.Apply(ctx, seedResources, seedRelationships, manifest.ApplyOptions{})
			require.NoError(t, err)
			require.Empty(t, conformanceFailures(seeded))

			seen := map[string]struct{}{}
			for _, resource := range seedResources {
				seen[resource.Type] = struct{}{}
			}
			query := manifest.FetchQuery{
				Realm:                "demo",
				Resources:            strings.Join(slices.Sorted(maps.Keys(seen)), ","),
				IncludeRelationships: true,
				FullRepresentation:   true,
				Depth:                1, // the nested objects: client role, child group
			}
			export := func() ([]manifest.Resource, []manifest.RelationshipOperation) {
				fetched, err := service.Fetch(ctx, query)
				require.NoError(t, err)
				require.Empty(t, fetched.Failures)
				if form == "canonical" {
					return manifest.NormalizeForApply(service.Spec(), fetched.Resources, fetched.Relationships)
				}
				return fetched.Resources, fetched.Relationships
			}

			resources, relationships := export()
			for _, seed := range seedResources {
				assert.True(t, slices.ContainsFunc(resources, func(r manifest.Resource) bool {
					return r.Type == seed.Type && r.ParentType == seed.ParentType && bundledSpec(t).NameOf(r) == bundledSpec(t).NameOf(seed)
				}), "the export has no %s %s (parent type %q)", seed.Type, bundledSpec(t).NameOf(seed), seed.ParentType)
			}
			require.NotEmpty(t, relationships)
			data, err := json.Marshal(map[string]interface{}{"resources": resources, "relationships": relationships})
			require.NoError(t, err)
			file := filepath.Join(t.TempDir(), "export.json")
			require.NoError(t, os.WriteFile(file, data, 0o600))
			loaded, err := manifest.LoadPaths(service.Spec(), []string{file})
			require.NoError(t, err)
			require.Len(t, loaded.Resources, len(resources))
			require.Len(t, loaded.Relationships, len(relationships))

			before := fk.Snapshot()
			fk.ResetRequests()
			report, err := service.Apply(ctx, loaded.Resources, loaded.Relationships, manifest.ApplyOptions{ContinueOnError: true})
			require.NoError(t, err, "apply must accept the export")
			assert.Empty(t, conformanceFailures(report))
			assert.Empty(t, fk.Writes(), "the import of an export sends no write to its server")
			assert.Zero(t, report.Failed)
			assert.Zero(t, conformanceActions(report)["created"], "%v", conformanceActions(report))
			assert.Equal(t, before, fk.Snapshot(), "the import of an export must not change its server")

			againResources, againRelationships := export()
			assert.Equal(t, resources, againResources, "the two exports must be equal")
			assert.Equal(t, relationships, againRelationships, "the two exports must be equal")

			// Compare, as the compare command does it: the file against the server.
			// The file is loaded again: the apply above wrote the ids of the server
			// in the data of its manifest.
			expected, err := manifest.LoadPaths(service.Spec(), []string{file})
			require.NoError(t, err)
			comparison, err := service.Compare(ctx, "demo", expected.Resources, expected.Relationships)
			require.NoError(t, err)
			assert.True(t, comparison.Match, "missing %v, mismatched %v, unexpected %v, missing relationships %v, unexpected relationships %v",
				comparison.MissingResources, comparison.MismatchedResources, comparison.UnexpectedResources, comparison.MissingRelationships, comparison.UnexpectedRelationships)
		})
	}
}
