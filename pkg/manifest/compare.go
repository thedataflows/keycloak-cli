package manifest

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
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
		FullRepresentation:   true,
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

	// Keep lookup objects as references so both sides can resolve IDs to names
	// without comparing objects outside the manifest selection.
	index := buildResourceIndex(s.Spec(), slices.Concat(resources, fetched.Resources, fetched.References))
	selected := make(map[[3]string]bool)
	resources = slices.Clone(resources)
	for i, resource := range resources {
		resources[i] = s.compareRootChild(resource, index[resource.Realm])
		selected[s.compareScope(resources[i], index[resource.Realm])] = true
	}
	compared := fetched.Resources[:0]
	for _, resource := range fetched.Resources {
		resource = s.compareRootChild(resource, index[resource.Realm])
		if selected[s.compareScope(resource, index[resource.Realm])] {
			compared = append(compared, resource)
		} else {
			fetched.References = append(fetched.References, resource)
		}
	}
	fetched.Resources = compared
	if len(relationships) == 0 {
		fetched.Relationships = nil
	}
	return compareRoundTrip(resources, relationships, fetched), nil
}

// A depth read adds the root binding that a direct read leaves implicit.
func (s *service) compareRootChild(resource Resource, index resourceIndex) Resource {
	if resource.ParentType == "" || resource.ParentType != s.Spec().RootType() {
		return resource
	}
	for field := range s.Spec().RootResource(resource.Realm).Data {
		value := stringID(resource.Data, field)
		if resource.Realm != "" && (value == resource.Realm || index.lookup(resource.ParentType, value) == resource.Realm) {
			resource.Data = maps.Clone(resource.Data)
			delete(resource.Data, field)
		}
	}
	resource.ParentType = ""
	return resource
}

// Select the whole collection under each declared parent, including extra copies.
func (s *service) compareScope(resource Resource, index resourceIndex) [3]string {
	if resource.ParentType == "" {
		return [3]string{resource.Type}
	}
	values := s.parentValues(resource)
	for i, value := range values {
		if name := index.lookup(resource.ParentType, value); name != "" {
			values[i] = name
		}
	}
	return [3]string{resource.Type, resource.ParentType, strings.Join(values, "|")}
}

// compareFetchResources returns the types that a compare fetches: the types
// of the manifest, the types that its relationships connect, and the type
// that owns each relationship kind (the realm of a default group): a fetch
// reads the relationships of the objects that it fetches.
func (s *service) compareFetchResources(resources []Resource, relationships []RelationshipOperation) string {
	resourceSet := make(map[string]struct{})
	for _, resource := range resources {
		seed := resource.Type
		// A direct read of a type such as role lists the realm collection.
		// Start at its declared parent to reach the scoped collection instead.
		if isScopedParent(s.Spec(), resource) {
			if paths, listable := s.nestedCollectionPaths(resource.Type); listable && len(paths) == 0 {
				seed = resource.ParentType
			}
		}
		if seed != "" {
			resourceSet[seed] = struct{}{}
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
	parents := parentPositions(s.Spec(), resources)
	type scopeDepth struct {
		pending []int
		deepest int
	}
	scopes := make(map[[2]string]*scopeDepth)
	for i, resource := range resources {
		if resource.ParentType == "" {
			continue // Top-level objects always have depth zero.
		}
		key := [2]string{resource.Type, resource.Realm}
		if scopes[key] == nil {
			scopes[key] = new(scopeDepth)
		}
		scopes[key].pending = append(scopes[key].pending, i)
	}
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
		// A group may name another group even when its parent type is organization.
		var matches [][]int
		for _, name := range names {
			matches = append(matches, parents[scopedID{resource.Type, resource.Realm, name}])
			if resource.ParentType != resource.Type {
				matches = append(matches, parents[scopedID{resource.ParentType, resource.Realm, name}])
			}
		}
		var fallback *scopeDepth
		if resource.ParentType != resource.Type {
			fallback = scopes[[2]string{resource.ParentType, resource.Realm}]
		}

		// Merge the position lists in input order so cycles keep the same depth.
		// Share the fallback cursor: each scope needs only one full traversal.
		named := -1
		for {
			j, next := len(resources), -1
			for k, positions := range matches {
				if len(positions) > 0 && positions[0] < j {
					j, next = positions[0], k
				}
			}
			if fallback != nil && len(fallback.pending) > 0 && fallback.pending[0] < j {
				j = fallback.pending[0]
				fallback.pending = fallback.pending[1:]
				depth(j)
				continue
			}
			if next < 0 {
				break
			}
			matches[next] = matches[next][1:]
			if j != i {
				named = max(named, depth(j))
			}
		}
		if named < 0 && fallback != nil {
			named = fallback.deepest
		}
		depths[i], state[i] = max(named, 0)+1, 2
		scope := scopes[[2]string{resource.Type, resource.Realm}]
		scope.deepest = max(scope.deepest, depths[i])
		return depths[i]
	}
	deepest := 0
	for i := range resources {
		deepest = max(deepest, depth(i))
	}
	return deepest
}
