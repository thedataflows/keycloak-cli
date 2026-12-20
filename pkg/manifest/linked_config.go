package manifest

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/thedataflows/keycloak-cli/pkg/kcapi"
)

// An item-only target can be enumerated by following a registered ID
// reference from a selected collection. The owner is not itself the target.
func (s *service) linkedItems() map[string]fieldReference {
	links := make(map[string]fieldReference)
	for _, rule := range s.fieldReferences() {
		if !rule.ByID || rule.MapValues || rule.Type == rule.Target {
			continue
		}
		get, err := s.Spec().Resolver().ResolveResourceOperation(rule.Target, "", http.MethodGet, kcapi.OperationCollection)
		if err == nil && strings.HasSuffix(get.Path, "}") {
			links[rule.Target] = rule
		}
	}
	return links
}

func (s *service) fetchLinkedItems(ctx context.Context, owners []Resource, rule fieldReference) ([]Resource, []FetchFailure) {
	var items []Resource
	var failures []FetchFailure
	seen := make(map[[2]string]bool)
	for _, owner := range owners {
		if owner.Type != rule.Type {
			continue
		}
		id := stringID(owner.Data, rule.Field)
		key := [2]string{owner.Realm, id}
		if id == "" || seen[key] {
			continue
		}
		seen[key] = true
		target := Resource{Type: rule.Target, Realm: owner.Realm, Data: map[string]any{"id": id}}
		operationCtx, cancel := s.operationContext(ctx)
		item, found, err := s.specClient.FetchResource(operationCtx, target)
		cancel()
		if err == nil && !found {
			err = fmt.Errorf("missing item referenced by %s.%s", rule.Type, rule.Field)
		}
		if err != nil {
			failures = append(failures, fetchFailure(rule.Target, id, err))
			continue
		}
		items = append(items, item)
	}
	return items, failures
}

// The owner names its target by alias in an export. Find the same owner
// in its scoped list on this server. Reads and updates use the target ID;
// creating the link uses the owner ID in the nested POST instead.
func (s *service) locateLinkedItem(ctx context.Context, item *Resource, owner Resource, rule fieldReference, index resourceIdentityIndex, contract kcapi.ResourceContract) (Resource, bool, error) {
	siblings, err := s.siblings(ctx, owner, index)
	if err != nil {
		return Resource{}, false, err
	}
	local, found, err := s.matchSibling(owner, siblings, nil)
	if err != nil {
		return Resource{}, false, err
	}
	if !found {
		return Resource{}, false, fmt.Errorf("cannot locate %s %q for %s", owner.Type, s.resourceName(owner), item.Type)
	}
	if id := stringID(local.Data, rule.Field); id != "" {
		index.resolvedCache[index.cacheKey(item.Type, item.Realm, s.resourceName(*item))] = id
		item.Data["id"] = id
		existing, ok, err := s.specClient.FetchResource(ctx, *item)
		if err == nil && !ok {
			err = fmt.Errorf("%s references missing %s %q", owner.Type, item.Type, id)
		}
		return existing, ok, err
	}
	if item.Delete {
		return Resource{}, false, nil
	}
	resolver := s.Spec().Resolver()
	list, err := resolver.ResolveResourceOperation(owner.Type, owner.ParentType, http.MethodGet, kcapi.OperationCollection)
	if err != nil {
		return Resource{}, false, err
	}
	// The list view and the single-object path can have different schemas.
	// Only use a parent whose item operation is listed by this exact view.
	for _, post := range contract.AllOperations[http.MethodPost] {
		parents := resolver.PathParents(post.Path)
		if len(parents) != 1 || !slices.Contains(resolver.SiblingCollectionPaths(parents[0].Type), list.Path) {
			continue
		}
		parent := parents[0]
		op, err := resolver.ResolveResourceOperation(item.Type, parent.Type, http.MethodPost, kcapi.OperationCollection)
		id := stringID(local.Data, "id")
		if err == nil && op.Path == post.Path && id != "" {
			item.ParentType = parent.Type
			item.Data[parent.Field] = id
			delete(item.Data, "id")
			return Resource{}, false, nil
		}
	}
	return Resource{}, false, fmt.Errorf("no create route for %s under %s", item.Type, owner.Type)
}

func (i resourceIdentityIndex) linkedOwner(item Resource) (Resource, fieldReference, bool) {
	rule, ok := i.linked[item.Type]
	if ok {
		for _, owner := range i.byTypeRealm[rule.Type][item.Realm] {
			ref := stringID(owner.Data, rule.Field)
			if ref != "" && (ref == i.spec.NameOf(item) || ref == stringID(item.Data, "id")) {
				return owner, rule, true
			}
		}
	}
	return Resource{}, fieldReference{}, false
}
