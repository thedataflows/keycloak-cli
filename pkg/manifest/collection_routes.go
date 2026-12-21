package manifest

import (
	"context"
	"path"
	"slices"
)

func (s *service) collectionName(kind, route string) string {
	if slices.Contains(s.Spec().Resolver().CollectionRoutes(kind, route), route) {
		return path.Base(route)
	}
	return ""
}

// A keyed map has an item GET. For a named collection the GET lists only
// siblings on that route, so the same name on another route cannot match.
func (s *service) locateRoutedResource(ctx context.Context, resource *Resource, index resourceIdentityIndex) (Resource, bool, error) {
	if resource.Key != "" {
		return s.specClient.FetchResource(ctx, *resource)
	}
	items, err := s.specClient.FetchResourcesWithParent(ctx, *resource)
	if err != nil {
		return Resource{}, false, err
	}
	match, found, err := s.matchSibling(*resource, items, index.matched)
	if !found || err != nil {
		return Resource{}, false, err
	}
	if id := stringID(match.Data, "id"); id != "" {
		index.mapID(*resource, stringID(resource.Data, "id"), id)
		resource.Data["id"] = id
		index.matched[id] = true
	} else {
		// Never address a match with an ID from another server.
		delete(resource.Data, "id")
	}
	return match, true, nil
}
