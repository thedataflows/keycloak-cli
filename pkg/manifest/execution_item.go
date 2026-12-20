package manifest

import (
	"context"
	"fmt"
)

// An item can have no collection GET of its own. Its alternate list names
// items by ID under a parent that the writable body also references.
func (s *service) itemEnumerator(kind string) (path, parentField string) {
	resolver := s.Spec().Resolver()
	for _, ref := range s.fieldReferences() {
		if ref.Type != kind || !ref.ByID || ref.MapValues || ref.Target == kind {
			continue
		}
		for _, route := range resolver.SiblingCollectionPaths(kind) {
			parents := resolver.PathParents(route)
			if len(parents) == 1 && parents[0].Type == ref.Target && resolver.CollectionType(route) != kind {
				return route, ref.Field
			}
		}
	}
	return "", ""
}

// Read the writable representation, not the list view. A summary with no
// scoped identifier can still be displayed, but cannot identify a replay.
func (s *service) listedItem(ctx context.Context, item Resource, view string) (Resource, error) {
	id := stringID(item.Data, "id")
	if _, key := s.Spec().ScopedIdentifier(Resource{Type: view, Data: item.Data}); key == "" || id == "" {
		return item, nil
	}
	operationCtx, cancel := s.operationContext(ctx)
	defer cancel()
	full, found, err := s.specClient.FetchResource(operationCtx, item)
	if err == nil && !found {
		err = fmt.Errorf("missing %s item %q from %s list", item.Type, id, view)
	}
	return full, err
}

// The target server has its own IDs. Match within the resolved parent only.
func (s *service) locateListedItem(ctx context.Context, resource *Resource, path, parent string, index resourceIdentityIndex) (Resource, bool, error) {
	items, matched, failures := s.fetchThroughParents(ctx, s.newParentLister(resource.Realm), resource.Type, path, parent, nil)
	if len(failures) != 0 {
		return Resource{}, false, fmt.Errorf("%w: %s", errLookupFailed, failures[0])
	}
	if matched == 0 {
		return Resource{}, false, fmt.Errorf("%w: no parent %q for %s", errLookupFailed, parent, resource.Type)
	}
	item, found, err := s.matchSibling(*resource, items, index.matched)
	if found {
		id := stringID(item.Data, "id")
		resource.Data["id"] = id
		index.matched[id] = true
	}
	return item, found, err
}
