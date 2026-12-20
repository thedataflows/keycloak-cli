package manifest

import (
	"context"
	"fmt"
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
	for _, failure := range fetched.Failures {
		if !failure.NotFound {
			return ComparisonReport{}, fmt.Errorf("incomplete comparison: %s", failure)
		}
	}

	// A fetch with a depth returns each child type and the relationships of
	// the parents. Only what the manifest has is compared.
	nested := make(map[string]struct{})
	types := make(map[string]struct{})
	for _, resource := range resources {
		nested[resource.Type+"<"+resource.ParentType] = struct{}{}
		types[resource.Type] = struct{}{}
	}
	// The owner type of a relationship kind is fetched only for its
	// relationships: its objects are not compared when the manifest has none.
	owners := make(map[string]struct{})
	for _, rel := range relationships {
		if kind, ok := s.Spec().Registry().ByName(rel.Kind); ok {
			if _, inManifest := types[kind.ResourceA]; !inManifest {
				owners[kind.ResourceA] = struct{}{}
			}
		}
	}
	fetched.Resources = slices.DeleteFunc(fetched.Resources, func(resource Resource) bool {
		if _, ownerOnly := owners[resource.Type]; ownerOnly {
			return true
		}
		_, inManifest := nested[resource.Type+"<"+resource.ParentType]
		return resource.ParentType != "" && !inManifest
	})
	if len(relationships) == 0 {
		fetched.Relationships = nil
	}
	return compareRoundTrip(resources, relationships, fetched), nil
}

// compareFetchResources returns the types that a compare fetches: the types
// of the manifest, the types that its relationships connect, and the type
// that owns each relationship kind (the realm of a default group): a fetch
// reads the relationships of the objects that it fetches.
func (s *service) compareFetchResources(resources []Resource, relationships []RelationshipOperation) string {
	resourceSet := make(map[string]struct{})
	for _, resource := range resources {
		if resource.Type != "" {
			resourceSet[resource.Type] = struct{}{}
		}
	}
	for _, rel := range relationships {
		for _, resourceType := range s.Spec().RelationshipParamTypes(rel.Kind) {
			resourceSet[resourceType] = struct{}{}
		}
		if kind, ok := s.Spec().Registry().ByName(rel.Kind); ok && kind.ResourceA != "" {
			resourceSet[kind.ResourceA] = struct{}{}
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
			if id, name := stringID(parent.Data, "id"), s.Spec().NameOf(parent); (id != "" && slices.Contains(names, id)) || (name != "" && slices.Contains(names, name)) {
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
