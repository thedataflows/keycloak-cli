package kcapi

import (
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
)

// OperationShape controls which kind of endpoint the resolver should pick.
type OperationShape int

const (
	OperationAny OperationShape = iota
	OperationCollection
	OperationSingle
)

// Resolver resolves spec operations and path parameters for resources.
type Resolver struct {
	spec      *Spec
	contracts map[string]ResourceContract

	// The model behind PathParents, built on first use: the resource type of
	// each GET collection path, the placeholder types by name and by path
	// position, and the identity of each type.
	pathModelOnce     sync.Once
	collectionOwners  map[string]string
	placeholderByName map[string]string
	placeholderByPath map[string]map[int]string
	identities        map[string]ResourceIdentity
}

// resolverCache holds the Resolver of one Spec, built on first use.
type resolverCache struct {
	once     sync.Once
	resolver *Resolver
}

// Resolver returns the Resolver backed by the spec's resource contracts. The
// contracts are built one time for each Spec; all calls share the result.
func (s *Spec) Resolver() *Resolver {
	s.resolverCache.once.Do(func() {
		s.resolverCache.resolver = &Resolver{spec: s, contracts: s.resourceContracts(false)}
	})
	return s.resolverCache.resolver
}

// ResolveResourceOperation finds the best operation for a resource type and method.
// parentType disambiguates multi-location types (e.g. protocolmapper under
// clientscope vs client) by matching the parent segment in the path.
func (r *Resolver) ResolveResourceOperation(resourceType, parentType, method string, shape OperationShape) (OperationContract, error) {
	method = strings.ToUpper(method)
	contract, ok := r.contracts[resourceType]
	if !ok {
		return OperationContract{}, fmt.Errorf("no operations found for resource type '%s'", resourceType)
	}

	var candidates []OperationContract
	if ops, exists := contract.AllOperations[method]; exists {
		candidates = ops
	} else if op, e := contract.Operations[method]; e {
		candidates = []OperationContract{op}
	}
	if len(candidates) == 0 {
		return OperationContract{}, fmt.Errorf("no '%s' operation found for resource type '%s'", method, resourceType)
	}

	// Filter by parent type if specified.
	if parentType != "" {
		filtered := r.filterByParentType(candidates, parentType)
		if len(filtered) > 0 {
			candidates = filtered
		}
	}

	if len(candidates) == 1 {
		return candidates[0], nil
	}

	// Filter candidates by shape when possible.
	filtered := filterByShape(candidates, shape)
	if len(filtered) > 0 {
		candidates = filtered
	}

	if len(candidates) == 1 {
		return candidates[0], nil
	}

	var best OperationContract
	var bestScore int
	for _, candidate := range candidates {
		score := r.spec.operationPriority(candidate, resourceType)
		if best.Path == "" || score > bestScore {
			best = candidate
			bestScore = score
		}
	}
	return best, nil
}

func filterByShape(candidates []OperationContract, shape OperationShape) []OperationContract {
	var single []OperationContract
	var collection []OperationContract
	for _, c := range candidates {
		if isCollectionEndpoint(c.Path) {
			collection = append(collection, c)
		} else {
			single = append(single, c)
		}
	}
	switch shape {
	case OperationSingle:
		if len(single) > 0 {
			return single
		}
	case OperationCollection:
		if len(collection) > 0 {
			return collection
		}
	}
	return nil
}

func (r *Resolver) filterByParentType(candidates []OperationContract, parentType string) []OperationContract {
	placeholderMap, err := r.spec.PlaceholderToResourceType()
	if err != nil {
		return candidates
	}

	var filtered []OperationContract
	for _, c := range candidates {
		firstParent := firstParentPlaceholderType(c.Path, placeholderMap, r.spec.RealmParam())
		if firstParent == "" {
			continue
		}
		if firstParent == parentType {
			filtered = append(filtered, c)
		}
	}
	return filtered
}

// firstParentPlaceholderType returns the resource type of the first path
// placeholder that appears after the realm segment. For nested resources this
// is the immediate parent type, which disambiguates endpoints where the parent
// collection segment appears later in the path (e.g. role composites).
func firstParentPlaceholderType(path string, placeholderMap map[string]string, realmParam string) string {
	parts := strings.Split(path, "/")
	seenRealm := false
	for _, part := range parts {
		if !strings.HasPrefix(part, "{") || !strings.HasSuffix(part, "}") {
			continue
		}
		placeholder := part[1 : len(part)-1]
		if placeholder == realmParam {
			seenRealm = true
			continue
		}
		if !seenRealm {
			continue
		}
		if resourceType, ok := placeholderMap[placeholder]; ok {
			return resourceType
		}
	}
	return ""
}

// ResolveResourcePath resolves the operation for the resource and renders the
// path by substituting path parameters from resource.Data and resource.Realm.
func (r *Resolver) ResolveResourcePath(resource Resource, method string, shape OperationShape) (string, OperationContract, map[string]string, error) {
	contract, err := r.ResolveResourceOperation(resource.Type, resource.ParentType, method, shape)
	if err != nil {
		return "", OperationContract{}, nil, err
	}
	params, err := r.PathParams(resource, contract)
	if err != nil {
		return "", OperationContract{}, nil, err
	}
	path := RenderPath(contract.Path, params)
	return path, contract, params, nil
}

// PathParams extracts path parameters for a resource given an operation contract.
func (r *Resolver) PathParams(resource Resource, op OperationContract) (map[string]string, error) {
	realmParam := r.spec.RealmParam()
	params := map[string]string{realmParam: resource.Realm}
	if op.Path == "" {
		return params, nil
	}
	primary := primaryIdentifierParam(op.Path, realmParam)
	// On a single-resource path (…/{primary}) the primary placeholder addresses
	// the resource itself, so its own identifier must win over any same-named
	// value left in Data. A nested group carries its parent's id under "groupId",
	// which is also the camel form of the {group-id} self param; without this an
	// update or delete of a nested child would resolve to and clobber its parent
	// (ISSUE 0005 Gap 3, a destructive failure).
	selfPrimary := strings.HasSuffix(op.Path, "/{"+primary+"}")
	placeholders := extractPathParams(op.Path)
	for _, name := range placeholders {
		if name == realmParam {
			continue
		}
		preferIdentifier := selfPrimary && name == primary
		if preferIdentifier && resource.Key != "" {
			params[name] = resource.Key
			continue
		}
		if value, ok := resolvePathParamValue(name, resource.Data, primary, r.spec.IdentifierOf(resource), preferIdentifier); ok {
			params[name] = value
		}
	}
	return params, nil
}

func resolvePathParamValue(name string, data map[string]interface{}, primary, identifier string, preferIdentifier bool) (string, bool) {
	// An exact placeholder-name field is always an explicit override and wins.
	if value, ok := data[name].(string); ok && value != "" {
		return value, true
	}
	// The self placeholder on a single-resource path (…/{primary}) resolves only
	// from the resource's own identifier — never from the camel-form field. For a
	// nested child that field holds the PARENT's id (e.g. groupId), so consulting
	// it would make an update, a delete, or a create's existence probe address the
	// parent and clobber it (ISSUE 0005 Gap 3, a destructive failure). Falling
	// through to the own identifier here also preserves the "primary is always
	// present" contract even when the identifier is still empty on a create.
	if preferIdentifier {
		return identifier, true
	}
	camel := kebabToCamelCase(name)
	if camel != name {
		if value, ok := data[camel].(string); ok && value != "" {
			return value, true
		}
	}
	if name == primary {
		return identifier, true
	}
	return "", false
}

// RenderPath substitutes path placeholders with their URL-path-escaped
// values. A placeholder with no value, or with a value that is not safe as a
// path segment (see instantiatePath), stays in place.
func RenderPath(path string, params map[string]string) string {
	result, _ := instantiatePath(path, params)
	return result
}

// primaryIdentifierParam returns the last placeholder of the path that is
// not the realm placeholder.
func primaryIdentifierParam(path, realmParam string) string {
	parts := strings.Split(path, "/")
	for i := len(parts) - 1; i >= 0; i-- {
		part := parts[i]
		if !strings.HasPrefix(part, "{") || !strings.HasSuffix(part, "}") {
			continue
		}
		name := part[1 : len(part)-1]
		if name != realmParam {
			return name
		}
	}
	return ""
}

func extractPathParams(path string) []string {
	var params []string
	for {
		start := strings.Index(path, "{")
		if start == -1 {
			break
		}
		end := strings.Index(path[start:], "}")
		if end == -1 {
			break
		}
		params = append(params, path[start+1:start+end])
		path = path[start+end+1:]
	}
	return params
}

func kebabToCamelCase(s string) string {
	parts := strings.Split(s, "-")
	for i := 1; i < len(parts); i++ {
		if len(parts[i]) > 0 {
			parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
		}
	}
	return strings.Join(parts, "")
}

// ParentReferenceFieldTypes returns the data field names that identify parent
// resources for a nested operation path, mapped to the parent resource type.
// These fields are needed to render path parameters but should not be sent in
// the request body.
func (r *Resolver) ParentReferenceFieldTypes(resourceType string, op OperationContract) map[string]string {
	if op.Path == "" {
		return nil
	}
	placeholderMap, err := r.spec.PlaceholderToResourceType()
	if err != nil {
		return nil
	}
	result := make(map[string]string)
	for _, placeholder := range extractPathParams(op.Path) {
		parentType := placeholderMap[placeholder]
		if placeholder == r.spec.RealmParam() {
			continue
		}
		if parentType == "" || parentType == resourceType {
			continue
		}
		result[kebabToCamelCase(placeholder)] = parentType
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

// ParentReferenceFields returns child data field names and values that identify
// the parent resource for a nested operation path. When a child is fetched from
// a path such as /admin/realms/{realm}/client-scopes/{client-scope-id}/protocol-mappers/models,
// the returned map contains {"clientScopeId": "<parent-scope-id>"} so the child
// can be applied independently as a top-level resource.
func (r *Resolver) ParentReferenceFields(childPath, parentType string, parent Resource) map[string]string {
	if childPath == "" || parentType == "" {
		return nil
	}
	placeholderMap, err := r.spec.PlaceholderToResourceType()
	if err != nil {
		return nil
	}

	result := make(map[string]string)
	for _, param := range extractPathParams(childPath) {
		paramType, ok := placeholderMap[param]
		if !ok || paramType != parentType {
			continue
		}
		value := r.parentReferenceValue(parent)
		if value == "" {
			continue
		}
		field := kebabToCamelCase(param)
		result[field] = value
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

// ParentReferenceFieldNames returns the data field names that identify parent
// resources for a nested operation path. These fields are needed to render path
// parameters but should not be sent in the request body.
func (r *Resolver) ParentReferenceFieldNames(resourceType string, op OperationContract) []string {
	if op.Path == "" {
		return nil
	}
	placeholderMap, err := r.spec.PlaceholderToResourceType()
	if err != nil {
		return nil
	}
	primary := primaryIdentifierParam(op.Path, r.spec.RealmParam())
	// For single-resource endpoints the primary path parameter identifies the
	// resource itself (e.g. {id}) and must not be stripped from the body.
	skipPrimary := strings.HasSuffix(op.Path, "/{"+primary+"}")
	var fields []string
	for _, placeholder := range extractPathParams(op.Path) {
		if placeholder == r.spec.RealmParam() {
			continue
		}
		if skipPrimary && placeholder == primary {
			continue
		}
		// The position guard (skipPrimary) already protects the resource's own
		// identifier. A non-primary same-type placeholder is a same-type parent
		// binding — a group nested under a group renders /groups/{group-id}/children
		// — and must also be stripped from the body. So we intentionally do not
		// skip parentType == resourceType here; that clause was broader than its
		// intent and swallowed the parent binding (ISSUE 0005 Gap 1).
		if placeholderMap[placeholder] == "" {
			continue
		}
		fields = append(fields, kebabToCamelCase(placeholder))
	}
	if len(fields) == 0 {
		return nil
	}
	return fields
}

// PathParent describes one parent placeholder of a nested path.
type PathParent struct {
	// Placeholder is the name of the path parameter.
	Placeholder string
	// Field is the data field of a child that holds the value of the placeholder.
	Field string
	// Type is the resource type of the parent, or "" when the spec does not show it.
	Type string
	// CollectionPath is the GET collection path that lists the parents, or ""
	// when the spec has none. It can have placeholders of earlier parents.
	CollectionPath string
	// MappingsPath is a GET path in front of the placeholder, under the earlier
	// parents, whose answer names the parents that have data at this path
	// (/clients/{client-uuid}/scope-mappings for the second client of
	// /clients/{client-uuid}/scope-mappings/clients/{client}). It is set for
	// each later placeholder, of the same type as an earlier one or of an other
	// type, because a request for each pair of parents is not practical. ""
	// when the spec has no such path.
	MappingsPath string
	// ByID is true when the path addresses the parent by its id, not by the
	// identifier of its type: the placeholder is not an item of a collection
	// that lists the type (/roles-by-id/{role-id}, and not /roles/{role-name}).
	ByID bool
	// AddressField is the field of the parent that fills the placeholder when
	// the registry has an entry for this position (ADR 0005), or "".
	AddressField string
}

// PathParents returns the parent placeholders of path in path order, without
// the realm placeholder. The type of a placeholder comes from its position in
// the path, not from its name. The parents of a placeholder are listed by the
// path in front of it when the spec has a collection GET there (the items of
// /clients/{client-uuid}/roles fill {role-name} of
// /clients/{client-uuid}/roles/{role-name}/composites). If not, the parents
// are the top-level collection of the resource type of the placeholder.
func (r *Resolver) PathParents(path string) []PathParent {
	r.pathModelOnce.Do(func() {
		collectionPaths := r.spec.collectionGetPaths()
		r.collectionOwners = make(map[string]string)
		for resourceType, contract := range r.contracts {
			for _, op := range contract.AllOperations[http.MethodGet] {
				if _, ok := collectionPaths[op.Path]; ok && isCollectionEndpoint(op.Path) {
					r.collectionOwners[op.Path] = resourceType
				}
			}
		}
		r.placeholderByName, r.placeholderByPath, _ = r.spec.placeholderTypes()
		r.identities, _ = r.spec.ResourceIdentities()
	})

	var parents []PathParent
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if i == 0 || !isPathPlaceholderSegment(part) {
			continue
		}
		name := part[1 : len(part)-1]
		resourceType, ok := r.placeholderByPath[path][i]
		if !ok {
			resourceType = r.placeholderByName[name]
		}
		if name == r.spec.RealmParam() {
			continue
		}
		parent := PathParent{
			Placeholder:  name,
			Field:        kebabToCamelCase(name),
			Type:         resourceType,
			AddressField: r.spec.ParentAddressField(path, i),
		}
		prefix := strings.Join(parts[:i], "/")
		if owner, ok := r.collectionOwners[prefix]; ok {
			parent.Type, parent.CollectionPath = owner, prefix
		} else if parent.Type != "" {
			parent.ByID = true
			op, err := r.ResolveResourceOperation(parent.Type, "", http.MethodGet, OperationCollection)
			if err == nil && isCollectionEndpoint(op.Path) {
				parent.CollectionPath = op.Path
			}
			for j := i - 1; j > 1 && !isPathPlaceholderSegment(parts[j]) && !isPathPlaceholderSegment(parts[j-1]); j-- {
				mappings := strings.Join(parts[:j], "/")
				if _, err := r.spec.OperationContract(mappings, http.MethodGet); err == nil {
					parent.MappingsPath = mappings
					break
				}
			}
		}
		parents = append(parents, parent)
	}
	return parents
}

// ParentPathValue returns the value of resource that fills the placeholder of
// parent in a nested path: the field of the registry entry for this position,
// or the id when the path addresses the parent by id, or else the identifier
// of the resource type (the name of a role, the alias of an identity
// provider, the id of a client). The name of the placeholder has no effect.
func (r *Resolver) ParentPathValue(parent PathParent, resource Resource) string {
	if value := rawStringField(resource.Data, parent.AddressField); value != "" {
		return value
	}
	// Some representations write the id with a leading underscore ("_id").
	id := rawFirstStringField(resource.Data, r.spec.IDFields(parent.Type))
	if parent.ByID && id != "" {
		return id
	}
	if identity, ok := r.identities[parent.Type]; ok {
		if value := IdentifierOf(resource, identity); value != "" {
			return value
		}
	}
	return id
}

// SiblingCollectionPaths returns the GET collection paths that list a resource
// type that has an item path and no collection GET of its own: the collections
// of other paths that end in the collection segment of the item path
// (/authentication/executions/{executionId} is listed by
// /authentication/flows/{flowAlias}/executions).
func (r *Resolver) SiblingCollectionPaths(resourceType string) []string {
	r.PathParents("") // builds collectionOwners
	var paths []string
	for _, op := range r.contracts[resourceType].AllOperations[http.MethodGet] {
		parts := strings.Split(op.Path, "/")
		if len(parts) < 2 || !isPathPlaceholderSegment(parts[len(parts)-1]) {
			continue
		}
		suffix := "/" + parts[len(parts)-2]
		for collection := range r.collectionOwners {
			if strings.HasSuffix(collection, suffix) && !slices.Contains(paths, collection) {
				paths = append(paths, collection)
			}
		}
	}
	sort.Strings(paths)
	return paths
}

// OwnedParent is a parent resource that the collection of its type does not
// list. It is read with a GET on Path, under each owner that has OwnerField
// set to true.
type OwnedParent struct {
	Type       string
	OwnerType  string
	Path       string
	OwnerField string
}

// OwnedParents returns the owned parents of resourceType: the registry rules
// (ADR 0005) that agree with the spec. Path is the path of the spec, with its
// parameter names.
func (r *Resolver) OwnedParents(resourceType string) []OwnedParent {
	var matched []OwnedParent
	for _, rule := range r.spec.OwnedParentRules(resourceType) {
		matched = append(matched, OwnedParent{Type: rule.Target, OwnerType: rule.Type, Path: rule.Path, OwnerField: rule.When})
	}
	return matched
}

// parentReferenceValue returns the value of a parent for a path: its id, or
// its identifier by the identity table of the spec.
func (r *Resolver) parentReferenceValue(parent Resource) string {
	if data := parent.Data; data != nil {
		if id, ok := data["id"].(string); ok && id != "" {
			return id
		}
	}
	return r.spec.IdentifierOf(parent)
}
