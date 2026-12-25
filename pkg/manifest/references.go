package manifest

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
)

// referenceCollections holds complete lists for one Fetch, keyed by realm and
// type. Build the ID index only when a depth level needs it.
type referenceCollections map[[2]string]*referenceCollection

type referenceCollection struct {
	items []Resource
	byID  map[scopedID]Resource
}

func (s *service) referenceCollection(ctx context.Context, lists referenceCollections, realm, resourceType string) (*referenceCollection, error) {
	key := [2]string{realm, resourceType}
	if list := lists[key]; list != nil {
		return list, nil
	}
	items, err := s.fetchRealmScopedResources(ctx, resourceType, realm, nil)
	// Report a failed read once, not again at each depth.
	lists[key] = &referenceCollection{items: items}
	return lists[key], err
}

// resolveReferences looks up UUIDs only in the realm of the referring object.
func (s *service) resolveReferences(ctx context.Context, realmNames []string, resources []Resource) ([]Resource, []FetchFailure) {
	graph, err := s.Spec().BuildDownwardGraph()
	if err != nil {
		return nil, []FetchFailure{{Resource: "depth-graph", Err: err}}
	}
	return s.resolveLevelReferences(ctx, realmNames, resources, graph[s.Spec().RootType()], make(referenceCollections))
}

func (s *service) resolveLevelReferences(ctx context.Context, realmNames []string, resources []Resource, candidates []kcapi.DownwardChild, lists referenceCollections) ([]Resource, []FetchFailure) {
	idsByRealm := collectReferencedIDs(s.Spec(), resources)
	seen := resourcesByID(resources)
	var results []Resource
	var failures []FetchFailure
	for _, realm := range realmNames {
		ids := slices.Sorted(maps.Keys(idsByRealm[realm]))
		if len(ids) == 0 {
			continue
		}
		// An inline UUID can refer to any collection below the root.
		for _, child := range candidates {
			list, err := s.referenceCollection(ctx, lists, realm, child.ChildType)
			if err != nil {
				failures = append(failures, fetchFailure(child.ChildType, realm, err))
				continue
			}
			if list.byID == nil {
				list.byID = resourcesByID(list.items)
			}
			for _, id := range ids {
				key := scopedID{child.ChildType, realm, id}
				if _, ok := seen[key]; ok {
					continue
				}
				if item, ok := list.byID[key]; ok {
					seen[key] = item
					results = append(results, item)
				}
			}
		}
	}
	return results, failures
}

// fieldReference is a relationship that Keycloak keeps in a field of an object
// and that the spec does not model: the field holds the name of an object of
// type Target, or its id when ByID is set. The rules are in the relationship
// registry of pkg/kcapi (ADR 0005).
type fieldReference = kcapi.FieldRule

// fieldReferences returns the field references that agree with the spec.
func (s *service) fieldReferences() []fieldReference {
	return s.Spec().FieldReferences()
}

// sameTypeParentFieldReferences returns the fields of the type that hold the
// id of a parent of the same type (the parentId of a component).
func (s *service) sameTypeParentFieldReferences(resourceType string) []string {
	var fields []string
	for _, reference := range s.fieldReferences() {
		if reference.Type == resourceType && reference.Target == resourceType {
			fields = append(fields, reference.Field)
		}
	}
	return fields
}

// sameTypeParentFields returns the data fields that bind the resource to a
// parent of its own type in its create path (groupId of a group below a group).
func (s *service) sameTypeParentFields(resource Resource) []string {
	if resource.ParentType == "" || resource.ParentType != resource.Type {
		return nil
	}
	resolver := s.Spec().Resolver()
	contract, err := resolver.ResolveResourceOperation(resource.Type, resource.ParentType, http.MethodPost, kcapi.OperationCollection)
	if err != nil {
		return nil
	}
	probe := Resource{Type: resource.Type, Data: map[string]interface{}{"id": "-"}}
	return slices.Sorted(maps.Keys(resolver.ParentReferenceFields(contract.Path, resource.Type, probe)))
}

// parentValues returns the values with which a nested resource names its
// parent in its create path (the clientUuid of a client role).
func (s *service) parentValues(resource Resource) []string {
	resolver := s.Spec().Resolver()
	contract, err := resolver.ResolveResourceOperation(resource.Type, resource.ParentType, http.MethodPost, kcapi.OperationCollection)
	if err != nil {
		return nil
	}
	var values []string
	for _, field := range slices.Sorted(slices.Values(append(resolver.ParentReferenceFieldNames(resource.Type, contract), s.sameTypeParentFields(resource)...))) {
		values = append(values, stringID(resource.Data, field))
	}
	return values
}

// sameTypeParentValues returns the values with which the resource names a
// parent of its own type: an id or a name.
func (s *service) sameTypeParentValues(resource Resource) []string {
	var values []string
	for _, field := range append(s.sameTypeParentFields(resource), s.sameTypeParentFieldReferences(resource.Type)...) {
		if value := stringID(resource.Data, field); value != "" {
			values = append(values, value)
		}
	}
	return values
}

// Keep every match in input order, including a name that is another object's ID.
func parentPositions(spec *kcapi.Spec, resources []Resource) map[scopedID][]int {
	positions := make(map[scopedID][]int, len(resources))
	for i, resource := range resources {
		id := stringID(resource.Data, "id")
		if id != "" {
			key := scopedID{resource.Type, resource.Realm, id}
			positions[key] = append(positions[key], i)
		}
		if name := spec.NameOf(resource); name != "" && name != id {
			key := scopedID{resource.Type, resource.Realm, name}
			positions[key] = append(positions[key], i)
		}
	}
	return positions
}

// orderParentsFirst is the second sort key of an apply: it moves a resource
// after the resource of the same type and realm that it names as its parent
// (by id or by name). All other resources keep their order.
func orderParentsFirst(spec *kcapi.Spec, sorted []Resource, parentValues func(Resource) []string) []Resource {
	parents := parentPositions(spec, sorted)
	ordered := make([]Resource, 0, len(sorted))
	state := make([]int, len(sorted)) // 0 new, 1 in progress, 2 done
	var visit func(i int)
	visit = func(i int) {
		if state[i] != 0 {
			return
		}
		state[i] = 1
		resource := sorted[i]
		for _, value := range parentValues(resource) {
			for _, j := range parents[scopedID{resource.Type, resource.Realm, value}] {
				visit(j)
			}
		}
		state[i] = 2
		ordered = append(ordered, sorted[i])
	}
	for i := range sorted {
		visit(i)
	}
	return ordered
}

// remapField changes only a declared ID, never a name or an arbitrary value.
func (i resourceIdentityIndex) remapField(data map[string]interface{}, field, resourceType, realm string) bool {
	id := i.idMap[scopedID{resourceType, realm, stringID(data, field)}]
	if id == "" {
		return false
	}
	data[field] = id
	return true
}

func (i resourceIdentityIndex) remapOwner(data map[string]interface{}, resourceType, realm string) {
	owner, ok := i.spec.OwnerRule(resourceType)
	if owned, _ := data[owner.When].(bool); ok && owned && owner.ByID {
		i.remapField(data, owner.Field, owner.Target, realm)
	}
}

// A relationship item or embedded object identifies a resource of a known type.
func (i resourceIdentityIndex) remapItem(item map[string]interface{}, resourceType, realm string) {
	if len(i.idMap) == 0 {
		return
	}
	for _, field := range i.spec.IDFields(resourceType) {
		i.remapField(item, field, resourceType, realm)
	}
	i.remapOwner(item, resourceType, realm)
	for _, rule := range i.spec.FieldReferences() {
		if rule.Type != resourceType || !rule.ByID {
			continue
		}
		if rule.MapValues {
			values, _ := item[rule.Field].(map[string]interface{})
			for key := range values {
				i.remapField(values, key, rule.Target, realm)
			}
			continue
		}
		i.remapField(item, rule.Field, rule.Target, realm)
	}
}

// resolveFieldReferences checks each field reference of the resource. A
// reference by id that has a name is changed to the id of the server. A
// reference to an object that is not in the manifest and not on the server
// gives a warning result: the value is sent as it is.
func (s *service) resolveFieldReferences(ctx context.Context, resource *Resource, index resourceIdentityIndex) {
	index.remapOwner(resource.Data, resource.Type, resource.Realm)
	for _, reference := range s.fieldReferences() {
		if reference.Type != resource.Type {
			continue
		}
		if reference.MapValues {
			if values, ok := resource.Data[reference.Field].(map[string]interface{}); ok && reference.ByID {
				s.resolveMapReferences(ctx, resource, reference, values, index)
			}
			continue
		}
		value := stringID(resource.Data, reference.Field)
		if value == "" {
			continue
		}
		if reference.ByID && reference.Target == resource.Type && isScopedParent(s.Spec(), *resource) {
			if index.remapField(resource.Data, reference.Field, reference.Target, resource.Realm) {
				continue
			}
			if route, params, _, ok := s.scopedChildRoute(*resource); ok {
				parents := s.Spec().Resolver().PathParents(route)
				parent := parents[len(parents)-1]
				id, err := s.newParentLister(resource.Realm).scopedParentID(ctx, parent, params, value)
				if err == nil {
					resource.Data[reference.Field] = id
				} else {
					index.warn(resource.Type, resource.Realm, s.resourceDisplayName(*resource), err.Error())
				}
				continue
			}
		}
		resolved := s.resolveParentIdentifier(ctx, reference.Target, resource.Realm, value, index)
		switch {
		case resolved != "" && reference.ByID:
			resource.Data[reference.Field] = resolved
		case resolved != "" || index.lookup(reference.Target, resource.Realm, value).Data != nil:
		case reference.ByID && reference.Target == resource.Type && resource.ParentType == "" && index.remapField(resource.Data, reference.Field, s.realmType(), resource.Realm):
			// A top-level parent can be the source realm.
		case reference.ByID && value == s.realmID(ctx, resource.Realm, index):
			// A top-level object has the id of the realm as its parent.
		default:
			index.warn(resource.Type, resource.Realm, s.resourceDisplayName(*resource), fmt.Sprintf("%s %q: no %s with this name or id in the manifest or on the server", reference.Field, value, reference.Target))
		}
	}
}

// resolveMapReferences changes each value of a map field that is a reference
// (the flow overrides of a client) to the id of the server. An entry whose
// object is not in the manifest and not on the server is removed with a
// warning result: Keycloak gives a server error for such an entry.
func (s *service) resolveMapReferences(ctx context.Context, resource *Resource, reference fieldReference, values map[string]interface{}, index resourceIdentityIndex) {
	for key, raw := range values {
		value, _ := raw.(string)
		if value == "" {
			continue
		}
		if resolved := s.resolveParentIdentifier(ctx, reference.Target, resource.Realm, value, index); resolved != "" {
			values[key] = resolved
			continue
		}
		delete(values, key)
		index.warn(resource.Type, resource.Realm, s.resourceDisplayName(*resource), fmt.Sprintf("removed %s %q: no %s %q in the manifest or on the server", reference.Field, key, reference.Target, value))
	}
	if len(values) == 0 {
		delete(resource.Data, reference.Field)
	}
}

// realmID returns the id of the realm on the server, or "" when it has none.
func (s *service) realmID(ctx context.Context, realm string, index resourceIdentityIndex) string {
	key := index.cacheKey(s.Spec().RootType(), realm, "")
	if id, ok := index.resolvedCache[key]; ok {
		return id
	}
	fetched, _, _ := s.specClient.FetchResource(ctx, s.Spec().RootResource(realm))
	index.resolvedCache[key] = stringID(fetched.Data, "id")
	return index.resolvedCache[key]
}

// resolveRelationshipReferences changes each name in a relationship to the id
// of the server, in the path and in the payload, before the relationship is
// sent. The canonical export writes names; Keycloak accepts ids only. A name
// that has no object gives a warning result and stays as it is.
func (s *service) resolveRelationshipReferences(ctx context.Context, relationships []RelationshipOperation, index resourceIdentityIndex) {
	placeholderTypes, _ := s.Spec().PlaceholderToResourceType()
	realmParam := s.Spec().RealmParam()
	listers := make(map[string]*parentLister)
	for i := range relationships {
		rel := &relationships[i]
		realm := rel.PathParams[realmParam]
		name := strings.ToUpper(rel.Method) + " " + rel.Path
		paramType := func(param string) string {
			if resourceType := s.Spec().RelationshipParamTypes(rel.Kind)[param]; resourceType != "" {
				return resourceType
			}
			return placeholderTypes[param]
		}
		ambiguous := ""
		resolve := func(resourceType, value string, byID bool) string {
			if byID {
				if mapped := index.idMap[scopedID{resourceType, realm, value}]; mapped != "" {
					return mapped
				}
				if value == "" || looksLikeUUID(value) {
					return value
				}
			}
			resolved, duplicate := s.relationshipNameID(ctx, resourceType, realm, value, index)
			if duplicate {
				ambiguous = fmt.Sprintf("ambiguous: more than one %s has the name %q; give the id", resourceType, value)
				return value
			}
			if byID {
				// Cached results and explicit manifest IDs take precedence over a server name.
				sourceID := index.relationshipNames[[2]string{resourceType, realm}][value].sourceID
				if _, cached := index.resolvedCache[index.cacheKey(resourceType, realm, value)]; cached || !looksLikeUUID(resolved) {
					resolved = s.resolveParentIdentifier(ctx, resourceType, realm, value, index)
				} else if mapped := index.idMap[scopedID{resourceType, realm, sourceID}]; mapped != "" {
					resolved = mapped
				} else if looksLikeUUID(sourceID) {
					resolved = sourceID
				}
			}
			if resolved == "" {
				index.warn("relationship", realm, name, fmt.Sprintf("no %s %q on the server: the name is sent as it is", resourceType, value))
				if byID {
					return value
				}
			}
			return resolved
		}

		kind, ok := s.Spec().Registry().ByName(rel.Kind)
		// Resolve from the outside in: the collection of a scoped parent
		// needs the ID of its owner, not the name from the manifest.
		resolver := s.Spec().Resolver()
		for _, parent := range resolver.PathParents(s.Spec().RealmCollectionPath() + "/" + rel.Template) {
			param := parent.Placeholder
			resourceType, value := cmp.Or(paramType(param), parent.Type), rel.PathParams[param]
			if resourceType == "" || value == "" || parent.AddressField != "" || !s.pathParamTakesID(resourceType, param) {
				continue
			}
			if kind.ItemUsesNaturalKey() && param == extractLeafParam(rel.Template) {
				continue // The item is addressed by its natural key.
			}
			if resourceType == kind.ResourceA && len(resolver.PathParents(parent.CollectionPath)) > 0 {
				if mapped := index.idMap[scopedID{resourceType, realm, value}]; mapped != "" {
					rel.PathParams[param] = mapped
					continue
				}
				if listers[realm] == nil {
					listers[realm] = s.newParentLister(realm)
				}
				id, err := listers[realm].scopedParentID(ctx, parent, rel.PathParams, value)
				if err != nil {
					ambiguous = err.Error()
				} else {
					rel.PathParams[param] = id
				}
				continue
			}
			rel.PathParams[param] = resolve(resourceType, value, true)
		}
		rel.RebuildPath()
		// The path does not change after this point: it is the key of the failure.
		markAmbiguous := func() {
			if ambiguous != "" {
				index.ambiguous[strings.ToUpper(rel.Method)+" "+rel.Path] = ambiguous
			}
		}
		markAmbiguous()

		if !ok || len(rel.Data) == 0 || kind.ResourceB == "" {
			continue
		}
		var payload interface{}
		if err := json.Unmarshal(rel.Data, &payload); err != nil {
			continue
		}
		switch typed := payload.(type) {
		case string:
			if kind.PayloadField != "id" {
				continue
			}
			payload = resolve(kind.ResourceB, typed, true)
		case map[string]interface{}:
			if len(index.idMap) == 0 || kind.ItemUsesNaturalKey() {
				continue
			}
			index.remapItem(typed, kind.ResourceB, realm)
		case []interface{}:
			if !kind.BulkPayload {
				continue
			}
			// The owner rule of the registry (ADR 0005): an item with the field
			// When belongs to an object of type Target (a client role to its
			// client). The canonical form writes the name of the owner in NameField.
			ownerRule, hasOwner := s.Spec().OwnerRule(kind.ResourceB)
			// A list on a path that ends with an owner holds the items of that owner.
			pathClient := ""
			if last := strings.TrimSuffix(strings.TrimPrefix(rel.Template[strings.LastIndex(rel.Template, "/")+1:], "{"), "}"); hasOwner && paramType(last) == ownerRule.Target {
				pathClient = rel.PathParams[last]
			}
			for _, entry := range typed {
				item, isObject := entry.(map[string]interface{})
				if !isObject {
					continue
				}
				if stringID(item, "id") != "" || stringID(item, "name") == "" {
					index.remapItem(item, kind.ResourceB, realm)
					continue
				}
				owner := pathClient
				if owned, _ := item[ownerRule.When].(bool); hasOwner && owned {
					if value := stringID(item, ownerRule.NameField); value != "" {
						owner = resolve(ownerRule.Target, value, false)
						if owner == "" {
							continue
						}
					} else if value := stringID(item, ownerRule.Field); value != "" {
						owner = resolve(ownerRule.Target, value, true)
					}
				}
				if owner == "" {
					item["id"] = resolve(kind.ResourceB, stringID(item, "name"), false)
					if !looksLikeUUID(stringID(item, "id")) {
						delete(item, "id")
					}
					continue
				}
				delete(item, ownerRule.NameField)
				if id := s.childID(ctx, kind.ResourceB, ownerRule.Target, realm, owner, stringID(item, "name"), index); id != "" {
					item["id"] = id
					item[ownerRule.Field] = owner
					continue
				}
				index.warn("relationship", realm, name, fmt.Sprintf("no %s %q in %s %q on the server", kind.ResourceB, stringID(item, "name"), ownerRule.Target, owner))
			}
		default:
			continue
		}
		markAmbiguous()
		if data, err := json.Marshal(payload); err == nil {
			rel.Data = data
		}
	}
}

// relationshipNameID matches only names, never the ID of another object.
// A name must be unique in both the manifest and the server collection.
func (s *service) relationshipNameID(ctx context.Context, resourceType, realm, name string, index resourceIdentityIndex) (id string, ambiguous bool) {
	key := [2]string{resourceType, realm}
	names := index.relationshipNames[key]
	if names == nil {
		names = make(map[string]relationshipName)
		for _, resource := range index.byTypeRealm[resourceType][realm] {
			if resource.ParentType != "" && resource.ParentType != resource.Type {
				continue
			}
			n := s.Spec().NameOf(resource)
			match := names[n]
			match.inManifest++
			match.sourceID = stringID(resource.Data, "id")
			names[n] = match
		}
		for _, resource := range s.typeCollection(ctx, resourceType, realm, index) {
			n := s.Spec().NameOf(resource)
			match := names[n]
			match.onServer++
			match.serverID = cmp.Or(stringID(resource.Data, "id"), match.serverID)
			names[n] = match
		}
		index.relationshipNames[key] = names
	}
	match := names[name]
	if match.inManifest > 0 {
		id = index.idMap[scopedID{resourceType, realm, match.sourceID}]
	}
	return cmp.Or(match.serverID, id), match.inManifest > 1 || match.onServer > 1
}

// pathParamTakesID reports whether a path parameter of the given type needs
// the id of the object. It does not when it is the parameter that addresses
// the type by its natural key (the name of a role, the alias of a provider).
func (s *service) pathParamTakesID(resourceType, param string) bool {
	identity, ok := s.resourceIdentity(resourceType)
	addressedByID := s.Spec().IdentifierOf(Resource{Type: resourceType, Data: map[string]interface{}{"id": "-"}}) == "-"
	return !ok || addressedByID || identity.IDParam != param
}

// childID returns the id of the object with the given name below a parent
// (a role of a client), or "" when the server has none.
func (s *service) childID(ctx context.Context, resourceType, parentType, realm, parentID, name string, index resourceIdentityIndex) string {
	key := index.cacheKey(resourceType, realm, parentType+"/"+parentID+"/"+name)
	if id, ok := index.resolvedCache[key]; ok {
		return id
	}
	child := Resource{Type: resourceType, Realm: realm, ParentType: parentType, Data: map[string]interface{}{"name": name}}
	resolver := s.Spec().Resolver()
	if contract, err := resolver.ResolveResourceOperation(resourceType, parentType, http.MethodPost, kcapi.OperationCollection); err == nil {
		parent := Resource{Type: parentType, Data: map[string]interface{}{"id": parentID}}
		for field, value := range resolver.ParentReferenceFields(contract.Path, parentType, parent) {
			child.Data[field] = value
		}
	}
	id := ""
	if siblings, err := s.siblings(ctx, child, index); err == nil {
		if match, ok, _ := s.matchSibling(child, siblings, nil); ok {
			id = stringID(match.Data, "id")
		}
	}
	index.resolvedCache[key] = id
	return id
}
