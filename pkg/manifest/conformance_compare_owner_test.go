package manifest_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// TestConformance_CompareReadsTheOwnerOfEachRelationship (ADR 0003): a
// manifest with a group and the relationship that makes it a default group
// of the realm, and with no realm object, matches its server. Compare reads
// the relationships of the type that owns each kind (the realm), also when
// the manifest has no object of that type.
func TestConformance_CompareReadsTheOwnerOfEachRelationship(t *testing.T) {
	ctx := context.Background()
	fk := newFakeKeycloak(t)
	fk.Seed("POST", "/admin/realms", map[string]interface{}{"realm": "demo"})
	service := newServiceForTest(t, fk.URL())
	state := func() ([]manifest.Resource, []manifest.RelationshipOperation) {
		return []manifest.Resource{{Type: "group", Realm: "demo", Data: map[string]interface{}{"name": "devs"}}},
			[]manifest.RelationshipOperation{{Kind: "default-group-membership", Method: "PUT", Path: "demo/default-groups/devs"}}
	}
	resources, relationships := state()
	applied, err := service.Apply(ctx, resources, relationships, manifest.ApplyOptions{})
	require.NoError(t, err)
	require.Empty(t, conformanceFailures(applied))
	require.Zero(t, conformanceActions(applied)["warning"], "%v", applied.Results)

	resources, relationships = state()
	comparison, err := service.Compare(ctx, "demo", resources, relationships)
	require.NoError(t, err)
	assert.True(t, comparison.Match, "missing %v, mismatched %v, unexpected %v, missing relationships %v, unexpected relationships %v",
		comparison.MissingResources, comparison.MismatchedResources, comparison.UnexpectedResources, comparison.MissingRelationships, comparison.UnexpectedRelationships)
}
