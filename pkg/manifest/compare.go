package manifest

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/thedataflows/keycloak-cli/pkg/kcapi"
)

// Compare reads from the realm what the manifest holds (its types, its nested
// types to the depth of the manifest, and the relationships when the manifest
// has relationships) and compares it with the manifest, as CompareRoundTrip does.
func (s *service) Compare(ctx context.Context, realm string, resources []Resource, relationships []RelationshipOperation) (ComparisonReport, error) {
	// The validation writes the template and the path parameters of each
	// relationship: the comparison needs them to change ids to names.
	relationships = slices.Clone(relationships)
	if err := kcapi.ValidateRelationshipOperations(s.Spec(), relationships); err != nil {
		return ComparisonReport{}, err
	}
	fetched, err := s.Fetch(ctx, FetchQuery{
		Realm:                realm,
		Resources:            s.compareFetchResources(resources, relationships),
		IncludeRelationships: len(relationships) > 0,
		// The nested objects of the manifest are below their parents on the server.
		Depth: s.compareFetchDepth(resources),
	})
	if err != nil {
		return ComparisonReport{}, err
	}

	// A fetch with a depth returns each child type and the relationships of
	// the parents. Only what the manifest has is compared.
	nested := make(map[string]struct{})
	for _, resource := range resources {
		nested[resource.Type+"<"+resource.ParentType] = struct{}{}
	}
	actual := slices.DeleteFunc(slices.Clone(fetched.Resources), func(resource Resource) bool {
		_, inManifest := nested[resource.Type+"<"+resource.ParentType]
		return resource.ParentType != "" && !inManifest
	})
	actualRelationships := fetched.Relationships
	if len(relationships) == 0 {
		actualRelationships = nil
	}
	return CompareRoundTrip(resources, relationships, actual, actualRelationships), nil
}

// compareFetchResources returns the types that a compare fetches: the types
// of the manifest and the types that its relationships connect.
func (s *service) compareFetchResources(resources []Resource, relationships []RelationshipOperation) string {
	resourceSet := make(map[string]struct{})
	for _, resource := range resources {
		if resource.Type != "" {
			resourceSet[resource.Type] = struct{}{}
		}
	}
	for _, rel := range relationships {
		for _, resourceType := range kcapi.RelationshipParamTypes(rel.Kind) {
			resourceSet[resourceType] = struct{}{}
		}
	}
	if len(resourceSet) == 0 {
		resourceSet[s.Spec().RootType()] = struct{}{}
	}
	return strings.Join(slices.Sorted(maps.Keys(resourceSet)), ",")
}

// compareFetchDepth returns the fetch depth that reaches each nested object
// of the manifest and no deeper object: the longest chain of parents in the
// manifest. The parent of an object is the manifest object of its parent type
// that it names (by id or by name). When the manifest does not have it, each
// object of the parent type can be the parent.
func (s *service) compareFetchDepth(resources []Resource) int {
	depths := make([]int, len(resources))
	state := make([]int, len(resources)) // 0 new, 1 in progress, 2 done
	var depth func(i int) int
	depth = func(i int) int {
		resource := resources[i]
		if state[i] != 0 || resource.ParentType == "" {
			return depths[i] // 0 for an object in progress: a cycle adds no level
		}
		state[i] = 1
		names := append(s.parentValues(resource), s.sameTypeParentValues(resource)...)
		named, ofType := -1, -1
		for j, parent := range resources {
			// A nested group names the group above it, also when its parent type is the organization.
			if j == i || (parent.Type != resource.ParentType && parent.Type != resource.Type) || parent.Realm != resource.Realm {
				continue
			}
			if id, name := stringID(parent.Data, "id"), parent.Name(); (id != "" && slices.Contains(names, id)) || (name != "" && slices.Contains(names, name)) {
				named = max(named, depth(j))
			} else if parent.Type != resource.Type {
				ofType = max(ofType, depth(j))
			}
		}
		if named < 0 {
			named = max(ofType, 0)
		}
		depths[i], state[i] = named+1, 2
		return depths[i]
	}
	deepest := 0
	for i := range resources {
		deepest = max(deepest, depth(i))
	}
	return deepest
}
