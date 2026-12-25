package manifest

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/rs/zerolog/log"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
)

const defaultFetchResources = "realm,user,client,group,role"

// ErrNotListable is the error of the fetch failure of a type that the spec
// gives no operation to list: it has only an item GET, and no collection
// holds its objects. Fetch sends no request for such a type.
var ErrNotListable = errors.New("the spec has no operation that lists the objects of this type")

type FetchQuery struct {
	Realm                string
	Resources            string
	Search               string
	Max                  int
	Parent               string
	IncludeRelationships bool
	Depth                int
	Filter               string
	ExactMatch           bool
	// FullRepresentation requests Keycloak's complete resource representation on
	// collection fetches by sending briefRepresentation=false. Keycloak's list
	// endpoints for users, groups and organizations otherwise return a brief
	// representation that omits the attributes map. The false default preserves
	// the existing brief behavior.
	FullRepresentation bool
}

// ChildFetchQuery configures a parent-scoped collection fetch (FetchChildren).
type ChildFetchQuery struct {
	// FullRepresentation requests briefRepresentation=false so children that
	// carry an attributes map (e.g. client roles) return it, matching the
	// representation flag on the realm-level fetch path (ISSUE 0001 parity).
	FullRepresentation bool
}

type FetchReport struct {
	Resources     []Resource
	Relationships []RelationshipOperation
	Failures      []FetchFailure
	// RealmIDs holds the ids of the fetched realms that the report needs to
	// make a canonical export: pass them to NormalizeForApply.
	RealmIDs []string
	// References holds lookup-only objects for fields and relationships.
	// NormalizeExport uses their names without exporting the objects.
	References []Resource
	// spec is the spec of the service that made the report.
	spec *kcapi.Spec
}

// FetchFailure describes a single resource that could not be fetched.
//
// NotFound is true when the underlying error was an HTTP 404, meaning an
// optional resource is simply absent rather than genuinely broken — for
// example authorization resources/scopes on a client that does not have
// authorization services enabled, or organizations on a realm where the
// feature is disabled. The command layer aggregates these separately from
// real failures so the output distinguishes "absent" from "broken".
//
// Resource is the resource type (e.g. "scope", "organization") and is used
// as the aggregation key. Detail carries additional context such as the
// parent identifier or realm.
type FetchFailure struct {
	Resource string
	Detail   string
	NotFound bool
	Err      error
}

func (f FetchFailure) String() string {
	s := f.Resource
	if f.Detail != "" {
		s += " " + f.Detail
	}
	if f.Err != nil {
		if s != "" {
			s += ": "
		}
		s += f.Err.Error()
	}
	return s
}

func fetchFailure(resource, detail string, err error) FetchFailure {
	return FetchFailure{
		Resource: resource,
		Detail:   detail,
		NotFound: isNotFound(err),
		Err:      err,
	}
}

func logFetchError(label string, err error) {
	evt := log.Logger.Error().Str("pkg", "admin").Err(err)
	if isNotFound(err) {
		evt = log.Logger.Debug().Str("pkg", "admin").Err(err)
	}
	evt.Msgf("fetch %s", label)
}

// isNotFound reports whether err is a typed kcapi error of KindNotFound,
// meaning an optional resource is absent rather than genuinely broken.
func isNotFound(err error) bool {
	var e *kcapi.Error
	return errors.As(err, &e) && e != nil && e.Kind == kcapi.KindNotFound
}

func (s *service) Fetch(ctx context.Context, query FetchQuery) (FetchReport, error) {
	ctx = s.commandContext(ctx)
	resourceList := strings.TrimSpace(query.Resources)
	if resourceList == "" {
		resourceList = defaultFetchResources
	}

	reqs, relationshipSelector := requestedResources(resourceList)
	explicitRelationships := relationshipSelector || query.IncludeRelationships
	var results []Resource
	var failures []FetchFailure
	var realmNames []string
	// A global-only request does not require access to the realm collection.
	if len(reqs) == 0 || slices.ContainsFunc(reqs, func(resource string) bool {
		return !s.Spec().IsGlobalCollection(resource)
	}) {
		realms, err := s.fetchRealms(ctx, query.Realm)
		if err != nil {
			return FetchReport{}, err
		}
		realmNames = realmNamesFromResources(s.Spec(), realms)
	}
	queryParams := buildQueryParams(s.Spec(), query)
	// One lister for each realm: a run reads each parent collection one time.
	listers := make(map[string]*parentLister, len(realmNames))
	for _, realm := range realmNames {
		listers[realm] = s.newParentLister(realm)
	}

	lists := make(referenceCollections)
	links := s.linkedItems()
	var linked []fieldReference
	for _, rawResource := range reqs {
		resource := strings.TrimSpace(rawResource)
		if resource == "" {
			continue
		}

		resourceParams := queryParams
		root := resource == s.Spec().RootType()
		if root {
			resourceParams = nil
		} else if s.Spec().NeedsFullRepresentation(resource) {
			resourceParams = forceFullRepresentation(s.Spec(), queryParams)
		}
		if root || s.Spec().IsGlobalCollection(resource) {
			fetched, err := s.fetchResourceCollection(ctx, resource, nil, query.Realm, resourceParams...)
			if err != nil {
				logFetchError(resource, err)
				failures = append(failures, fetchFailure(resource, "", err))
				continue
			}
			results = append(results, fetched...)
			continue
		}
		// A nested type has parent placeholders in its collection path. It is
		// fetched through each of its parents, or through the parents that
		// --parent names.
		nestedPaths, listable := s.nestedCollectionPaths(resource)
		if !listable {
			if link, ok := links[resource]; ok && slices.Contains(reqs, link.Type) {
				linked = append(linked, link)
				continue
			}
			failures = append(failures, FetchFailure{Resource: resource, Err: ErrNotListable})
			continue
		}
		if len(realmNames) == 0 {
			failures = append(failures, FetchFailure{Resource: resource, Detail: "no realms available"})
			continue
		}
		matchedParents := 0
		for _, realm := range realmNames {
			if len(nestedPaths) > 0 {
				for _, path := range nestedPaths {
					fetched, matched, nestedFailures := s.fetchThroughParents(ctx, listers[realm], resource, path, query.Parent, resourceParams)
					results = append(results, fetched...)
					failures = append(failures, nestedFailures...)
					matchedParents += matched
				}
				continue
			}
			fetched, fetchErr := s.fetchRealmScopedResources(ctx, resource, realm, resourceParams)
			// Search and Max can hide a target. Filter applies only after this read.
			if query.Search == "" && query.Max <= 0 {
				lists[[2]string{realm, resource}] = &referenceCollection{items: fetched}
			}
			if fetchErr != nil {
				logFetchError(resource+" for realm "+realm, fetchErr)
				failures = append(failures, fetchFailure(resource, realm, fetchErr))
				continue
			}
			results = append(results, fetched...)
		}
		if parent := strings.TrimSpace(query.Parent); parent != "" && len(nestedPaths) > 0 && matchedParents == 0 {
			failures = append(failures, FetchFailure{Resource: resource, Detail: fmt.Sprintf("no parent matches --parent %q", parent)})
		}
	}

	// Resolve item references after reading all explicitly selected owners.
	for _, link := range linked {
		items, errs := s.fetchLinkedItems(ctx, results, link)
		results = append(results, items...)
		failures = append(failures, errs...)
	}
	seeds := results
	if query.Filter != "" {
		seeds = filterResources(s.Spec(), results, query.Filter)
		results = seeds
	}

	var childTypes map[string]struct{}
	if query.Depth > 0 && len(realmNames) > 0 {
		var depthResources []Resource
		var depthFailures []FetchFailure
		depthResources, childTypes, depthFailures = s.fetchDepthLevels(ctx, query.Depth, realmNames, seeds, buildNestedQueryParams(s.Spec(), query), lists)
		results = append(results, depthResources...)
		failures = append(failures, depthFailures...)
	}

	relationships := make([]RelationshipOperation, 0)
	var references []Resource
	// Only a relationship-only query can read all parents without a seed.
	if (explicitRelationships || query.Depth > 1) && len(realmNames) > 0 && (len(results) > 0 || len(reqs) == 0) {
		if explicitRelationships {
			// Only the relationships of the fetched objects: a subset of the
			// types does not get all relationships of the realm.
			parentTypes := make(map[string]struct{})
			for _, r := range results {
				parentTypes[r.Type] = struct{}{}
			}
			fetchedRelationships, named, relationshipFailures := s.fetchRelationshipsForResources(ctx, realmNames, parentTypes, results)
			relationships = append(relationships, fetchedRelationships...)
			references = named
			failures = append(failures, relationshipFailures...)
		} else {
			parentTypes := make(map[string]struct{})
			for _, r := range seeds {
				parentTypes[r.Type] = struct{}{}
			}
			for t := range childTypes {
				parentTypes[t] = struct{}{}
			}
			scopedResources := make([]Resource, 0, len(seeds)+len(results))
			scopedResources = append(scopedResources, seeds...)
			for _, r := range results {
				if _, ok := parentTypes[r.Type]; ok {
					scopedResources = append(scopedResources, r)
				}
			}
			fetchedRelationships, named, relationshipFailures := s.fetchRelationshipsForResources(ctx, realmNames, parentTypes, scopedResources)
			relationships = append(relationships, fetchedRelationships...)
			references = named
			failures = append(failures, relationshipFailures...)
		}
	}

	for _, realm := range realmNames {
		references = append(references, listers[realm].references...)
	}
	report := FetchReport{Resources: results, Relationships: relationships, Failures: failures, References: references, spec: s.Spec()}
	s.fetchFieldReferences(ctx, &report, lists)
	return report, nil
}

// fetchFieldReferences looks up missing field targets and realm IDs without
// changing the set of exported resources. Read each collection at most once.
func (s *service) fetchFieldReferences(ctx context.Context, report *FetchReport, lists referenceCollections) {
	known := resourcesByID(report.Resources)
	maps.Copy(known, resourcesByID(report.References))
	read := make(map[[2]string]bool)
	rules := s.fieldReferences()
	for _, resource := range report.Resources {
		for _, rule := range rules {
			if !rule.ByID || rule.Type != resource.Type || !missingFieldReference(resource, rule, known, s.Spec().RootType()) {
				continue
			}
			target := rule.Target
			// The default parent of a top-level object is its realm.
			if target == resource.Type && !rule.MapValues {
				if isScopedParent(s.Spec(), resource) {
					continue
				}
				target = s.Spec().RootType()
			}
			key := [2]string{resource.Realm, target}
			if read[key] {
				continue
			}
			read[key] = true
			if err := s.fetchReferenceTarget(ctx, report, target, resource.Realm, lists); err != nil {
				report.Failures = append(report.Failures, fetchFailure(target, resource.Realm, err))
			}
		}
	}
}

func missingFieldReference(resource Resource, rule fieldReference, known map[scopedID]Resource, rootType string) bool {
	missing := func(value any) bool {
		id, _ := value.(string)
		_, found := known[scopedID{rule.Target, resource.Realm, id}]
		if !found && rule.Target == resource.Type && !rule.MapValues {
			_, found = known[scopedID{rootType, resource.Realm, id}]
		}
		return id != "" && !found
	}
	value := resource.Data[rule.Field]
	if !rule.MapValues {
		return missing(value)
	}
	values, _ := value.(map[string]any)
	for _, id := range values {
		if missing(id) {
			return true
		}
	}
	return false
}

func (s *service) fetchReferenceTarget(ctx context.Context, report *FetchReport, target, realm string, lists referenceCollections) error {
	resolver := s.Spec().Resolver()
	if target == s.Spec().RootType() {
		get, err := resolver.ResolveResourceOperation(target, "", http.MethodGet, kcapi.OperationSingle)
		if err != nil || returnsCollection(get) {
			return nil
		}
		root, _, err := s.specClient.FetchResource(ctx, s.Spec().RootResource(realm))
		if err != nil {
			return err
		}
		if id := stringID(root.Data, "id"); id != "" {
			report.RealmIDs = append(report.RealmIDs, id)
			// NormalizeExport needs the realm with its ID, unlike the flat RealmIDs API.
			ref := s.Spec().RootResource(realm)
			ref.Data["id"] = id
			report.References = append(report.References, ref)
		}
		return nil
	}

	// An item-only or nested route cannot be listed with the realm alone.
	get, err := resolver.ResolveResourceOperation(target, "", http.MethodGet, kcapi.OperationCollection)
	if err != nil || strings.HasSuffix(get.Path, "}") || len(resolver.PathParents(get.Path)) > 0 {
		return nil
	}
	list, err := s.referenceCollection(ctx, lists, realm, target)
	if err != nil {
		return err
	}
	report.References = append(report.References, list.items...)
	return nil
}

// FetchChildren returns one child collection of one parent resource — e.g. the
// roles of a single client — with exactly one HTTP GET and none of Fetch's depth
// fan-out or realm-wide reference-resolution sweep. parent must carry enough
// identity to render the nested path (typically Realm + Data["id"]).
//
// Returned children carry Type=childType, Realm=parent.Realm, the parent's scope
// in ParentType, and the parent reference field(s) needed to re-fetch or apply
// them, matching what Fetch with Depth: 1 produces. A 404 on the child collection
// is reported as a FetchFailure{NotFound: true} rather than a hard error,
// consistent with the depth traversal, so an absent optional collection is
// benign for the caller.
//
// The child collection path is selected by matching the parent's placeholder
// chain (Spec.ScopedChildCollection), which reaches two-parent paths the deduped
// downward graph collapses — an organization group's children live at
// /organizations/{org-id}/groups/{group-id}/children. A caller recurses by
// passing each returned child straight back in; org groups keep
// ParentType=organization (a scope marker) at every level so descent terminates
// only on an empty read.
func (s *service) FetchChildren(ctx context.Context, parent Resource, childType string, query ChildFetchQuery) (FetchReport, error) {
	ctx = s.commandContext(ctx)
	path, inherited, ok := s.Spec().ScopedChildCollection(parent.Type, parent.ParentType, childType)
	if !ok {
		return FetchReport{}, fmt.Errorf("no child collection %q under parent %q", childType, parent.Type)
	}

	var params []map[string]string
	if query.FullRepresentation {
		params = forceFullRepresentation(s.Spec(), nil)
	}

	// An org-scoped parent (its ParentType is a distinct grandparent type, e.g.
	// organization) needs the grandparent chain (orgId) propagated to children and
	// the scope marker preserved so recursion keeps selecting the org path. The
	// single-parent case keeps the existing immediate parent-reference injection.
	var (
		fetched  []Resource
		fetchErr error
	)
	if isScopedParent(s.Spec(), parent) {
		fetched, fetchErr = s.fetchScopedChildren(ctx, childType, path, parent, inherited, params...)
	} else {
		fetched, fetchErr = s.fetchNestedResourceCollection(ctx, childType, path, parent.Type, parent, params...)
	}
	if fetchErr != nil {
		logFetchError(childType+" under "+parent.Type, fetchErr)
		return FetchReport{
			Failures: []FetchFailure{fetchFailure(childType, parent.Type+":"+s.Spec().IdentifierOf(parent), fetchErr)},
			spec:     s.Spec(),
		}, nil
	}
	return FetchReport{Resources: fetched, References: []Resource{parent}, spec: s.Spec()}, nil
}

// isScopedParent reports whether parent must descend through the scoped
// child-collection selector (an org-style grandparent chain, e.g. a group under
// an organization) rather than the structural downward path. The realm is never
// a scoping grandparent: the realm placeholder is stripped from every path's
// placeholder chain, so ScopedChildCollection can never match a realm-rooted
// child collection. A realm-child (identity provider, client, group, ...) must
// therefore descend structurally — exactly as a directly-named seed does, whose
// ParentType is empty. Without excluding "realm" here the cascade halts one
// level below the realm, so `fetch realm --depth N` reaches identity providers
// but not their mappers, clients but not their roles or protocol mappers, and
// groups but not their subgroups (ISSUE 0009).
func isScopedParent(spec *kcapi.Spec, parent Resource) bool {
	return parent.ParentType != "" &&
		parent.ParentType != parent.Type &&
		parent.ParentType != spec.RootType()
}

// fetchScopedChildren fetches a child collection under an org-scoped parent. It
// tags children with the parent's scope (ParentType) and copies the inherited
// grandparent-chain fields (orgId) from the parent, but deliberately injects no
// immediate parent id: on the org children path {group-id} is a collection
// placeholder rendered from the parent's own id, and a groupId in the child's
// data would win via camel-case lookup and re-fetch the parent's children
// (the ISSUE 0005 Gap 3 hazard, on a collection path). Children are identified by
// (orgId, own id, ParentType).
func (s *service) fetchScopedChildren(ctx context.Context, childType, path string, parent Resource, inherited []string, params ...map[string]string) ([]Resource, error) {
	contract := kcapi.OperationContract{Path: path, Method: http.MethodGet}
	scope, err := s.Spec().Resolver().PathParams(parent, contract)
	if err != nil {
		return nil, err
	}

	raw, err := s.specClient.FetchPathCollection(ctx, path, scope, params...)
	if err != nil {
		return nil, classifyError(err, 0, "fetch", childType)
	}

	inheritedVals := make(map[string]string, len(inherited))
	for _, field := range inherited {
		if v, ok := parent.Data[field].(string); ok && v != "" {
			inheritedVals[field] = v
		}
	}

	// Key a non-same-type child (e.g. an org group's members, which are users) to
	// its immediate parent by that parent's own id. A same-type child (a nested
	// group) is deliberately excluded: the field would collide with the child's own
	// {group-id} placeholder on the next recursion and re-fetch the parent's
	// children (ISSUE 0005 Gap 3 / ISSUE 0006).
	if childType != parent.Type {
		for field, value := range s.Spec().Resolver().ParentReferenceFields(path, parent.Type, parent) {
			if _, ok := inheritedVals[field]; !ok {
				inheritedVals[field] = value
			}
		}
	}

	resources := make([]Resource, len(raw))
	for i, item := range raw {
		for field, value := range inheritedVals {
			if _, ok := item[field]; !ok {
				item[field] = value
			}
		}
		resources[i] = Resource{
			Type:       childType,
			Realm:      parent.Realm,
			ParentType: parent.ParentType,
			Data:       item,
		}
	}
	return resources, nil
}

func (s *service) fetchRealms(ctx context.Context, realm string) ([]Resource, error) {
	realm = strings.TrimSpace(realm)
	if realm != "" {
		return []Resource{s.Spec().RootResource(realm)}, nil
	}

	rootType := s.Spec().RootType()
	realms, err := s.specClient.FetchResources(ctx, rootType, nil)
	if err != nil {
		return nil, classifyError(err, 0, "fetch", rootType)
	}
	return realms, nil
}

func (s *service) fetchRealmScopedResources(ctx context.Context, resource, realm string, params []map[string]string) ([]Resource, error) {
	fetched, err := s.fetchResourceCollection(ctx, resource, map[string]string{s.Spec().RealmParam(): realm}, "", params...)
	if err != nil {
		return nil, err
	}
	for i := range fetched {
		fetched[i].Realm = realm
	}
	return fetched, nil
}

// nestedCollectionPaths returns the collection paths of a nested resource
// type: a type whose collection GET has parent placeholders, or that has a
// collection only under a parent. The paths come from the parent graph of
// the spec (one path for each parent type); a read-only nested type has the
// one path of its collection GET. A top-level type gives nil. The second
// result is false for a type that has only an item GET and no such path.
func (s *service) nestedCollectionPaths(resourceType string) ([]string, bool) {
	resolver := s.Spec().Resolver()
	op, err := resolver.ResolveResourceOperation(resourceType, "", http.MethodGet, kcapi.OperationCollection)
	hasCollection := err == nil && !strings.HasSuffix(op.Path, "}")
	if hasCollection && len(resolver.PathParents(op.Path)) == 0 {
		return nil, true
	}
	if routes := resolver.CollectionRoutes(resourceType, op.Path); len(routes) > 0 {
		sort.Strings(routes)
		return routes, true
	}

	var paths []string
	downward, _ := s.Spec().BuildDownwardGraph()
	for _, children := range downward {
		for _, child := range children {
			if child.ChildType == resourceType && !slices.Contains(paths, child.Path) {
				paths = append(paths, child.Path)
			}
		}
	}
	sort.Strings(paths)
	switch {
	case len(paths) > 0:
	case hasCollection:
		paths = []string{op.Path}
	default:
		// No collection GET of its own: the collections that list its items.
		paths = resolver.SiblingCollectionPaths(resourceType)
	}
	return paths, err != nil || len(paths) > 0
}

// fetchThroughParents fetches the collection at a nested path one time for
// each set of parents. parentFilter is the --parent value: a comma-separated
// list that selects the parent of each placeholder by position. Each child
// gets the type of its direct parent in ParentType and the parent reference
// fields, as the depth traversal gives them. The second result is the number
// of sets of parents.
func (s *service) fetchThroughParents(ctx context.Context, lister *parentLister, resourceType, path, parentFilter string, params []map[string]string) ([]Resource, int, []FetchFailure) {
	var filters []string
	if strings.TrimSpace(parentFilter) != "" {
		filters = strings.Split(parentFilter, ",")
	}
	bindings, failures := lister.bindings(ctx, resourceType, path, "", filters)
	collection := s.collectionName(resourceType, path)
	enumerator, _ := s.itemEnumerator(resourceType)

	var results []Resource
	for _, binding := range bindings {
		fetched, err := s.specClient.FetchPathCollection(ctx, path, binding.scope, params...)
		if err != nil {
			err = classifyError(err, 0, "fetch", resourceType)
			logFetchError(resourceType+" at "+kcapi.RenderPath(path, binding.scope), err)
			failures = append(failures, fetchFailure(resourceType, kcapi.RenderPath(path, binding.scope), err))
			continue
		}
		lister.references = append(lister.references, binding.last)
		if path == enumerator {
			view := s.Spec().Resolver().CollectionType(path)
			for _, raw := range fetched {
				item, err := s.listedItem(ctx, Resource{Type: resourceType, Realm: lister.realm, Data: raw}, view)
				if err != nil {
					failures = append(failures, fetchFailure(resourceType, stringID(raw, "id"), err))
					continue
				}
				results = append(results, item)
			}
			continue
		}
		for _, raw := range fetched {
			for field, value := range binding.fields {
				if _, ok := raw[field]; !ok {
					raw[field] = value
				}
			}
			results = append(results, Resource{Type: resourceType, Realm: lister.realm, ParentType: binding.parentType, Collection: collection, Data: raw})
		}
	}
	return results, len(bindings), failures
}

// parentBinding is one way to fill the parent placeholders of a nested path.
type parentBinding struct {
	scope      map[string]string // path parameter values, with the realm
	fields     map[string]string // parent reference fields of a child
	parentType string            // type of the last parent
	last       Resource          // the last parent
}

// parentLister lists the parents of nested paths in one realm. It keeps each
// list, so that a run reads each parent collection one time.
type parentLister struct {
	s     *service
	realm string
	// limited makes index the only source of top-level parents. Parents that
	// are nested under them still come from the server.
	limited bool
	index   map[string][]Resource

	references []Resource     // parents needed to name references in the export
	failures   []FetchFailure // failures of owned parents, for the next bindings result

	lists    map[string][]Resource
	listErrs map[string]error
	downward map[string][]kcapi.DownwardChild
}

func (s *service) newParentLister(realm string) *parentLister {
	return &parentLister{s: s, realm: realm, lists: map[string][]Resource{}, listErrs: map[string]error{}}
}

// bindings returns each set of parents that fills the placeholders of path.
// filters selects the parent of each placeholder by position (by path value,
// identifier or name); when the parents cannot be listed, the filter is the
// path value. A parent collection that cannot be read gives a failure with
// the name resource. owner is the type of the relationship owner, or "": the
// first placeholder of that type is the owner, the placeholders before it are
// its scope and the placeholders after it are targets. A limited lister takes
// the owner from its index and lists the targets from the server.
func (l *parentLister) bindings(ctx context.Context, resource, path, owner string, filters []string) ([]parentBinding, []FetchFailure) {
	parents := l.s.Spec().Resolver().PathParents(path)
	ownerDepth := slices.IndexFunc(parents, func(parent kcapi.PathParent) bool { return parent.Type == owner })
	if owner == "" || ownerDepth < 0 {
		ownerDepth = len(parents)
	}
	var bindings []parentBinding
	var failures []FetchFailure

	var walk func(depth int, binding parentBinding)
	walk = func(depth int, binding parentBinding) {
		if depth == len(parents) {
			bindings = append(bindings, binding)
			return
		}
		parent := parents[depth]
		filter := ""
		if depth < len(filters) {
			filter = strings.TrimSpace(filters[depth])
		}
		bind := func(value string, resource Resource) {
			next := parentBinding{
				scope:      copyParams(binding.scope, map[string]string{parent.Placeholder: value}),
				fields:     copyParams(binding.fields, map[string]string{parent.Field: value}),
				parentType: parent.Type,
				last:       resource,
			}
			walk(depth+1, next)
		}

		var candidates []Resource
		var err error
		_, indexed := l.index[parent.Type]
		switch {
		case depth == ownerDepth && l.limited && indexed:
			candidates = l.indexed(parent, binding)
		case depth > ownerDepth:
			candidates, err = l.fetch(ctx, parent, binding)
		default:
			candidates, err = l.list(ctx, parent, binding)
		}
		// Only a parent without a listing is addressed with the filter value.
		// A failed listing is a failure with or without a filter.
		unlisted := err != nil && filter != "" && parent.CollectionPath == ""
		if err != nil && !unlisted {
			failures = append(failures, fetchFailure(resource, "parents for {"+parent.Placeholder+"} of "+kcapi.RenderPath(path, binding.scope), err))
			return
		}
		if err == nil && parent.MappingsPath != "" {
			candidates = l.named(ctx, parent, binding, candidates)
		}
		for _, candidate := range candidates {
			value := l.s.Spec().Resolver().ParentPathValue(parent, candidate)
			if value == "" {
				continue
			}
			if filter != "" && filter != value && filter != l.s.Spec().IdentifierOf(candidate) && filter != l.s.Spec().NameOf(candidate) {
				continue
			}
			bind(value, candidate)
		}
		if unlisted {
			bind(filter, Resource{Type: parent.Type, Realm: l.realm})
		}
	}
	walk(0, parentBinding{scope: map[string]string{l.s.Spec().RealmParam(): l.realm}})
	// Failures of parent lists that read owned parents (service accounts).
	failures = append(failures, l.failures...)
	l.failures = nil
	return bindings, failures
}

// named returns the candidates that the answer of parent.MappingsPath names,
// by path value, identifier or name. The answer is read one time for the
// parents that binding already has. When it cannot be read, all candidates
// stay.
func (l *parentLister) named(ctx context.Context, parent kcapi.PathParent, binding parentBinding, candidates []Resource) []Resource {
	raw, err := l.fetchPath(ctx, parent.Type, parent.MappingsPath, binding.scope)
	if err != nil {
		return candidates
	}
	names := make(map[string]struct{})
	var collect func(value interface{})
	collect = func(value interface{}) {
		switch typed := value.(type) {
		case string:
			names[typed] = struct{}{}
		case []interface{}:
			for _, item := range typed {
				collect(item)
			}
		case map[string]interface{}:
			for key, item := range typed {
				names[key] = struct{}{}
				collect(item)
			}
		}
	}
	for _, item := range raw {
		collect(item)
	}
	var kept []Resource
	for _, candidate := range candidates {
		for _, name := range []string{l.s.Spec().Resolver().ParentPathValue(parent, candidate), l.s.Spec().IdentifierOf(candidate), l.s.Spec().NameOf(candidate)} {
			if _, ok := names[name]; ok {
				kept = append(kept, candidate)
				break
			}
		}
	}
	return kept
}

// list returns the parents that can fill one placeholder, under the parents
// that binding already has.
func (l *parentLister) list(ctx context.Context, parent kcapi.PathParent, binding parentBinding) ([]Resource, error) {
	// A type that is not in the index (the client of a client role of a
	// fetched user) comes from the server.
	if _, indexed := l.index[parent.Type]; indexed && l.limited && parent.CollectionPath != "" && !l.nested(parent) {
		return l.indexed(parent, binding), nil
	}
	return l.fetch(ctx, parent, binding)
}

func (l *parentLister) nested(parent kcapi.PathParent) bool {
	return len(l.s.Spec().Resolver().PathParents(parent.CollectionPath)) > 0
}

// indexed returns the indexed resources that can fill the placeholder of
// parent under binding. A top-level parent is not scoped to an other parent.
// A nested parent has the parent reference fields of binding: a realm role is
// not a role of a client.
func (l *parentLister) indexed(parent kcapi.PathParent, binding parentBinding) []Resource {
	nested := l.nested(parent)
	var parents []Resource
	seen := make(map[string]struct{})
	for _, r := range l.index[parent.Type] {
		// A resource that is scoped to an other parent (a group of an
		// organization, a role of a client) is not an item of the
		// top-level collection.
		if _, dup := seen[l.s.Spec().IdentifierOf(r)]; dup || (!nested && isScopedParent(l.s.Spec(), r)) || (nested && !inScope(r, binding)) {
			continue
		}
		seen[l.s.Spec().IdentifierOf(r)] = struct{}{}
		parents = append(parents, r)
	}
	return parents
}

func inScope(r Resource, binding parentBinding) bool {
	for field, value := range binding.fields {
		if r.Data[field] != value {
			return false
		}
	}
	return true
}

// fetch lists the parents of one placeholder from the server, one time for
// each collection.
func (l *parentLister) fetch(ctx context.Context, parent kcapi.PathParent, binding parentBinding) ([]Resource, error) {
	if parent.CollectionPath == "" {
		return nil, fmt.Errorf("the spec has no collection that lists the parents for path parameter %q; give the value with --parent", parent.Placeholder)
	}
	nested := l.nested(parent)
	key := kcapi.RenderPath(parent.CollectionPath, binding.scope)
	if parents, ok := l.lists[key]; ok {
		return parents, l.listErrs[key]
	}
	parents, err := l.read(ctx, parent, binding, nested)
	l.lists[key], l.listErrs[key] = parents, err
	return parents, err
}

func (l *parentLister) read(ctx context.Context, parent kcapi.PathParent, binding parentBinding, nested bool) ([]Resource, error) {
	s := l.s
	resolver := s.Spec().Resolver()

	var parents []Resource
	if op, err := resolver.ResolveResourceOperation(parent.Type, "", http.MethodGet, kcapi.OperationCollection); err == nil && op.Path == parent.CollectionPath {
		// The collection of the type itself: read all pages.
		parents, err = s.fetchResourceCollection(ctx, parent.Type, binding.scope, "")
		if err != nil {
			return nil, err
		}
	} else {
		raw, err := l.fetchPath(ctx, parent.Type, parent.CollectionPath, binding.scope)
		if err != nil {
			return nil, err
		}
		for _, item := range raw {
			parents = append(parents, Resource{Type: parent.Type, ParentType: binding.parentType, Data: item})
		}
	}

	if nested {
		children, err := l.sameTypeChildren(ctx, parent, binding, parents)
		if err != nil {
			return nil, err
		}
		parents = append(parents, children...)
	} else {
		for _, owned := range resolver.OwnedParents(parent.Type) {
			ownerBindings, ownerFailures := l.bindings(ctx, parent.Type, owned.Path, "", nil)
			l.failures = append(l.failures, ownerFailures...)
			for _, owner := range ownerBindings {
				if enabled, _ := owner.last.Data[owned.OwnerField].(bool); !enabled {
					continue
				}
				raw, err := l.fetchPath(ctx, parent.Type, owned.Path, owner.scope)
				if isNotFound(err) {
					continue
				}
				if err != nil {
					return nil, err
				}
				for _, item := range raw {
					parents = append(parents, Resource{Type: parent.Type, Data: item})
				}
			}
		}
	}

	for i := range parents {
		parents[i].Realm = l.realm
	}
	return parents, nil
}

// sameTypeChildren returns the descendants of parents that the collection
// under an other parent does not list: the collection of the groups of an
// organization has the top-level groups only, and their child groups are
// parents too. The child collection comes from the parent graph of the spec.
func (l *parentLister) sameTypeChildren(ctx context.Context, parent kcapi.PathParent, binding parentBinding, parents []Resource) ([]Resource, error) {
	spec := l.s.Spec()
	if l.downward == nil {
		l.downward, _ = spec.BuildDownwardGraph()
	}
	contains := slices.ContainsFunc(l.downward[parent.Type], func(child kcapi.DownwardChild) bool {
		return child.ChildType == parent.Type
	})
	if !contains {
		return nil, nil
	}
	childPath, _, ok := spec.ScopedChildCollection(parent.Type, binding.parentType, parent.Type)
	if !ok {
		return nil, nil
	}
	chain := spec.Resolver().PathParents(childPath)
	self := chain[len(chain)-1]

	var children []Resource
	seen := make(map[string]struct{})
	queue := slices.Clone(parents)
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		value := spec.Resolver().ParentPathValue(self, current)
		if _, done := seen[value]; done || value == "" {
			continue
		}
		seen[value] = struct{}{}
		raw, err := l.fetchPath(ctx, parent.Type, childPath, copyParams(binding.scope, map[string]string{self.Placeholder: value}))
		if isNotFound(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, item := range raw {
			child := Resource{Type: parent.Type, ParentType: binding.parentType, Data: item}
			children = append(children, child)
			queue = append(queue, child)
		}
	}
	return children, nil
}

func (l *parentLister) fetchPath(ctx context.Context, resourceType, path string, scope map[string]string) ([]map[string]interface{}, error) {
	raw, err := l.s.specClient.FetchPathCollection(ctx, path, scope)
	if err != nil {
		return nil, classifyError(err, 0, "fetch", resourceType)
	}
	return raw, nil
}

func (s *service) fetchResourceCollection(ctx context.Context, resource string, scope map[string]string, realmFilter string, params ...map[string]string) ([]Resource, error) {
	fetched, err := s.specClient.FetchResources(ctx, resource, scope, params...)
	if err != nil {
		return nil, classifyError(err, 0, "fetch", resource)
	}

	if realmFilter == "" || resource != s.Spec().RootType() {
		return fetched, nil
	}

	filtered := make([]Resource, 0)
	for _, item := range fetched {
		if item.Realm == realmFilter {
			filtered = append(filtered, item)
		}
	}
	return filtered, nil
}

// buildQueryParams returns the query parameters of a fetch. The names come
// from the registry of pkg/kcapi (ADR 0001); a role that the spec does not
// have gives no parameter.
func buildQueryParams(spec *kcapi.Spec, query FetchQuery) []map[string]string {
	params := make(map[string]string)
	set := func(role, value string) {
		if name := spec.QueryParamName(role); name != "" {
			params[name] = value
		}
	}
	if query.Search != "" {
		set(kcapi.QueryParamSearch, query.Search)
	}
	if query.Max > 0 {
		set(kcapi.QueryParamPageSize, fmt.Sprintf("%d", query.Max))
	}
	if query.ExactMatch {
		set(kcapi.QueryParamExactMatch, "true")
	}
	// Only operations declaring the parameter receive it: kcapi's fetch layer
	// drops undeclared query params against the spec (declaredQueryParams).
	if query.FullRepresentation {
		set(kcapi.QueryParamFullRepresentation, "false")
	}

	if len(params) == 0 {
		return nil
	}

	return []map[string]string{params}
}

// forceFullRepresentation returns params with the full representation forced
// on, preserving any other query params (search, max, exact) already present.
func forceFullRepresentation(spec *kcapi.Spec, params []map[string]string) []map[string]string {
	merged := map[string]string{}
	for _, p := range params {
		for k, v := range p {
			merged[k] = v
		}
	}
	if name := spec.QueryParamName(kcapi.QueryParamFullRepresentation); name != "" {
		merged[name] = "false"
	}
	if len(merged) == 0 {
		return nil
	}
	return []map[string]string{merged}
}

// buildNestedQueryParams returns the query params that apply to structural child
// collections. Only the representation flag propagates: search and max scope the
// requested resources, and forwarding them would silently filter children too.
func buildNestedQueryParams(spec *kcapi.Spec, query FetchQuery) []map[string]string {
	if !query.FullRepresentation {
		return nil
	}
	return forceFullRepresentation(spec, nil)
}

func realmNamesFromResources(spec *kcapi.Spec, realms []Resource) []string {
	names := make([]string, 0, len(realms))
	for _, realm := range realms {
		if name := realmName(spec, realm); name != "" {
			names = append(names, name)
		}
	}
	return names
}

func realmName(spec *kcapi.Spec, realm Resource) string {
	if name := strings.TrimSpace(realm.Realm); name != "" {
		return name
	}
	if name := strings.TrimSpace(spec.DisplayNameOf(realm)); name != "" {
		return name
	}
	return ""
}

func requestedResources(resourceList string) ([]string, bool) {
	parts := strings.Split(resourceList, ",")
	resources := make([]string, 0, len(parts))
	includeRelationships := false
	for _, raw := range parts {
		resource := strings.TrimSpace(raw)
		if resource == "" {
			continue
		}
		if resource == "relationship" || resource == "relationships" {
			includeRelationships = true
			continue
		}
		resources = append(resources, resource)
	}
	return resources, includeRelationships
}

func (s *service) fetchDepthLevels(ctx context.Context, depth int, realmNames []string, seeds []Resource, nestedParams []map[string]string, lists referenceCollections) ([]Resource, map[string]struct{}, []FetchFailure) {
	downward, err := s.Spec().BuildDownwardGraph()
	if err != nil {
		return nil, nil, []FetchFailure{{Resource: "depth-graph", Err: err}}
	}

	childParents := make(map[string][]string)
	childTypes := make(map[string]struct{})
	for parentType, children := range downward {
		for _, child := range children {
			childParents[child.ChildType] = append(childParents[child.ChildType], parentType)
			childTypes[child.ChildType] = struct{}{}
		}
	}

	// The relationship views of the registry (ADR 0005), in sorted order.
	var views []string
	if contracts, err := s.Spec().ResourceContracts(); err == nil {
		for _, resourceType := range slices.Sorted(maps.Keys(contracts)) {
			if s.Spec().IsRelationshipView(resourceType) {
				views = append(views, resourceType)
			}
		}
	}
	var results []Resource
	var failures []FetchFailure
	seen := make(map[depthKey]struct{})
	for _, r := range seeds {
		seen[s.depthKey(r)] = struct{}{}
	}

	frontier := seeds
	pending := seeds
	rootType := s.Spec().RootType()
	for level := 0; level < depth; level++ {
		var levelResources []Resource

		for _, parent := range frontier {
			children := downward[parent.Type]
			// An org-scoped parent (its ParentType is a distinct grandparent type,
			// e.g. a group under an organization) descends through the scoped child
			// collection — the same mechanism FetchChildren uses — so the traversal
			// follows /organizations/{org-id}/groups/{group-id}/children instead of
			// the realm children path Keycloak rejects for org groups, and keeps the
			// org scope marker so descent continues past one level (ISSUE 0006).
			scoped := isScopedParent(s.Spec(), parent)

			// collect appends fetched children, deduped. The fetch helpers already
			// tag Realm and ParentType (parent.Type for the structural case, the org
			// scope for the scoped case); do not overwrite, or a scoped child would
			// lose its organization marker and the next level would resolve to the
			// realm children path.
			collect := func(childType string, fetched []Resource, fetchErr error) {
				if fetchErr != nil {
					failures = append(failures, fetchFailure(childType, parent.Type+":"+s.Spec().IdentifierOf(parent), fetchErr))
					return
				}
				for i := range fetched {
					key := s.depthKey(fetched[i])
					// An item of a relationship view (a member) is a membership
					// edge, not a unique resource: the same user can be in several
					// groups. Its key has its parent too (ISSUE 0007).
					if slices.Contains(views, childType) {
						key.parentType = parent.Type
						key.parent = s.Spec().IdentifierOf(parent)
					}
					if _, ok := seen[key]; ok {
						continue
					}
					seen[key] = struct{}{}
					levelResources = append(levelResources, fetched[i])
				}
			}

			for _, child := range children {
				if scoped {
					path, inherited, ok := s.Spec().ScopedChildCollection(parent.Type, parent.ParentType, child.ChildType)
					if !ok {
						continue
					}
					fetched, fetchErr := s.fetchScopedChildren(ctx, child.ChildType, path, parent, inherited, nestedParams...)
					collect(child.ChildType, fetched, fetchErr)
				} else {
					fetched, fetchErr := s.fetchNestedResourceCollection(ctx, child.ChildType, child.Path, parent.Type, parent, nestedParams...)
					if parent.Type == rootType {
						lists[[2]string{parent.Realm, child.ChildType}] = &referenceCollection{items: fetched}
					}
					collect(child.ChildType, fetched, fetchErr)
				}
			}

			// A scoped parent can also own a relationship view (the GET-only
			// members of an organization group): it is not a structural child (no
			// POST), so it is absent from the downward graph. It is read here, at
			// every level, each item keyed to its parent (ISSUE 0007).
			if scoped {
				for _, view := range views {
					if path, inherited, ok := s.Spec().ScopedChildCollection(parent.Type, parent.ParentType, view); ok {
						fetched, fetchErr := s.fetchScopedChildren(ctx, view, path, parent, inherited, nestedParams...)
						collect(view, fetched, fetchErr)
					}
				}
			}
		}

		// Scan children now, but follow a newly found reference at the next level.
		references, refFailures := s.resolveLevelReferences(ctx, realmNames, slices.Concat(pending, levelResources), downward[rootType], lists)
		firstReference := len(levelResources)
		failures = append(failures, refFailures...)
		for _, r := range references {
			key := s.depthKey(r)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			levelResources = append(levelResources, r)
		}

		pending = levelResources[firstReference:]

		results = append(results, levelResources...)
		frontier = levelResources
		if len(frontier) == 0 {
			break
		}
	}

	return results, childTypes, failures
}

func (s *service) fetchNestedResourceCollection(ctx context.Context, childType, path, parentType string, parent Resource, params ...map[string]string) ([]Resource, error) {
	routes := s.Spec().Resolver().CollectionRoutes(childType, path)
	if len(routes) == 0 {
		return s.fetchChildPath(ctx, childType, path, parentType, parent, params...)
	}
	var result []Resource
	for _, route := range routes {
		items, err := s.fetchChildPath(ctx, childType, route, parentType, parent, params...)
		if err != nil {
			return nil, err
		}
		result = append(result, items...)
	}
	return result, nil
}

func (s *service) fetchChildPath(ctx context.Context, childType, path, parentType string, parent Resource, params ...map[string]string) ([]Resource, error) {
	contract := kcapi.OperationContract{Path: path, Method: http.MethodGet}
	scope, err := s.Spec().Resolver().PathParams(parent, contract)
	if err != nil {
		return nil, err
	}

	fetched, err := s.specClient.FetchPathCollection(ctx, path, scope, params...)
	if err != nil {
		return nil, classifyError(err, 0, "fetch", childType)
	}

	parentFields := s.Spec().Resolver().ParentReferenceFields(path, parentType, parent)
	collection := s.collectionName(childType, path)

	resources := make([]Resource, len(fetched))
	for i, raw := range fetched {
		for field, value := range parentFields {
			if _, ok := raw[field]; !ok {
				raw[field] = value
			}
		}
		resources[i] = Resource{
			Type:       childType,
			Realm:      parent.Realm,
			ParentType: parentType,
			Collection: collection,
			Data:       raw,
		}
	}
	return resources, nil
}

func indexResourcesByTypeRealm(resources []Resource) map[string]map[string][]Resource {
	index := make(map[string]map[string][]Resource)
	for _, r := range resources {
		byRealm, ok := index[r.Type]
		if !ok {
			byRealm = make(map[string][]Resource)
			index[r.Type] = byRealm
		}
		byRealm[r.Realm] = append(byRealm[r.Realm], r)
	}
	return index
}

type depthKey struct {
	resource, parentType, parent string
}

// A name such as a client role name is unique only under its parent. Keep
// server IDs and realm children keyed like direct seeds and UUID references.
func (s *service) depthKey(r Resource) depthKey {
	key := depthKey{resource: resourceKey(s.Spec(), r)}
	if isScopedParent(s.Spec(), r) && !s.identifiedByID(r) {
		key.parentType = r.ParentType
		key.parent = strings.Join(s.parentValues(r), "|")
	}
	return key
}

// identifiedByID tells if the first identifier field of the spec identity
// that r fills is an ID field. A type with no identity uses its ID.
func (s *service) identifiedByID(r Resource) bool {
	identity, ok := s.resourceIdentity(r.Type)
	if !ok {
		return true
	}
	for _, field := range identity.IdentifierFields {
		if stringID(r.Data, field) != "" {
			return slices.Contains(s.Spec().IDFields(r.Type), field)
		}
	}
	return false
}

// resourceKey is the key of a fetched object for the removal of duplicates.
func resourceKey(spec *kcapi.Spec, r Resource) string {
	key := strings.Join([]string{r.Type, r.Realm, spec.IdentifierOf(r)}, "|")
	if r.Collection != "" {
		key += "|" + r.Collection
	}
	return key
}

func filterResources(spec *kcapi.Spec, resources []Resource, filter string) []Resource {
	needle := strings.ToLower(strings.TrimSpace(filter))
	out := make([]Resource, 0, len(resources))
	for _, r := range resources {
		if strings.ToLower(spec.NameOf(r)) == needle || strings.ToLower(spec.IdentifierOf(r)) == needle {
			out = append(out, r)
		}
	}
	return out
}
