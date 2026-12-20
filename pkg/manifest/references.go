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

	"github.com/thedataflows/keycloak-cli/pkg/kcapi"
)

// resolveReferences scans the provided resources for UUID-shaped string values
// and fetches any referenced resources that are not already present in the
// result set. This makes manifests self-contained when importing into a
// different Keycloak server.
func (s *service) resolveReferences(ctx context.Context, realmNames []string, resources []Resource) ([]Resource, []FetchFailure) {
	if len(resources) == 0 || len(realmNames) == 0 {
		return nil, nil
	}

	seen := make(map[string]struct{})
	for _, r := range resources {
		seen[resourceKey(s.Spec(), r)] = struct{}{}
	}

	idsByType := extractReferencedIDs(resources, seen, s.candidateResourceTypes())
	if len(idsByType) == 0 {
		return nil, nil
	}

	var results []Resource
	var failures []FetchFailure

	for _, realm := range realmNames {
		for resourceType, ids := range idsByType {
			fetched, err := s.fetchResourcesByIDs(ctx, resourceType, realm, ids)
			if err != nil {
				failures = append(failures, fetchFailure(resourceType, realm, err))
				continue
			}
			for i := range fetched {
				fetched[i].Realm = realm
				key := resourceKey(s.Spec(), fetched[i])
				if _, ok := seen[key]; ok {
					continue
				}
				seen[key] = struct{}{}
				results = append(results, fetched[i])
			}
		}
	}

	return results, failures
}

// extractReferencedIDs walks all resource Data maps and returns, per resource
// type, the IDs that appear as UUID-shaped strings but whose target resource is
// not already present in the result set. candidates has the types that such
// an id can name.
func extractReferencedIDs(resources []Resource, seen map[string]struct{}, candidates []string) map[string]map[string]struct{} {
	idsByType := make(map[string]map[string]struct{})

	for _, r := range resources {
		collectUUIDs(r.Data, func(value string) {
			for _, candidateType := range candidates {
				key := strings.Join([]string{candidateType, r.Realm, value}, "|")
				if _, ok := seen[key]; ok {
					continue
				}
				if _, ok := idsByType[candidateType]; !ok {
					idsByType[candidateType] = make(map[string]struct{})
				}
				idsByType[candidateType][value] = struct{}{}
			}
		})
	}

	return idsByType
}

// collectUUIDs recursively walks a value and calls visitor for every UUID-shaped string.
func collectUUIDs(value interface{}, visitor func(string)) {
	switch typed := value.(type) {
	case string:
		if looksLikeUUID(typed) {
			visitor(typed)
		}
	case map[string]interface{}:
		for _, v := range typed {
			collectUUIDs(v, visitor)
		}
	case []interface{}:
		for _, v := range typed {
			collectUUIDs(v, visitor)
		}
	}
}

// candidateResourceTypes returns the possible resource types of a referenced
// id: the types that the spec graph has directly below the root type. This
// is broad on purpose: the fetch finds references with no list of field names.
func (s *service) candidateResourceTypes() []string {
	graph, _ := s.Spec().BuildDownwardGraph()
	var types []string
	for _, child := range graph[s.Spec().RootType()] {
		types = append(types, child.ChildType)
	}
	return types
}

// fetchResourcesByIDs fetches resources of the given type in the realm and
// returns only those whose ID is in the requested set. It avoids fetching the
// same collection multiple times by caching per realm.
func (s *service) fetchResourcesByIDs(ctx context.Context, resourceType, realm string, ids map[string]struct{}) ([]Resource, error) {
	all, err := s.fetchResourceCollection(ctx, resourceType, map[string]string{s.Spec().RealmParam(): realm}, "")
	if err != nil {
		return nil, err
	}

	var results []Resource
	for _, r := range all {
		id := strings.TrimSpace(stringID(r.Data, "id"))
		if id == "" {
			continue
		}
		if _, ok := ids[id]; ok {
			results = append(results, r)
		}
	}
	return results, nil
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

// orderParentsFirst is the second sort key of an apply: it moves a resource
// after the resource of the same type and realm that it names as its parent
// (by id or by name). All other resources keep their order.
func orderParentsFirst(spec *kcapi.Spec, sorted []Resource, parentValues func(Resource) []string) []Resource {
	ordered := make([]Resource, 0, len(sorted))
	state := make([]int, len(sorted)) // 0 new, 1 in progress, 2 done
	var visit func(i int)
	visit = func(i int) {
		if state[i] != 0 {
			return
		}
		state[i] = 1
		for _, value := range parentValues(sorted[i]) {
			for j := range sorted {
				parent := sorted[j]
				if j == i || parent.Type != sorted[i].Type || parent.Realm != sorted[i].Realm {
					continue
				}
				if stringID(parent.Data, "id") == value || spec.NameOf(parent) == value {
					visit(j)
				}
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

// resolveFieldReferences checks each field reference of the resource. A
// reference by id that has a name is changed to the id of the server. A
// reference to an object that is not in the manifest and not on the server
// gives a warning result: the value is sent as it is.
func (s *service) resolveFieldReferences(ctx context.Context, resource *Resource, index resourceIdentityIndex, idMap map[string]string) {
	for _, reference := range s.fieldReferences() {
		if values, isMap := resource.Data[reference.Field].(map[string]interface{}); isMap && reference.MapValues && reference.Type == resource.Type {
			s.resolveMapReferences(ctx, resource, reference, values, index, idMap)
			continue
		}
		value := stringID(resource.Data, reference.Field)
		if reference.Type != resource.Type || value == "" {
			continue
		}
		if reference.Target == resource.Type && isScopedParent(s.Spec(), *resource) {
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
		resolved := s.resolveParentIdentifier(ctx, reference.Target, resource.Realm, value, index, idMap)
		switch {
		case resolved != "" && reference.ByID:
			resource.Data[reference.Field] = resolved
		case resolved != "" || index.lookup(reference.Target, resource.Realm, value).Data != nil:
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
func (s *service) resolveMapReferences(ctx context.Context, resource *Resource, reference fieldReference, values map[string]interface{}, index resourceIdentityIndex, idMap map[string]string) {
	for key, raw := range values {
		value, _ := raw.(string)
		// An id that this apply got from the server is resolved.
		if value == "" || slices.Contains(slices.Collect(maps.Values(idMap)), value) {
			continue
		}
		if resolved := s.resolveParentIdentifier(ctx, reference.Target, resource.Realm, value, index, idMap); resolved != "" {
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
	operationCtx, cancel := s.operationContext(ctx)
	defer cancel()
	fetched, _, _ := s.specClient.FetchResource(operationCtx, s.Spec().RootResource(realm))
	index.resolvedCache[key] = stringID(fetched.Data, "id")
	return index.resolvedCache[key]
}

// resolveRelationshipReferences changes each name in a relationship to the id
// of the server, in the path and in the payload, before the relationship is
// sent. The canonical export writes names; Keycloak accepts ids only. A name
// that has no object gives a warning result and stays as it is.
func (s *service) resolveRelationshipReferences(ctx context.Context, relationships []RelationshipOperation, index resourceIdentityIndex, idMap map[string]string) {
	placeholderTypes, _ := s.Spec().PlaceholderToResourceType()
	realmParam := s.Spec().RealmParam()
	serverIDs := make(map[string]bool, len(idMap))
	listers := make(map[string]*parentLister)
	for _, id := range idMap {
		serverIDs[id] = true
	}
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
		resolve := func(resourceType, value string) string {
			// An id, also one that this apply got from the server, is not a name.
			if value == "" || looksLikeUUID(value) || serverIDs[value] {
				return value
			}
			if s.nameIsAmbiguous(ctx, resourceType, realm, value, index) {
				ambiguous = fmt.Sprintf("ambiguous: more than one %s has the name %q; give the id", resourceType, value)
				return value
			}
			if resolved := s.resolveParentIdentifier(ctx, resourceType, realm, value, index, idMap); resolved != "" {
				return resolved
			}
			index.warn("relationship", realm, name, fmt.Sprintf("no %s %q on the server: the name is sent as it is", resourceType, value))
			return value
		}

		kind, ok := s.Spec().Registry().ByName(rel.Kind)
		// Resolve from the outside in: the collection of a scoped parent
		// needs the ID of its owner, not the name from the manifest.
		resolver := s.Spec().Resolver()
		for _, parent := range resolver.PathParents(s.Spec().RealmCollectionPath() + "/" + rel.Template) {
			param := parent.Placeholder
			resourceType, value := paramType(param), rel.PathParams[param]
			if resourceType == "" || value == "" || !s.pathParamTakesID(resourceType, param) {
				continue
			}
			if kind.ItemUsesNaturalKey() && param == extractLeafParam(rel.Template) {
				continue // The item is addressed by its natural key.
			}
			if resourceType == kind.ResourceA && len(resolver.PathParents(parent.CollectionPath)) > 0 {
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
			rel.PathParams[param] = resolve(resourceType, value)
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
			payload = resolve(kind.ResourceB, typed)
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
				if !isObject || stringID(item, "id") != "" || stringID(item, "name") == "" {
					continue
				}
				owner := pathClient
				if owned, _ := item[ownerRule.When].(bool); hasOwner && owned {
					owner = cmp.Or(stringID(item, ownerRule.NameField), stringID(item, ownerRule.Field), owner)
				}
				if owner == "" {
					item["id"] = resolve(kind.ResourceB, stringID(item, "name"))
					if !looksLikeUUID(stringID(item, "id")) {
						delete(item, "id")
					}
					continue
				}
				owner = resolve(ownerRule.Target, owner)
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

// nameIsAmbiguous reports whether more than one object of the type has the
// name in the realm: in the manifest (top-level objects and objects below a
// parent of their own type, such as child groups), or in the collection of
// the server that this apply has read.
func (s *service) nameIsAmbiguous(ctx context.Context, resourceType, realm, name string, index resourceIdentityIndex) bool {
	inManifest := 0
	for _, resource := range index.byTypeRealm[resourceType][realm] {
		if (resource.ParentType == "" || resource.ParentType == resource.Type) && s.Spec().NameOf(resource) == name {
			inManifest++
		}
	}
	onServer := 0
	for _, resource := range s.typeCollection(ctx, resourceType, realm, index) {
		if s.Spec().NameOf(resource) == name {
			onServer++
		}
	}
	return inManifest > 1 || onServer > 1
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
