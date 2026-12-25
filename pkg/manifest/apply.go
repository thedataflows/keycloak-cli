package manifest

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"path"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/pb33f/libopenapi/datamodel/high/base"
	"github.com/rs/zerolog/log"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
)

type ApplyOptions struct {
	DryRun          bool
	Delete          bool
	ContinueOnError bool
	Reconcile       bool
}
type ApplyReport struct {
	Results []ApplyResult
	Failed  int
}

type ApplyResult struct {
	Resource  string `json:"resource"`
	Realm     string `json:"realm,omitempty"`
	Name      string `json:"name"`
	Action    string `json:"action"`
	Status    int    `json:"status"`
	Error     string `json:"error,omitempty"`
	CreatedID string `json:"createdId,omitempty"`
	// Warning is the text of a result with Action "warning": the apply went
	// on, but it could not resolve a reference or it removed a value.
	Warning string `json:"warning,omitempty"`

	// typedErr holds the structured *kcapi.Error counterpart of Error so
	// callers can use errors.As on the value returned by Apply. Unexported
	// because the public surface is Error (string) plus the typed error
	// surfaced through Apply's return value.
	typedErr *kcapi.Error
}

func (s *service) Apply(ctx context.Context, resources []Resource, relationships []RelationshipOperation, options ApplyOptions) (ApplyReport, error) {
	ctx = s.commandContext(ctx)
	realmFinalization := make([]Resource, 0)
	// finalized holds, by index of applyResources, the realm that carries its
	// deferred fields: validation checks those fields before any request.
	finalized := make(map[int]Resource)
	// A relationship view (the members of an organization group, ISSUE 0007) is
	// the read side of a relationship: it is written as a relationship, not as
	// a resource. Such resources are not validated and not applied; each is
	// recorded as skipped. The registry of pkg/kcapi gives the views (ADR 0005).
	rootType := s.Spec().RootType()
	readOnlyResources := make([]Resource, 0)
	applyResources := make([]Resource, 0, len(resources))
	for _, resource := range resources {
		// A keyed map has no representation fields to remove or defer.
		if resource.Key != "" {
			applyResources = append(applyResources, resource)
			continue
		}
		raw := resource.Data
		// The deferred fields come from the registry of pkg/kcapi (ADR 0005).
		deferred := s.Spec().DeferredFields(resource.Type)
		resource.Data = s.sanitizeResourceData(resource.Type, raw, deferred...)
		if s.Spec().IsRelationshipView(resource.Type) {
			readOnlyResources = append(readOnlyResources, resource)
			continue
		}
		// sanitizeResourceData drops the deferred realm fields, so read them from
		// the unsanitized data and give the final pass a copy that has them.
		if resource.Type == rootType && !options.Delete && !resource.Delete && hasDeferredConfig(raw, deferred) {
			final := resource
			final.Data = maps.Clone(resource.Data)
			for key, value := range raw {
				if hasDeferredConfig(map[string]interface{}{key: value}, deferred) {
					final.Data[key] = sanitizeValue(value)
				}
			}
			realmFinalization = append(realmFinalization, final)
			finalized[len(applyResources)] = final
		}
		applyResources = append(applyResources, resource)
	}
	resources = applyResources
	// A delete is validated on the DELETE path of its parent type. The rest
	// goes through the write validation of the spec.
	validationResources := make([]Resource, 0, len(resources))
	var validationErrors []error
	for i, r := range resources {
		if options.Delete || r.Delete {
			if err := s.validateDelete(r); err != nil {
				validationErrors = append(validationErrors, fmt.Errorf("resources[%d]: %w", i, err))
			}
			continue
		}
		if final, ok := finalized[i]; ok {
			// Realm POST accepts a binary body. Only PUT describes the deferred settings.
			update := s.Spec().RootResource(final.Realm)
			for _, field := range s.Spec().DeferredFields(final.Type) {
				if value, present := final.Data[field]; present {
					update.Data[field] = value
				}
			}
			if err := s.Spec().ValidateResource(s.Spec().StripVolatileFields(update), http.MethodPut); err != nil {
				validationErrors = append(validationErrors, fmt.Errorf("resources[%d]: %w", i, err))
			}
			r = final
		}
		validationResources = append(validationResources, s.Spec().StripVolatileFields(r))
	}
	// Validation fills in the method, kind and path parameters in place.
	relationships = slices.Clone(relationships)
	if err := s.Spec().ValidateManifest(validationResources, relationships, false); err != nil {
		validationErrors = append(validationErrors, err)
	}
	if err := errors.Join(validationErrors...); err != nil {
		return ApplyReport{}, err
	}
	contracts, _ := s.Spec().ResourceContracts()
	specGraph, _ := s.Spec().BuildDependencyGraph()
	priorityMap, err := priorityMapWithInlineReferences(resources, specGraph, s.fieldReferences()...)
	if err != nil {
		return ApplyReport{}, fmt.Errorf("compute apply order: %w", err)
	}
	sorted := orderParentsFirst(s.Spec(), SortResources(resources, priorityMap), s.sameTypeParentValues)
	if options.Delete {
		// A delete run goes the other way: children before parents, the realm last.
		slices.Reverse(sorted)
	}
	report := ApplyReport{
		Results: make([]ApplyResult, 0, len(sorted)+len(relationships)+len(realmFinalization)),
	}
	for _, r := range readOnlyResources {
		report.Results = append(report.Results, ApplyResult{
			Resource: r.Type,
			Realm:    r.Realm,
			Name:     s.resourceDisplayName(r),
			Action:   "skipped",
			Status:   http.StatusOK,
		})
	}
	resourceIndex := buildResourceIdentityIndex(s.Spec(), sorted)
	resourceIndex.linked = s.linkedItems()
	realmType := s.realmType()

	var gone map[string]bool
	var blockedDeletes map[int]bool
	if options.Delete {
		gone = s.deletedKeys(sorted, resourceIndex)
		if !options.DryRun {
			// The run deletes children first, but a child is found through its
			// parent: find each object on the server now, parents first.
			blockedDeletes = make(map[int]bool)
			failed := make(map[string]bool)
			for i, resource := range slices.Backward(sorted) {
				if resource.Type == realmType || gone[resourceIndex.cacheKey(realmType, resource.Realm, "")] {
					continue
				}
				result := s.locateForDelete(ctx, resource, resourceIndex, failed)
				if result.Action == "" {
					continue
				}
				blockedDeletes[i] = true
				report.Results = append(report.Results, result)
				if err := accumulateApplyResult(ctx, &report, result, options, "delete lookup failed"); err != nil {
					return report, err
				}
				for _, key := range []string{stringID(resource.Data, "id"), s.Spec().IdentifierOf(resource), s.Spec().NameOf(resource)} {
					if key != "" {
						failed[resourceIndex.cacheKey(resource.Type, resource.Realm, key)] = true
					}
				}
			}
		}
		// A delete run adds no relationship. It deletes the relationships whose
		// objects stay, before the objects of the manifest go.
		relationshipResults := s.deleteRelationships(ctx, relationships, gone, resourceIndex, options)
		report.Results = append(report.Results, relationshipResults...)
		for _, result := range relationshipResults {
			if err := accumulateApplyResult(ctx, &report, result, options, "relationship delete failed"); err != nil {
				return report, err
			}
		}
		relationships = nil
	}

	for i, resource := range sorted {
		if blockedDeletes[i] {
			continue
		}
		if resource.Type != realmType && gone[resourceIndex.cacheKey(realmType, resource.Realm, "")] {
			// The delete of the realm removes the object. Keycloak refuses the
			// delete of some objects that it makes with each realm.
			report.Results = append(report.Results, ApplyResult{Resource: resource.Type, Realm: resource.Realm, Name: s.resourceDisplayName(resource), Action: "skipped", Status: http.StatusOK})
			continue
		}
		if options.Delete && isIgnoredActualResource(s.Spec(), resource) {
			// Keycloak makes the object with each realm and refuses the delete of some of them.
			report.Results = append(report.Results, ApplyResult{Resource: resource.Type, Realm: resource.Realm, Name: s.resourceDisplayName(resource), Action: "skipped", Status: http.StatusOK, Warning: "built-in object: a delete run does not delete it"})
			continue
		}
		result := s.applyResource(ctx, resource, contracts, resourceIndex, options)
		report.Results = append(report.Results, result)
		report.Results = append(report.Results, resourceIndex.drainWarnings()...)
		resourceIndex.seed(resource, result)
		if err := accumulateApplyResult(ctx, &report, result, options, "upload failed"); err != nil {
			return report, err
		}
		if resource.Type == rootType && result.Action == "failed" {
			realmFinalization = slices.DeleteFunc(realmFinalization, func(r Resource) bool {
				return r.Realm == resource.Realm
			})
		}
	}

	// Realm config references resources (authentication flows, default role)
	// that are only created during the main apply loop. Re-apply realm resources
	// last so their full config (flows, defaultRole, etc.) can be resolved.
	realmResults := s.applyRealmsLast(ctx, realmFinalization, contracts, resourceIndex, options)
	report.Results = append(report.Results, realmResults...)
	report.Results = append(report.Results, resourceIndex.drainWarnings()...)
	for _, result := range realmResults {
		if err := accumulateApplyResult(ctx, &report, result, options, "realm finalization failed"); err != nil {
			return report, err
		}
	}

	if len(relationships) == 0 {
		return report, nil
	}

	if !options.DryRun || options.Reconcile {
		s.resolveRelationshipReferences(ctx, relationships, resourceIndex)
		report.Results = append(report.Results, resourceIndex.drainWarnings()...)
	}

	if options.Reconcile {
		actual, failedParents, fetchFailures := s.fetchReconcileRelationships(ctx, relationships, resourceIndex)
		for _, failure := range fetchFailures {
			report.Results = append(report.Results, failure)
			if err := accumulateApplyResult(ctx, &report, failure, options, "fetch relationships for reconciliation"); err != nil {
				return report, err
			}
		}
		if err := ctx.Err(); err != nil {
			return report, fmt.Errorf("fetch relationships for reconciliation: %w", err)
		}

		// A failed read is not an empty collection, even with ContinueOnError.
		relationships = slices.DeleteFunc(relationships, func(rel RelationshipOperation) bool {
			return failedParents[relationshipParentKey(s.Spec(), rel)]
		})
		toAdd, toRemove := reconcileRelationshipSets(s.Spec(), relationships, actual)
		// Never remove existing access when its replacement failed.
		for i, result := range s.applyRelationships(ctx, toAdd, options, resourceIndex) {
			report.Results = append(report.Results, result)
			if err := accumulateApplyResult(ctx, &report, result, options, "relationship upload failed"); err != nil {
				return report, err
			}
			if result.Action == "failed" {
				failedParents[relationshipParentKey(s.Spec(), toAdd[i])] = true
			}
		}
		relationships = slices.DeleteFunc(toRemove, func(rel RelationshipOperation) bool {
			return failedParents[relationshipParentKey(s.Spec(), rel)]
		})
	}

	relationshipResults := s.applyRelationships(ctx, relationships, options, resourceIndex)
	report.Results = append(report.Results, relationshipResults...)

	for _, result := range relationshipResults {
		if err := accumulateApplyResult(ctx, &report, result, options, "relationship upload failed"); err != nil {
			return report, err
		}
	}

	return report, nil
}

// locateForDelete finds the object on the server before a delete run and
// writes the id of the server in its data and in idMap. A child that the run
// deletes before its parent then names the parent that the server has, not
// the id of the manifest. A nonzero result ends processing for this object.
func (s *service) locateForDelete(ctx context.Context, resource Resource, index resourceIdentityIndex, failed map[string]bool) ApplyResult {
	if len(failed) != 0 {
		for _, value := range s.parentValues(resource) {
			if failed[index.cacheKey(resource.ParentType, resource.Realm, value)] {
				return s.newResourceResult(resource, "skipped", http.StatusOK, nil, "")
			}
		}
		for _, value := range s.sameTypeParentValues(resource) {
			if failed[index.cacheKey(resource.Type, resource.Realm, value)] {
				return s.newResourceResult(resource, "skipped", http.StatusOK, nil, "")
			}
		}
	}
	resource.Delete = true
	if err := s.resolveParentReferences(ctx, &resource, index); err != nil {
		return s.lookupErrorResult(resource, err)
	}
	kept := len(*index.warnings)
	s.resolveFieldReferences(ctx, &resource, index)
	*index.warnings = (*index.warnings)[:kept]
	if _, _, err := s.locateExistingResource(ctx, &resource, index); err != nil {
		return s.lookupErrorResult(resource, err)
	}
	return ApplyResult{}
}

// accumulateApplyResult counts a failed result and returns the error that ends
// the run. An explicit cancellation ends the run even with ContinueOnError.
func accumulateApplyResult(ctx context.Context, report *ApplyReport, result ApplyResult, options ApplyOptions, prefix string) error {
	failed := result.Action == "failed" || result.Status >= 400
	if failed {
		report.Failed++
	}
	if err := ctx.Err(); errors.Is(err, context.Canceled) {
		return fmt.Errorf("%s: %w", prefix, err)
	}
	if !failed {
		return nil
	}
	if !options.ContinueOnError {
		if result.typedErr != nil {
			return fmt.Errorf("%s: %w", prefix, result.typedErr)
		}
		return fmt.Errorf("%s: %s", prefix, result.Error)
	}
	return nil
}

func hasDeferredConfig(data map[string]interface{}, deferred []string) bool {
	for key, value := range data {
		if !slices.Contains(deferred, key) {
			continue
		}
		if value == nil {
			continue
		}
		if s, ok := value.(string); ok && s == "" {
			continue
		}
		if m, ok := value.(map[string]interface{}); ok && len(m) == 0 {
			continue
		}
		return true
	}
	return false
}

func (s *service) applyRealmsLast(ctx context.Context, resources []Resource, contracts map[string]kcapi.ResourceContract, index resourceIdentityIndex, options ApplyOptions) []ApplyResult {
	var results []ApplyResult
	for _, resource := range resources {
		if resource.Type != s.Spec().RootType() {
			continue
		}
		// A deferred object has its own ID. Scalar fields hold names.
		deferred := s.Spec().DeferredFields(resource.Type)
		for _, rule := range s.Spec().Registry().FieldRules() {
			if rule.Role != kcapi.FieldRuleDeferred || rule.Type != resource.Type || !slices.Contains(deferred, rule.Field) {
				continue
			}
			if item, ok := resource.Data[rule.Field].(map[string]interface{}); ok {
				index.remapItem(item, rule.Target, resource.Realm)
			}
		}
		result := s.applyResource(ctx, resource, contracts, index, options)
		results = append(results, result)
		if result.Action == "failed" && !options.ContinueOnError {
			break
		}
	}
	return results
}

type scopedID struct {
	resourceType, realm, id string
}

type collectionResult struct {
	items []Resource
	err   error
}

type membership struct {
	items []RelationshipOperation
	err   error
}

type relationshipName struct {
	inManifest, onServer int
	sourceID, serverID   string
}

type resourceIdentityIndex struct {
	// spec gives the identifier and the name of a resource.
	spec          *kcapi.Spec
	byTypeRealm   map[string]map[string][]Resource
	idMap         map[scopedID]string
	linked        map[string]fieldReference
	resolvedCache map[string]string
	// A failed parent read blocks every child delete that needs that parent.
	parentErrors map[string]error
	// siblings holds the server collections that one apply has read, by path.
	siblings map[string][]Resource
	// collections holds the top-level collections that one apply has read to
	// resolve names, by type and realm.
	collections map[string]collectionResult
	// Build name counts when relationships need them, after object IDs have changed.
	relationshipNames map[[2]string]map[string]relationshipName
	// Reconciliation and the subsequent additions use the same membership read.
	memberships map[string]membership
	// matched holds the ids of the server objects that this apply has found
	// for a manifest object. A lookup by name does not select them again.
	matched map[string]bool
	// ambiguous holds the relationships ("METHOD path") that name more than
	// one object, with the text of the failure.
	ambiguous map[string]string
	// warnings collects the warning results until Apply moves them to the report.
	warnings *[]ApplyResult
}

func (i resourceIdentityIndex) warn(resourceType, realm, name, text string) {
	if i.warnings == nil {
		return
	}
	log.Logger.Warn().Str("pkg", "admin").Str("type", resourceType).Str("name", name).Msg(text)
	*i.warnings = append(*i.warnings, ApplyResult{Resource: resourceType, Realm: realm, Name: name, Action: "warning", Status: http.StatusOK, Warning: text})
}

func (i resourceIdentityIndex) drainWarnings() []ApplyResult {
	if i.warnings == nil {
		return nil
	}
	drained := *i.warnings
	*i.warnings = nil
	return drained
}

// seed records the server id of an applied top-level resource under its name,
// so a later reference by name needs no request.
func (i resourceIdentityIndex) seed(resource Resource, result ApplyResult) {
	if resource.Key != "" || resource.ParentType != "" || resource.Delete || (result.Action != "created" && result.Action != "updated" && result.Action != "unchanged") {
		return
	}
	id := result.CreatedID
	if result.Action != "created" {
		id = stringID(resource.Data, "id")
	}
	if !looksLikeUUID(id) {
		return
	}
	for _, key := range []string{i.spec.NameOf(resource), i.spec.IdentifierOf(resource)} {
		if key != "" {
			i.resolvedCache[i.cacheKey(resource.Type, resource.Realm, key)] = id
		}
	}
}

func buildResourceIdentityIndex(spec *kcapi.Spec, resources []Resource) resourceIdentityIndex {
	index := resourceIdentityIndex{
		spec:              spec,
		byTypeRealm:       make(map[string]map[string][]Resource),
		idMap:             make(map[scopedID]string),
		resolvedCache:     make(map[string]string),
		parentErrors:      make(map[string]error),
		siblings:          make(map[string][]Resource),
		collections:       make(map[string]collectionResult),
		relationshipNames: make(map[[2]string]map[string]relationshipName),
		memberships:       make(map[string]membership),
		matched:           make(map[string]bool),
		ambiguous:         make(map[string]string),
		warnings:          new([]ApplyResult),
	}
	for _, r := range resources {
		byRealm, ok := index.byTypeRealm[r.Type]
		if !ok {
			byRealm = make(map[string][]Resource)
			index.byTypeRealm[r.Type] = byRealm
		}
		byRealm[r.Realm] = append(byRealm[r.Realm], r)
	}
	return index
}

// lookup returns the manifest object of the type that the identifier or the
// name addresses in the realm. An object below a parent of an other type is
// not a candidate: its name is unique only below that parent (a client role
// "admin" is not the realm role "admin").
func (i resourceIdentityIndex) lookup(parentType, realm, identifier string) Resource {
	byRealm, ok := i.byTypeRealm[parentType]
	if !ok {
		return Resource{}
	}
	for _, r := range byRealm[realm] {
		if (r.ParentType == "" || r.ParentType == r.Type) && (i.spec.IdentifierOf(r) == identifier || i.spec.NameOf(r) == identifier) {
			return r
		}
	}
	return Resource{}
}

func (i resourceIdentityIndex) cacheKey(parentType, realm, identifier string) string {
	return strings.Join([]string{parentType, realm, identifier}, "|")
}

// realmType returns the resource type of the realm parameter of the spec.
func (s *service) realmType() string {
	placeholderTypes, _ := s.Spec().PlaceholderToResourceType()
	return placeholderTypes[s.Spec().RealmParam()]
}

// deletedKeys returns the objects that a delete run removes, by type, realm
// and each key that can name the object (id, identifier, name). A realm has
// the key "" in its own name. A name is unique only below one parent: the name
// keys of a nested object have its parent (a client role "admin" is not the
// realm role "admin").
func (s *service) deletedKeys(deleted []Resource, index resourceIdentityIndex) map[string]bool {
	gone := make(map[string]bool)
	for _, resource := range deleted {
		if isIgnoredActualResource(s.Spec(), resource) {
			continue
		}
		realm := resource.Realm
		if resource.Type == s.realmType() {
			realm = s.Spec().NameOf(resource)
			gone[index.cacheKey(resource.Type, realm, "")] = true
		}
		id := stringID(resource.Data, "id")
		parent := ""
		if resource.ParentType != "" {
			parent = resource.ParentType + "/" + strings.Join(s.parentValues(resource), "/") + "/"
		}
		for _, key := range []string{id, s.Spec().IdentifierOf(resource), s.Spec().NameOf(resource)} {
			if key != "" && key != id {
				key = parent + key
			}
			if key != "" {
				gone[index.cacheKey(resource.Type, realm, key)] = true
			}
		}
	}
	return gone
}

// deleteRelationships is the relationship part of a delete run. A relationship
// of an object that the run deletes (its realm, or an object in its path) is
// skipped: it goes with that object. Each other relationship is deleted.
func (s *service) deleteRelationships(ctx context.Context, relationships []RelationshipOperation, gone map[string]bool, index resourceIdentityIndex, options ApplyOptions) []ApplyResult {
	realmParam := s.Spec().RealmParam()
	placeholderTypes, _ := s.Spec().PlaceholderToResourceType()

	var results []ApplyResult
	var remaining []RelationshipOperation
	for _, rel := range relationships {
		realm := rel.PathParams[realmParam]
		withParent := gone[index.cacheKey(s.realmType(), realm, "")]
		// A name of a nested object is unique only below its parent: its key has
		// the parameters before it in the path, as in deletedKeys. The object is
		// nested when the spec creates it in the collection before the parameter
		// (…/clients/{client-uuid}/roles); a member of a path is not (…/users/{user-id}/groups).
		// shortcut: the parent values are in path order, deletedKeys sorts them by field name; they differ only for an object below two parents.
		parentType, parentValues := "", ""
		segments := strings.Split(rel.Template, "/")
		for i, segment := range segments {
			param := strings.TrimSuffix(strings.TrimPrefix(segment, "{"), "}")
			value, isParam := rel.PathParams[param]
			if !isParam || param == segment || param == realmParam {
				continue
			}
			resourceType := cmp.Or(s.Spec().RelationshipParamTypes(rel.Kind)[param], placeholderTypes[param])
			key := value
			_, createErr := s.Spec().OperationContract(s.Spec().RealmCollectionPath()+"/"+strings.Join(segments[:i], "/"), http.MethodPost)
			if parentType != "" && createErr == nil && !looksLikeUUID(value) {
				key = parentType + "/" + parentValues + value
			}
			withParent = withParent || gone[index.cacheKey(resourceType, realm, key)]
			parentType, parentValues = resourceType, parentValues+value+"/"
		}
		if withParent {
			results = append(results, ApplyResult{Resource: "relationship", Realm: realm, Name: fmt.Sprintf("%s %s", http.MethodDelete, rel.Path), Action: "skipped", Status: http.StatusOK})
			continue
		}
		remaining = append(remaining, rel)
	}
	if len(remaining) == 0 {
		return results
	}

	if !options.DryRun {
		kept := len(*index.warnings)
		s.resolveRelationshipReferences(ctx, remaining, index)
		// A name that is gone is not a problem for a delete: the server answers 404.
		*index.warnings = (*index.warnings)[:kept]
	}
	deletes := make([]RelationshipOperation, 0, len(remaining))
	for _, rel := range remaining {
		if !rel.Delete && !strings.EqualFold(rel.Method, http.MethodDelete) {
			deleteOp, ok := buildRelationshipDeleteOperation(s.Spec(), rel)
			if !ok {
				results = append(results, ApplyResult{Resource: "relationship", Realm: rel.PathParams[realmParam], Name: fmt.Sprintf("%s %s", http.MethodDelete, rel.Path), Action: "not-supported", Status: http.StatusOK})
				continue
			}
			deleteOp.Kind = rel.Kind
			rel = deleteOp
		}
		deletes = append(deletes, rel)
	}
	return append(results, s.applyRelationships(ctx, deletes, options, index)...)
}

// existingRelationships returns a function that reports whether the server
// already has the relationship. Cache failures as well as members for each
// parent and kind. A conflict requires a fresh read.
func (s *service) existingRelationships(ctx context.Context, read map[string]membership) func(rel RelationshipOperation, refresh bool) (bool, error) {
	patterns, err := s.Spec().DiscoverRelationshipPatterns()
	return func(rel RelationshipOperation, refresh bool) (bool, error) {
		if err != nil {
			return false, err
		}
		for _, pattern := range patterns {
			if pattern.Kind != rel.Kind || pattern.RelationshipTemplate != rel.Template {
				continue
			}
			key := rel.Kind + "|" + kcapi.RenderPath(pattern.Path, rel.PathParams)
			actual, ok := read[key]
			if !ok || refresh {
				actual.items, _, actual.err = s.fetchRelationshipsForPatternInstance(ctx, rel.PathParams[s.Spec().RealmParam()], pattern, rel.PathParams)
				read[key] = actual
			}
			if actual.err != nil && !isNotFound(actual.err) {
				return false, actual.err
			}
			for _, candidate := range actual.items {
				if candidate.Path != rel.Path {
					continue
				}
				candidate.Kind = rel.Kind
				if !pattern.BulkPayload {
					if relationshipKey(candidate, identityFromPath(s.Spec(), candidate)) == relationshipKey(rel, identityFromPath(s.Spec(), rel)) {
						return true, nil
					}
					continue
				}
				var items []interface{}
				if json.Unmarshal(rel.Data, &items) == nil && bulkItemsNotDesired(rel.Data, []json.RawMessage{candidate.Data}) == nil {
					return true, nil
				}
			}
		}
		return false, nil
	}
}

func (s *service) applyRelationships(ctx context.Context, relationships []RelationshipOperation, options ApplyOptions, index resourceIdentityIndex) []ApplyResult {
	results := make([]ApplyResult, 0, len(relationships))
	exists := s.existingRelationships(ctx, index.memberships)
	for _, rel := range relationships {
		result := ApplyResult{
			Resource: "relationship",
			Realm:    rel.PathParams[s.Spec().RealmParam()],
			Name:     fmt.Sprintf("%s %s", strings.ToUpper(rel.Method), rel.Path),
		}

		if text := index.ambiguous[result.Name]; text != "" {
			result.Action = "failed"
			result.Status = http.StatusConflict
			result.Error = text
			results = append(results, result)
			if !options.ContinueOnError {
				break
			}
			continue
		}
		if options.DryRun {
			result.Action = "dry-run"
			result.Status = http.StatusOK
			results = append(results, result)
			continue
		}
		deleting := rel.Delete || strings.EqualFold(rel.Method, http.MethodDelete)
		var present bool
		var lookupErr error
		if !deleting {
			present, lookupErr = exists(rel, false)
		}
		var status int
		var err error
		if lookupErr == nil && !present {
			status, err = s.specClient.ExecuteRelationship(ctx, rel)
			if !deleting && status == http.StatusConflict {
				present, lookupErr = exists(rel, true)
			}
		}

		switch {
		case lookupErr != nil:
			result = s.lookupErrorResult(Resource{Type: result.Resource, Realm: result.Realm, Key: result.Name}, lookupErr)
		case present:
			result.Action = "unchanged"
			result.Status = http.StatusOK
		case err == nil && deleting:
			result.Action = "deleted"
			result.Status = status
		case deleting && status == http.StatusNotFound:
			result.Action = "not-found"
			result.Status = http.StatusOK
		case err == nil:
			result.Action = "applied"
			result.Status = status
		default:
			if status == 0 {
				status = http.StatusInternalServerError
			}
			classified := classifyError(err, status, "apply", "relationship")
			result.Action = "failed"
			result.Status = status
			result.Error = classified.Error()
			if ae, ok := classified.(*kcapi.Error); ok {
				result.typedErr = ae
			}
		}

		results = append(results, result)
		if result.Action == "failed" && !options.ContinueOnError {
			break
		}
	}

	return results
}

func (s *service) resourceName(resource Resource) string {
	if identity, ok := s.resourceIdentity(resource.Type); ok {
		if name := kcapi.NameOf(resource, identity); name != "" {
			return name
		}
	}
	return s.Spec().NameOf(resource)
}

func (s *service) resourceDisplayName(resource Resource) string {
	if resource.Key != "" {
		return resource.Key
	}
	if identity, ok := s.resourceIdentity(resource.Type); ok {
		if name := kcapi.DisplayNameOf(resource, identity); name != "" {
			return name
		}
	}
	return s.Spec().DisplayNameOf(resource)
}

func (s *service) applyResource(ctx context.Context, resource Resource, contracts map[string]kcapi.ResourceContract, index resourceIdentityIndex, options ApplyOptions) ApplyResult {
	resource.Delete = options.Delete || resource.Delete
	if resource.Key == "" {
		if err := s.resolveParentReferences(ctx, &resource, index); err != nil && !options.DryRun {
			return s.lookupErrorResult(resource, err)
		}
	}
	if resource.Key == "" && !options.DryRun {
		kept := len(*index.warnings)
		s.resolveFieldReferences(ctx, &resource, index)
		if resource.Delete {
			// A delete needs the resolved parent to find the object, but a
			// reference that is gone is not a problem for it.
			*index.warnings = (*index.warnings)[:kept]
		}
	}

	result := ApplyResult{
		Resource: resource.Type,
		Realm:    resource.Realm,
		Name:     s.resourceDisplayName(resource),
	}

	// An object that the server makes by itself and that a create rejects
	// (the registry of pkg/kcapi gives them): it stays as the server made it.
	if s.Spec().DoNotCreate(resource) {
		result.Action = "skipped"
		result.Status = http.StatusOK
		return result
	}

	if options.DryRun {
		result.Action = "dry-run"
		result.Status = http.StatusOK
		return result
	}

	resolver := s.Spec().Resolver()
	// Manifest validation already checked the POST for a selected route.
	hasPost := resource.Key != "" || resource.Collection != "" || operationExists(resolver, resource, http.MethodPost, kcapi.OperationAny)
	if !resource.Delete && !hasPost && !operationExists(resolver, resource, http.MethodPut, kcapi.OperationAny) {
		// A read-only view: the spec has no operation that writes it.
		result.Action = "skipped"
		result.Status = http.StatusOK
		result.Warning = "read-only type: the spec has no create and no update operation"
		return result
	}
	if !resource.Delete && resource.Key == "" {
		method := http.MethodPut
		if !operationExists(resolver, resource, http.MethodPut, kcapi.OperationAny) {
			method = http.MethodPost
		}
		_, _, dropped := s.writeFields(resource, method)
		userFields := s.Spec().StripVolatileFields(resource).Data
		for _, field := range dropped {
			// A server-managed field (the id of a raw export) is not a mistake.
			if _, written := userFields[field]; written {
				index.warn(resource.Type, resource.Realm, result.Name, fmt.Sprintf("field %q is not in the request schema of %s: it is not sent", field, resource.Type))
			}
		}
	}

	// Lookups can copy masked values into the data. Record user fields first.
	var originalID string
	var writeOnly []string
	if resource.Key == "" {
		originalID = stringID(resource.Data, "id")
		writeOnly = s.carriedWriteOnlyFields(resource)
	}

	var existing Resource
	var resourceExists bool
	var lookupErr error
	if owner, link, ok := index.linkedOwner(resource); ok {
		existing, resourceExists, lookupErr = s.locateLinkedItem(ctx, &resource, owner, link, index, contracts[resource.Type])
	} else {
		existing, resourceExists, lookupErr = s.locateExistingResource(ctx, &resource, index)
	}
	if lookupErr != nil {
		return s.lookupErrorResult(resource, lookupErr)
	}

	hasDelete := operationExists(resolver, resource, http.MethodDelete, kcapi.OperationSingle)

	if resource.Delete {
		return s.applyDelete(ctx, resource, hasDelete, resourceExists)
	}

	if !resourceExists && hasPost {
		created, found, ok := s.tryCreate(ctx, resource, originalID, index)
		if ok {
			return created
		}
		// The create had a conflict: the object is there, found by its name.
		existing, resourceExists = found, true
	}

	if resourceExists && s.alreadySatisfied(resource, existing) {
		return s.newResourceResult(resource, "unchanged", http.StatusOK, nil, "")
	}
	result = s.applyUpdate(ctx, resource)
	if result.Action != "updated" {
		return result
	}
	var warnings []string
	if len(writeOnly) > 0 {
		warnings = append(warnings, fmt.Sprintf("write-only value sent (%s): the server does not return it, so apply cannot compare it and sends it on each run", strings.Join(writeOnly, ", ")))
	}
	// A zero value of the manifest that the server did not have before the
	// update: when the server still does not have it after the update, it does
	// not store this value. An apply has no memory of an earlier run, so it
	// cannot know this before the write.
	if candidates := s.manifestOnlyZeroFields(resource, existing); resourceExists && len(candidates) > 0 {
		if after, exists, err := s.specClient.FetchResource(ctx, resource); err == nil && exists {
			if unstored := s.manifestOnlyZeroFields(resource, after); len(unstored) > 0 {
				quoted := make([]string, len(unstored))
				for i, field := range unstored {
					quoted[i] = strconv.Quote(field)
				}
				warnings = append(warnings, fmt.Sprintf("the server does not store the zero value of %s: apply cannot compare it and sends it on each run; remove it from the manifest", strings.Join(quoted, ", ")))
			}
		}
	}
	result.Warning = strings.Join(warnings, "; ")
	return result
}

// manifestOnlyZeroFields returns the fields of the update body that have a
// zero value (false, 0, "", "false", "0") and that the server object does not
// have, in sorted order. A key of a nested object has the form field.key.
func (s *service) manifestOnlyZeroFields(resource, server Resource) []string {
	body, _, _ := s.writeFields(resource, http.MethodPut)
	var fields []string
	var walk func(prefix string, want, have map[string]interface{})
	walk = func(prefix string, want, have map[string]interface{}) {
		for key, value := range want {
			serverValue, has := have[key]
			if nested, ok := value.(map[string]interface{}); ok {
				serverNested, _ := serverValue.(map[string]interface{})
				walk(prefix+key+".", nested, serverNested)
			} else if !has && isZeroValue(value) {
				fields = append(fields, prefix+key)
			}
		}
	}
	walk("", body, server.Data)
	slices.Sort(fields)
	return fields
}

// carriedWriteOnlyFields returns the write-only fields of the type that the
// resource carries, in sorted order. A nested key retained by the export
// is user data, even if its name matches a write-only field of the type.
func (s *service) carriedWriteOnlyFields(resource Resource) []string {
	fields, _ := s.Spec().WriteOnlyFields(resource.Type)
	if len(fields) == 0 {
		return nil
	}
	var carried []string
	var walk func(data, exported map[string]interface{}, root bool)
	walk = func(data, exported map[string]interface{}, root bool) {
		for key, value := range data {
			visible, kept := exported[key]
			if (root || !kept) && slices.Contains(fields, key) && !slices.Contains(carried, key) {
				carried = append(carried, key)
			}
			if nested, ok := value.(map[string]interface{}); ok {
				exportedNested, _ := visible.(map[string]interface{})
				walk(nested, exportedNested, false)
			}
		}
	}
	walk(resource.Data, s.Spec().StripVolatileFields(resource).Data, true)
	slices.Sort(carried)
	return carried
}

// alreadySatisfied reports whether the server object has each value that an
// update of the resource would send. The two sides have no server-managed
// field. A list is compared in its order: an update writes the order. Only
// the lists of a field that the registry names as a set (at each depth of the
// field) are compared in any order.
func (s *service) alreadySatisfied(resource, existing Resource) bool {
	if resource.Key != "" {
		return reflect.DeepEqual(resource.Data, existing.Data)
	}
	if existing.Data == nil {
		return false
	}
	body, _, _ := s.writeFields(resource, http.MethodPut)
	have := s.Spec().WithoutVolatileFieldsFor(resource.Type, existing.Data)
	want := s.Spec().WithoutVolatileFieldsFor(resource.Type, body)
	unordered := s.Spec().UnorderedFields(resource.Type)
	merged := s.Spec().MergedFields(resource.Type)
	serverDefaults := s.Spec().ServerDefaultKeys(resource.Type)
	for key, value := range want {
		// A field that the manifest does not have keeps its value in an update.
		server := have[key]
		// The server merges an update into a map that the registry names as
		// merged: a key that only the server has keeps its value too. An empty
		// map in the manifest is not a part of the map: it asks to clear it.
		if wantMap, isMap := value.(map[string]interface{}); isMap && len(wantMap) > 0 && slices.Contains(merged, key) {
			if haveMap, ok := server.(map[string]interface{}); ok {
				kept := make(map[string]interface{}, len(wantMap))
				for name := range wantMap {
					if serverValue, has := haveMap[name]; has {
						kept[name] = serverValue
					}
				}
				server = kept
			}
		}
		if !sameValue(value, server, slices.Contains(unordered, key), serverDefaults[key]) {
			log.Logger.Debug().Str("pkg", "admin").Str("type", resource.Type).Str("name", s.resourceName(resource)).Str("field", key).Msg("update: the field differs from the server")
			return false
		}
	}
	return true
}

// sameSet reports whether two lists of the same length have the same items in any order.
func sameSet(wantList, haveList []interface{}, serverDefaults []string) bool {
	paired := make([]bool, len(haveList))
	for _, item := range wantList {
		match := -1
		for i := range haveList {
			if !paired[i] && sameValue(item, haveList[i], true, serverDefaults) {
				match = i
				break
			}
		}
		if match < 0 {
			return false
		}
		paired[match] = true
	}
	return true
}

// sameValue reports whether an update with the value want changes nothing in
// have. An update replaces a nested object or a list as a whole, so these must
// be equal; a null and an empty collection are the same as an absent value.
// A value that only one side has is a difference. The one exception comes
// from the registry: serverDefaults has the keys that the server adds by
// itself with a default (verified of an organization domain); such a key
// that only the server has, with the zero value (false, 0, "", "false",
// "0"), is no difference. With unordered, each list in the value is a set:
// the order of its items is not a difference.
func sameValue(want, have interface{}, unordered bool, serverDefaults []string) bool {
	if isBlank(want) || isBlank(have) {
		return isBlank(want) && isBlank(have)
	}
	switch wantTyped := want.(type) {
	case map[string]interface{}:
		haveTyped, ok := have.(map[string]interface{})
		if !ok {
			return false
		}
		for key, value := range wantTyped {
			if !sameValue(value, haveTyped[key], unordered, serverDefaults) {
				return false
			}
		}
		for key, value := range haveTyped {
			if _, ok := wantTyped[key]; ok || isBlank(value) {
				continue
			}
			if !slices.Contains(serverDefaults, key) || !isZeroValue(value) {
				return false
			}
		}
		return true
	case []interface{}:
		haveTyped, ok := have.([]interface{})
		if !ok || len(haveTyped) != len(wantTyped) {
			return false
		}
		if unordered {
			return sameSet(wantTyped, haveTyped, serverDefaults)
		}
		for i := range wantTyped {
			if !sameValue(wantTyped[i], haveTyped[i], false, serverDefaults) {
				return false
			}
		}
		return true
	}
	return sameScalar(want, have)
}

// isZeroValue reports whether value is false, 0, "", or the text "false" or "0".
func isZeroValue(value interface{}) bool {
	return value != nil && !isBlank(value) && (reflect.ValueOf(value).IsZero() || value == "false" || value == "0")
}

// sameScalar compares two values that are not objects or lists. A number is
// compared as a number: a manifest has integers, a server answer has floats.
func sameScalar(left, right interface{}) bool {
	leftNumber, leftOK := numberValue(left)
	rightNumber, rightOK := numberValue(right)
	if leftOK && rightOK {
		return leftNumber == rightNumber
	}
	return fmt.Sprint(left) == fmt.Sprint(right)
}

func numberValue(value interface{}) (float64, bool) {
	switch number := reflect.ValueOf(value); {
	case !number.IsValid():
		return 0, false
	case number.CanInt():
		return float64(number.Int()), true
	case number.CanUint():
		return float64(number.Uint()), true
	case number.CanFloat():
		return number.Float(), true
	}
	return 0, false
}

func (s *service) resolveParentReferences(ctx context.Context, resource *Resource, index resourceIdentityIndex) error {
	if resource == nil || resource.ParentType == "" || len(resource.Data) == 0 {
		return nil
	}
	resolver := s.Spec().Resolver()
	method := http.MethodPost
	if resource.Collection != "" {
		method = http.MethodGet
	}
	contract, err := resolver.ResolveResourceOperation(resource.Type, resource.ParentType, method, kcapi.OperationCollection)
	if err != nil {
		return nil
	}
	for _, parent := range resolver.PathParents(contract.Path) {
		parentType := parent.Type
		if parentType == "" || parent.AddressField != "" || !s.pathParamTakesID(parentType, parent.Placeholder) {
			continue
		}
		field := parent.Field
		if stringID(resource.Data, parent.Placeholder) != "" {
			field = parent.Placeholder
		}
		value := stringID(resource.Data, field)
		if value == "" {
			continue
		}
		resolved, err := s.lookupParentID(ctx, parentType, resource.Realm, value, index)
		if err != nil && resource.Delete {
			return err
		}
		if err != nil {
			resolved, err = s.resolveParentByName(ctx, parentType, resource.Realm, value, index)
			if err != nil {
				continue
			}
		}
		if resolved != "" {
			resource.Data[field] = resolved
		}
	}
	return nil
}

// Optional references can still use names if the ID lookup fails.
func (s *service) resolveParentIdentifier(ctx context.Context, parentType, realm, identifier string, index resourceIdentityIndex) string {
	id, err := s.lookupParentID(ctx, parentType, realm, identifier, index)
	if err != nil {
		id, err = s.resolveParentByName(ctx, parentType, realm, identifier, index)
		if err != nil {
			return ""
		}
	}
	return id
}

func (s *service) lookupParentID(ctx context.Context, parentType, realm, identifier string, index resourceIdentityIndex) (string, error) {
	cacheKey := index.cacheKey(parentType, realm, identifier)
	if err := index.parentErrors[cacheKey]; err != nil {
		return "", err
	}
	if targetID := index.idMap[scopedID{parentType, realm, identifier}]; targetID != "" {
		return targetID, nil
	}
	if resolved, ok := index.resolvedCache[cacheKey]; ok {
		return resolved, nil
	}
	if looksLikeUUID(identifier) {
		parentResource := Resource{Type: parentType, Realm: realm, Data: map[string]interface{}{"id": identifier}}
		get, routeErr := s.Spec().Resolver().ResolveResourceOperation(parentType, "", http.MethodGet, kcapi.OperationSingle)
		if routeErr == nil && !returnsCollection(get) {
			fetched, exists, err := s.lookupItem(ctx, parentResource, get)
			if err != nil && isLookupFailure(err) {
				index.parentErrors[cacheKey] = err
				return "", err
			}
			if id := stringID(fetched.Data, "id"); exists && looksLikeUUID(id) {
				index.resolvedCache[cacheKey] = id
				return id, nil
			}
		}
	}
	return s.resolveParentByName(ctx, parentType, realm, identifier, index)
}

func (s *service) resolveParentByName(ctx context.Context, parentType, realm, identifier string, index resourceIdentityIndex) (string, error) {
	cacheKey := index.cacheKey(parentType, realm, identifier)
	if parent := index.lookup(parentType, realm, identifier); parent.Data != nil {
		if sourceID := stringID(parent.Data, "id"); sourceID != "" {
			if targetID := index.idMap[scopedID{parentType, realm, sourceID}]; targetID != "" {
				index.resolvedCache[cacheKey] = targetID
				return targetID, nil
			}
			if looksLikeUUID(sourceID) {
				index.resolvedCache[cacheKey] = sourceID
				return sourceID, nil
			}
		}
	}
	list := s.readTypeCollection(ctx, parentType, realm, index)
	if list.err != nil && (isLookupFailure(list.err) || operationExists(s.Spec().Resolver(), Resource{Type: parentType}, http.MethodGet, kcapi.OperationCollection)) {
		return "", list.err
	}
	for _, item := range list.items {
		if s.Spec().IdentifierOf(item) != identifier && s.Spec().NameOf(item) != identifier {
			continue
		}
		if id := stringID(item.Data, "id"); looksLikeUUID(id) {
			index.resolvedCache[cacheKey] = id
			return id, nil
		}
	}
	index.resolvedCache[cacheKey] = ""
	return "", nil
}

// The optional ambiguity check uses only names available to this apply.
func (s *service) typeCollection(ctx context.Context, resourceType, realm string, index resourceIdentityIndex) []Resource {
	return s.readTypeCollection(ctx, resourceType, realm, index).items
}

func (s *service) readTypeCollection(ctx context.Context, resourceType, realm string, index resourceIdentityIndex) collectionResult {
	key := index.cacheKey(resourceType, realm, "")
	if cached, ok := index.collections[key]; ok {
		return cached
	}
	fetched, err := s.specClient.FetchResources(ctx, resourceType, map[string]string{s.Spec().RealmParam(): realm})
	if err != nil {
		log.Logger.Debug().Str("pkg", "admin").Msgf("list %s in realm %s failed: %v", resourceType, realm, err)
	}
	result := collectionResult{items: fetched, err: err}
	index.collections[key] = result
	return result
}

// sanitizeResourceData recursively removes nil values and maps that become empty
// after nil-stripping from resource payloads before validation and upload.
// Keycloak frequently returns null for optional fields, but its own Admin API
// rejects those same nulls on create/update. A collection that is explicitly
// empty in the input ({} or []) is preserved and sent, so a caller can clear
// that collection on the target rather than have it silently omitted (ISSUE
// 0011). It also removes the keys that the registry names as not portable
// (their values depend on the settings of the source realm).
func (s *service) sanitizeResourceData(resourceType string, data map[string]interface{}, deferred ...string) map[string]interface{} {
	if data == nil {
		return nil
	}
	notPortable := s.Spec().NotPortableKeys(resourceType)
	// The field that names the realm is data only of the realm itself.
	realmFields, isRoot := s.Spec().RootResource("-").Data, resourceType == s.Spec().RootType()
	cleaned := make(map[string]interface{}, len(data))
	for key, value := range data {
		if nested, ok := value.(map[string]interface{}); ok && len(notPortable[key]) > 0 {
			nested = maps.Clone(nested)
			for _, name := range notPortable[key] {
				delete(nested, name)
			}
			value = nested
		}
		if slices.Contains(deferred, key) {
			continue
		}
		if _, namesRealm := realmFields[key]; namesRealm && !isRoot {
			continue
		}
		sanitized := sanitizeValue(value)
		if isEmptyValue(sanitized) && !isExplicitEmptyCollection(value) {
			continue
		}
		cleaned[key] = sanitized
	}
	return cleaned
}

// sanitizeMap performs generic nil/empty-map removal on any nested map. It is
// used by sanitizeValue so nested structures are cleaned without reapplying
// resource-type-specific rules.
func sanitizeMap(data map[string]interface{}) map[string]interface{} {
	if data == nil {
		return nil
	}
	cleaned := make(map[string]interface{}, len(data))
	for key, value := range data {
		sanitized := sanitizeValue(value)
		if isEmptyValue(sanitized) && !isExplicitEmptyCollection(value) {
			continue
		}
		cleaned[key] = sanitized
	}
	return cleaned
}

func sanitizeValue(value interface{}) interface{} {
	if value == nil {
		return nil
	}
	switch typed := value.(type) {
	case map[string]interface{}:
		return sanitizeMap(typed)
	case []interface{}:
		cleaned := make([]interface{}, 0, len(typed))
		for _, item := range typed {
			sanitized := sanitizeValue(item)
			if sanitized != nil {
				cleaned = append(cleaned, sanitized)
			}
		}
		return cleaned
	default:
		return value
	}
}

func isEmptyValue(value interface{}) bool {
	if value == nil {
		return true
	}
	switch typed := value.(type) {
	case map[string]interface{}:
		return len(typed) == 0
	default:
		return false
	}
}

// isExplicitEmptyCollection reports whether value is already an empty map or
// slice in the input (before any nil-stripping). Such a value expresses intent
// to clear the field on the target and must be preserved and sent, unlike a map
// that only becomes empty because all of its entries were nil (ISSUE 0011).
func isExplicitEmptyCollection(value interface{}) bool {
	switch typed := value.(type) {
	case map[string]interface{}:
		return len(typed) == 0
	case []interface{}:
		return len(typed) == 0
	default:
		return false
	}
}

func operationExists(resolver *kcapi.Resolver, resource Resource, method string, shape kcapi.OperationShape) bool {
	_, err := resolver.ResolveResourceOperation(resource.Type, resource.ParentType, method, shape)
	return err == nil
}

func (s *service) newResourceResult(resource Resource, action string, status int, err error, createdID string) ApplyResult {
	result := ApplyResult{
		Resource:  resource.Type,
		Realm:     resource.Realm,
		Name:      s.resourceDisplayName(resource),
		Action:    action,
		Status:    status,
		CreatedID: createdID,
	}
	if err != nil {
		result.Error = err.Error()
		if ae, ok := err.(*kcapi.Error); ok {
			result.typedErr = ae
		}
	}
	return result
}

func (s *service) lookupErrorResult(resource Resource, err error) ApplyResult {
	// A repeated delete cannot list children after their parent is gone.
	if resource.Delete && resource.ParentType != "" && isNotFound(err) {
		return s.newResourceResult(resource, "not-found", http.StatusOK, nil, "")
	}
	status := http.StatusInternalServerError
	if errors.Is(err, errAmbiguous) {
		status = http.StatusConflict
	}
	var httpErr *kcapi.Error
	if errors.As(err, &httpErr) && httpErr.Status != 0 {
		status = httpErr.Status
	}
	return s.newResourceResult(resource, "failed", status, classifyError(err, status, "lookup", resource.Type), "")
}

func (s *service) applyDelete(ctx context.Context, resource Resource, hasDelete, resourceExists bool) ApplyResult {
	if !hasDelete {
		return s.newResourceResult(resource, "not-supported", http.StatusOK, nil, "")
	}
	if !resourceExists && (resource.Key != "" || stringID(resource.Data, "id") == "") {
		return s.newResourceResult(resource, "not-found", http.StatusOK, nil, "")
	}

	status, err := s.specClient.DeleteResource(ctx, resource)
	if err == nil {
		return s.newResourceResult(resource, "deleted", status, nil, "")
	}
	if status == http.StatusNotFound {
		return s.newResourceResult(resource, "not-found", http.StatusOK, nil, "")
	}
	return s.newResourceResult(resource, "failed", status, classifyError(err, status, "delete", resource.Type), "")
}

// classifyError stamps the operation context ("<operation> <resource>") onto a
// failed call. Kind classification lives in kcapi (classifyError/kindFromStatus
// are unexported there): failures from the runtime client arrive as
// *kcapi.Error already classified, so their kind, status and body are carried
// over as-is; anything else did not reach the wire — the runtime client
// returns a zero status for those — and is a network/transport failure.
func classifyError(err error, statusCode int, operation, resource string) error {
	if err == nil {
		return nil
	}
	op := operation
	if resource != "" {
		if op != "" {
			op += " " + resource
		} else {
			op = resource
		}
	}
	var httpErr *kcapi.Error
	if errors.As(err, &httpErr) {
		return &kcapi.Error{
			Kind:   httpErr.Kind,
			Op:     op,
			Status: httpErr.Status,
			Body:   httpErr.Body,
			Err:    err,
		}
	}
	return &kcapi.Error{
		Kind:   kcapi.KindNetwork,
		Op:     op,
		Status: statusCode,
		Err:    err,
	}
}

// tryCreate creates the resource. The last value is false when the create had
// a conflict and the object was found on the server: the caller updates it.
func (s *service) tryCreate(ctx context.Context, resource Resource, originalID string, index resourceIdentityIndex) (ApplyResult, Resource, bool) {
	status, createdID, err := s.createResource(ctx, resource)
	if err == nil && status < 300 {
		// The collection that this apply has read is now out of date: add the
		// new object when its id is known, or read the collection again.
		if path, params, ok := s.siblingsPath(resource); ok {
			key := kcapi.RenderPath(path, params)
			if cached, read := index.siblings[key]; read && looksLikeUUID(createdID) {
				added := resource
				added.Data = maps.Clone(resource.Data)
				added.Data["id"] = createdID
				index.siblings[key] = append(cached, added)
			} else {
				delete(index.siblings, key)
			}
		}
		delete(index.collections, index.cacheKey(resource.Type, resource.Realm, ""))
		serverID := createdID
		if originalID != "" {
			if resolved := s.resolveCreatedID(ctx, resource, createdID, index); resolved != "" {
				serverID = resolved
				index.mapID(resource, originalID, resolved)
			}
		}
		return s.newResourceResult(resource, "created", status, nil, serverID), Resource{}, true
	}
	if status == http.StatusConflict {
		log.Logger.Debug().Str("pkg", "admin").Str("type", resource.Type).Str("name", s.resourceName(resource)).Int("status", status).Msg("create conflict; falling back to update")
		if resource.Collection != "" {
			found, exists, lookupErr := s.locateRoutedResource(ctx, &resource, index)
			if lookupErr != nil {
				return s.lookupErrorResult(resource, lookupErr), Resource{}, true
			}
			if exists {
				return ApplyResult{}, found, false
			}
		} else if found, resolveErr := s.resolveExistingResource(ctx, &resource, index, false, true); resolveErr == nil {
			return ApplyResult{}, found, false
		} else if errors.Is(resolveErr, errLookupFailed) {
			return s.lookupErrorResult(resource, resolveErr), Resource{}, true
		}
	}
	if err != nil {
		return s.newResourceResult(resource, "failed", status, classifyError(err, status, "apply", resource.Type), ""), Resource{}, true
	}
	return s.newResourceResult(resource, "failed", status, fmt.Errorf("unknown error"), ""), Resource{}, true
}

func (s *service) applyUpdate(ctx context.Context, resource Resource) ApplyResult {
	var status int
	var err error
	if resource.Key != "" {
		// The keyed map route uses POST for both creation and replacement.
		status, _, err = s.specClient.CreateResource(ctx, s.withDeclaredFields(resource, http.MethodPost))
	} else {
		status, err = s.specClient.UpdateResource(ctx, s.withDeclaredFields(resource, http.MethodPut))
		if resource.Collection != "" && errors.Is(err, kcapi.ErrValidation) && errors.Is(err, errors.ErrUnsupported) {
			result := s.newResourceResult(resource, "not-supported", http.StatusOK, nil, "")
			result.Warning = err.Error()
			return result
		}
	}
	if err == nil {
		return s.newResourceResult(resource, "updated", status, nil, "")
	}
	return s.newResourceResult(resource, "failed", status, classifyError(err, status, "apply", resource.Type), "")
}

// withDeclaredFields returns the resource with only the top-level fields that
// the request schema of the write operation declares. The fields that fill a
// path parameter stay: the client removes them from the body. Keycloak
// rejects a body with a field that its representation does not have.
func (s *service) withDeclaredFields(resource Resource, method string) Resource {
	body, routing, _ := s.writeFields(resource, method)
	maps.Copy(body, routing)
	resource.Data = body
	return resource
}

// writeFields splits the data of the resource for a create (POST) or an
// update (PUT): the fields that the request schema declares, and the fields
// that fill a path parameter. Without a request schema all fields are body.
// dropped has the names of the other fields, in sorted order: they are not sent.
func (s *service) writeFields(resource Resource, method string) (body, routing map[string]interface{}, dropped []string) {
	if resource.Key != "" {
		return maps.Clone(resource.Data), nil, nil
	}
	body, routing = make(map[string]interface{}, len(resource.Data)), make(map[string]interface{})
	shape := kcapi.OperationSingle
	if method == http.MethodPost {
		shape = kcapi.OperationCollection
	}
	resolver := s.Spec().Resolver()
	contract, err := resolver.ResolveResourceOperation(resource.Type, resource.ParentType, method, shape)
	var declared interface {
		Get(string) (*base.SchemaProxy, bool)
		Len() int
	}
	if err == nil && contract.RequestBodySchema != nil {
		// The properties are the full list of the fields only for a closed schema.
		if schema := contract.RequestBodySchema.Schema(); schema != nil && schema.Properties != nil &&
			schema.AdditionalProperties == nil && len(schema.AllOf)+len(schema.OneOf)+len(schema.AnyOf) == 0 {
			declared = schema.Properties
		}
	}
	if declared == nil || declared.Len() == 0 {
		maps.Copy(body, resource.Data)
		return body, routing, nil
	}
	parentFields := append(resolver.ParentReferenceFieldNames(resource.Type, contract), s.sameTypeParentFields(resource)...)
	if create, err := resolver.ResolveResourceOperation(resource.Type, resource.ParentType, http.MethodPost, kcapi.OperationCollection); err == nil {
		parentFields = append(parentFields, resolver.ParentReferenceFieldNames(resource.Type, create)...)
	}
	for key, value := range resource.Data {
		if slices.Contains(parentFields, key) {
			routing[key] = value
		} else if _, ok := declared.Get(key); ok {
			body[key] = value
		} else {
			dropped = append(dropped, key)
		}
	}
	slices.Sort(dropped)
	return body, routing, dropped
}

func (s *service) resolveCreatedID(ctx context.Context, resource Resource, createdID string, index resourceIdentityIndex) string {
	if createdID != "" && looksLikeUUID(createdID) {
		return createdID
	}
	fetched, err := s.siblings(ctx, resource, index)
	if err != nil {
		return ""
	}
	if item, ok, _ := s.matchSibling(resource, fetched, nil); ok {
		return stringID(item.Data, "id")
	}
	return ""
}

// siblingsPath returns the path of the collection that the resource is
// created in, when the spec can also list that collection.
func (s *service) siblingsPath(resource Resource) (string, map[string]string, bool) {
	if route, params, _, ok := s.scopedChildRoute(resource); ok {
		return route, params, true
	}
	resolver := s.Spec().Resolver()
	contract, err := resolver.ResolveResourceOperation(resource.Type, resource.ParentType, http.MethodPost, kcapi.OperationCollection)
	if err != nil {
		return "", nil, false
	}
	if _, err := s.Spec().OperationContract(contract.Path, http.MethodGet); err != nil {
		return "", nil, false
	}
	params, err := resolver.PathParams(resource, contract)
	if err != nil {
		return "", nil, false
	}
	return contract.Path, params, true
}

// siblings lists the server collection that the resource belongs to: the
// collection of its create path. One apply reads each collection one time.
func (s *service) siblings(ctx context.Context, resource Resource, index resourceIdentityIndex) ([]Resource, error) {
	path, params, ok := s.siblingsPath(resource)
	if !ok {
		fetched, err := s.specClient.FetchResourcesWithParent(ctx, resource)
		if err != nil && resource.ParentType == "" {
			// Fall back to the realm-level collection endpoint for resources that are not nested.
			fetched, err = s.specClient.FetchResources(ctx, resource.Type, map[string]string{s.Spec().RealmParam(): resource.Realm})
		}
		return fetched, err
	}
	key := kcapi.RenderPath(path, params)
	if cached, ok := index.siblings[key]; ok {
		return cached, nil
	}
	raw, err := s.specClient.FetchPathCollection(ctx, path, params)
	if err != nil {
		return nil, err
	}
	fetched := make([]Resource, len(raw))
	for i, data := range raw {
		fetched[i] = Resource{Type: resource.Type, Realm: resource.Realm, ParentType: resource.ParentType, Data: data}
	}
	if index.siblings != nil {
		index.siblings[key] = fetched
	}
	return fetched, nil
}

// lookupName returns the name that finds the resource in its collection. For
// a type whose identity is only the id (a component), it is the name or alias.
func (s *service) lookupName(resource Resource) string {
	id := stringID(resource.Data, "id")
	name := s.resourceName(resource)
	if name == "" || name == id {
		name = s.Spec().NameOf(resource)
	}
	if name == id {
		return ""
	}
	return name
}

// errAmbiguous marks a lookup by name that more than one server object answers.
var errAmbiguous = errors.New("ambiguous")

// matchSibling finds the server object that the manifest resource describes:
// the same name and the same parent. When more than one object has that name
// (Keycloak permits this for components), the object that agrees with the
// manifest on the most fields wins. An object whose id is in matched belongs
// to another manifest object and is not a candidate. When two candidates agree
// equally, there is no match: the error is errAmbiguous.
func (s *service) matchSibling(resource Resource, candidates []Resource, matched map[string]bool) (Resource, bool, error) {
	name := s.lookupName(resource)
	var field, value string
	if name == "" {
		field, value = s.Spec().ScopedIdentifier(resource)
		if value == "" {
			return Resource{}, false, nil
		}
	}
	parentFields := s.sameTypeParentFieldReferences(resource.Type)
	best, bestScore, ties := Resource{}, -1, 0
candidates:
	for _, candidate := range candidates {
		if matched[stringID(candidate.Data, "id")] {
			continue
		}
		for _, field := range parentFields {
			if parent := stringID(resource.Data, field); parent != "" && parent != stringID(candidate.Data, field) {
				continue candidates
			}
		}
		if name == "" {
			// A scoped identifier must be unique. Mutable settings cannot break a tie.
			if stringID(candidate.Data, field) != value {
				continue
			}
			if bestScore >= 0 {
				return Resource{}, false, fmt.Errorf("%w: multiple %s objects with %s %q", errAmbiguous, resource.Type, field, value)
			}
			best, bestScore = candidate, 0
			continue
		}
		if !strings.EqualFold(name, s.lookupName(candidate)) {
			continue
		}
		score := 0
		for key, value := range resource.Data {
			switch value.(type) {
			case string, bool, float64, int:
				if fmt.Sprint(value) == fmt.Sprint(candidate.Data[key]) {
					score++
				}
			}
		}
		switch {
		case score > bestScore:
			best, bestScore, ties = candidate, score, 0
		case score == bestScore:
			ties++
		}
	}
	if ties > 0 {
		return Resource{}, false, fmt.Errorf("%w: %d %s objects with the name %q agree equally with the manifest; give the id", errAmbiguous, ties+1, resource.Type, name)
	}
	return best, bestScore >= 0, nil
}

func (i resourceIdentityIndex) mapID(resource Resource, originalID, serverID string) {
	if originalID != "" && originalID != serverID {
		i.idMap[scopedID{resource.Type, resource.Realm, originalID}] = serverID
	}
}

func stringID(data map[string]interface{}, key string) string {
	if data == nil {
		return ""
	}
	if id, ok := data[key].(string); ok {
		return id
	}
	return ""
}

// locateExistingResource checks whether a resource already exists on the server
// and, if so, copies its server-assigned id into resource.Data and the idMap.
// It returns false when the resource cannot be found, and an error when the
// lookup itself failed, because then existence is unknown.
func (s *service) locateExistingResource(ctx context.Context, resource *Resource, index resourceIdentityIndex) (Resource, bool, error) {
	if resource.Key != "" || resource.Collection != "" {
		return s.locateRoutedResource(ctx, resource, index)
	}
	if stringID(resource.Data, "id") == "" {
		if path, field := s.itemEnumerator(resource.Type); path != "" && stringID(resource.Data, field) != "" {
			return s.locateListedItem(ctx, resource, path, stringID(resource.Data, field), index)
		}
	}
	// A GET by the natural name is the full answer for a write: a create that
	// collides gets a 409 and falls back to the search. A resource that is
	// addressed by id (no id, or the id of another server) and each delete
	// need the search by name in the collection.
	// The same holds for a type that its path addresses by id when the
	// manifest has no id: the GET by name cannot find the object.
	addressedByID := s.Spec().IdentifierOf(Resource{Type: resource.Type, Data: map[string]interface{}{"id": "-"}}) == "-"
	search := resource.Delete || s.Spec().IdentifierOf(*resource) != s.lookupName(*resource) || (addressedByID && stringID(resource.Data, "id") == "")
	existing, err := s.resolveExistingResource(ctx, resource, index, true, search)
	if errors.Is(err, errLookupFailed) || errors.Is(err, errAmbiguous) {
		return Resource{}, false, err
	}
	return existing, err == nil, nil
}

// errLookupFailed distinguishes a failed GET from a successful lookup with no match.
var errLookupFailed = errors.New("existence lookup failed")

// isLookupFailure identifies remote failures even when no collection route
// was found by the resolver.
func isLookupFailure(err error) bool {
	var httpErr *kcapi.Error
	if errors.As(err, &httpErr) {
		return httpErr.Status != 0 || httpErr.Kind == kcapi.KindNetwork || httpErr.Kind == kcapi.KindAuth
	}
	var urlErr *url.Error
	return errors.As(err, &urlErr)
}

// An item path may need an id that only the collection can supply. Once
// the request is possible, only a 404 (exists == false) means absence.
func (s *service) lookupItem(ctx context.Context, resource Resource, get kcapi.OperationContract) (Resource, bool, error) {
	params, err := s.Spec().Resolver().PathParams(resource, get)
	if err != nil {
		return Resource{}, false, fmt.Errorf("%w: %w", errLookupFailed, err)
	}
	for _, param := range get.Parameters {
		if param.In == "path" && params[param.Name] == "" {
			return Resource{}, false, nil
		}
	}
	item, exists, err := s.specClient.FetchResource(ctx, resource)
	if err != nil {
		return Resource{}, false, fmt.Errorf("%w: %w", errLookupFailed, err)
	}
	return item, exists, nil
}

// With only one GET the resolver can return a collection even for OperationSingle.
func returnsCollection(get kcapi.OperationContract) bool {
	if get.ResponseSchema == nil {
		return false
	}
	schema := get.ResponseSchema.Schema()
	return schema != nil && slices.Contains(schema.Type, "array")
}

// resolveExistingResource finds the resource on the server: with a single GET,
// and then, when searchCollection is set or the type has no single GET, by
// name in its collection. With strict, collection errors also fail the lookup.
func (s *service) resolveExistingResource(ctx context.Context, resource *Resource, index resourceIdentityIndex, strict, searchCollection bool) (Resource, error) {
	resolver := s.Spec().Resolver()
	originalID := stringID(resource.Data, "id")

	get, getErr := resolver.ResolveResourceOperation(resource.Type, resource.ParentType, http.MethodGet, kcapi.OperationSingle)
	collection := returnsCollection(get)
	if getErr == nil && !collection {
		fetched, exists, err := s.lookupItem(ctx, *resource, get)
		if err != nil {
			return Resource{}, err
		}
		if exists {
			if fetchedID := stringID(fetched.Data, "id"); fetchedID != "" {
				resource.Data["id"] = fetchedID
				index.mapID(*resource, originalID, fetchedID)
				index.matched[fetchedID] = true
			}
			s.keepWriteOnlyFields(resource.Type, resource.Data, fetched.Data)
			return fetched, nil
		}
		if !searchCollection {
			return Resource{}, fmt.Errorf("not found")
		}
	} else if strict {
		log.Logger.Warn().Str("pkg", "admin").Str("type", resource.Type).Msg("no single GET endpoint; falling back to collection search")
	}

	fetched, fetchErr := s.siblings(ctx, *resource, index)
	if fetchErr != nil {
		// A declared collection must be readable, including its response body.
		// A type with no collection can still use its single-object endpoint.
		if strict && (isLookupFailure(fetchErr) || operationExists(resolver, *resource, http.MethodGet, kcapi.OperationCollection)) {
			return Resource{}, fmt.Errorf("%w: %w", errLookupFailed, fetchErr)
		}
		return Resource{}, fetchErr
	}
	match, ok, err := s.matchSibling(*resource, fetched, index.matched)
	if err != nil {
		return Resource{}, err
	}
	if !ok {
		return Resource{}, fmt.Errorf("could not locate existing %s by name", resource.Type)
	}
	if fetchedID := stringID(match.Data, "id"); fetchedID != "" {
		resource.Data["id"] = fetchedID
		index.mapID(*resource, originalID, fetchedID)
		index.matched[fetchedID] = true
	}
	s.keepWriteOnlyFields(resource.Type, resource.Data, match.Data)
	if resource.Delete {
		return match, nil
	}
	if collection {
		// A PUT on the list path updates one member. There is no separate
		// item GET, so compare the member returned for this parent.
		put, err := resolver.ResolveResourceOperation(resource.Type, resource.ParentType, http.MethodPut, kcapi.OperationSingle)
		if err == nil && put.Path == get.Path {
			return match, nil
		}
	}
	// A list can be a brief representation (no attributes). The check for a
	// change needs the full object. Only a missing item or route permits
	// the update without a comparison (ISSUE 0011).
	if getErr == nil && !collection {
		full, exists, err := s.lookupItem(ctx, *resource, get)
		if err != nil {
			return Resource{}, err
		}
		if exists {
			s.keepWriteOnlyFields(resource.Type, resource.Data, full.Data)
			return full, nil
		}
	}
	return Resource{Type: match.Type, Realm: match.Realm, ParentType: match.ParentType}, nil
}

// keepWriteOnlyFields copies each write-only field that the server object has
// and the manifest does not carry (an export drops them) into the manifest
// data, at the same place. An update then does not remove the secret: Keycloak
// keeps the stored value when it gets its own masked value back.
func (s *service) keepWriteOnlyFields(resourceType string, data, server map[string]interface{}) {
	fields, err := s.Spec().WriteOnlyFields(resourceType)
	if err != nil || len(fields) == 0 {
		return
	}
	var walk func(data, server, exported map[string]interface{}, root bool)
	walk = func(data, server, exported map[string]interface{}, root bool) {
		for _, field := range fields {
			if _, kept := exported[field]; !root && kept {
				continue
			}
			if _, carried := data[field]; !carried {
				if value, ok := server[field]; ok && value != nil {
					data[field] = value
				}
			}
		}
		for key, value := range data {
			nested, ok := value.(map[string]interface{})
			serverNested, serverOK := server[key].(map[string]interface{})
			if ok && serverOK {
				exportedNested, _ := exported[key].(map[string]interface{})
				walk(nested, serverNested, exportedNested, false)
			}
		}
	}
	exported := s.Spec().StripVolatileFields(Resource{Type: resourceType, Data: server})
	walk(data, server, exported.Data, true)
}

// validateDelete checks that the spec has a DELETE path for the resource under
// its parent type and that the resource can fill the path parameters. A type
// with no DELETE is not an error: the apply reports it as not-supported.
func (s *service) validateDelete(resource Resource) error {
	if contracts, _ := s.Spec().ResourceContracts(); contracts != nil {
		if _, ok := contracts[resource.Type]; !ok {
			return fmt.Errorf("unknown resource type %s", resource.Type)
		}
	}
	_, contract, params, err := s.Spec().Resolver().ResolveResourcePath(resource, http.MethodDelete, kcapi.OperationSingle)
	if err != nil || resource.Type == s.Spec().RootType() {
		return nil
	}
	if err := s.Spec().ValidateOperationRequest(contract.Path, http.MethodDelete, kcapi.RequestValidation{PathParams: params}); err != nil {
		return fmt.Errorf("DELETE %s: %w", resource.Type, err)
	}
	return nil
}

// The runtime starts a timeout for each HTTP request. An already expired
// command deadline must not consume those budgets. Keep live caller
// deadlines, explicit cancellation and context values.
func (s *service) commandContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	if s.timeout > 0 && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return context.WithoutCancel(ctx)
	}
	return ctx
}

func looksLikeUUID(s string) bool {
	// Loose check: 36 chars with hyphens at positions 8, 13, 18, 23.
	if len(s) != 36 {
		return false
	}
	return s[8] == '-' && s[13] == '-' && s[18] == '-' && s[23] == '-'
}

// priorityMapWithInlineReferences extends a spec-derived dependency graph with
// edges discovered from inline UUID references in the manifest. If a resource
// of type A contains a UUID that matches the id of a resource of type B in the
// same manifest, A is ordered after B so the reference can be remapped to B's
// target-server id during apply.
//
// A field reference (a field that holds the name of an object of another
// type) orders the type of the resource after the type that it names, when
// the manifest has both.
func priorityMapWithInlineReferences(resources []Resource, specGraph map[string][]string, references ...fieldReference) (map[string]int, error) {
	idToType := make(map[string]string, len(resources))
	inManifest := make(map[string]bool, len(resources))
	for _, r := range resources {
		inManifest[r.Type] = true
		if id := stringID(r.Data, "id"); id != "" {
			idToType[id] = r.Type
		}
	}

	graph := make(map[string]map[string]struct{})
	addEdge := func(from, to string) {
		if graph[from] == nil {
			graph[from] = make(map[string]struct{})
		}
		graph[from][to] = struct{}{}
	}

	for child, parents := range specGraph {
		for _, parent := range parents {
			addEdge(child, parent)
		}
	}
	for _, r := range resources {
		if graph[r.Type] == nil {
			graph[r.Type] = make(map[string]struct{})
		}
	}

	for _, r := range resources {
		// The default POST route can be unscoped. An explicit owner on a
		// different route must exist before its child can resolve its ID.
		if r.ParentType != "" && r.ParentType != r.Type && inManifest[r.ParentType] {
			addEdge(r.Type, r.ParentType)
		}
		collectInlineReferenceTypes(r.Data, idToType, func(refType string) {
			if refType == "" || refType == r.Type {
				return
			}
			// The spec already puts refType after this type: the id is the
			// embedded copy of a child, not a reference to wait for.
			if slices.Contains(specGraph[refType], r.Type) {
				return
			}
			addEdge(r.Type, refType)
		})
		for _, reference := range references {
			if reference.Type != r.Type || reference.Target == r.Type || !inManifest[reference.Target] {
				continue
			}
			values, _ := r.Data[reference.Field].(map[string]interface{})
			if stringID(r.Data, reference.Field) != "" || (reference.MapValues && len(values) > 0) {
				addEdge(r.Type, reference.Target)
			}
		}
	}

	return topologicalSortPriorityMap(graph)
}

// collectInlineReferenceTypes reports the type of each manifest resource whose
// id is a value in the data. The "id" of a nested object is not a reference:
// it is the identity of an embedded child (a protocol mapper in its client).
func collectInlineReferenceTypes(value interface{}, idToType map[string]string, visitor func(string)) {
	collectInlineReferences(value, idToType, visitor, false)
}

func collectInlineReferences(value interface{}, idToType map[string]string, visitor func(string), nested bool) {
	switch typed := value.(type) {
	case string:
		if looksLikeUUID(typed) {
			if t, ok := idToType[typed]; ok {
				visitor(t)
			}
		}
	case map[string]interface{}:
		for key, v := range typed {
			if nested && key == "id" {
				continue
			}
			collectInlineReferences(v, idToType, visitor, true)
		}
	case []interface{}:
		for _, v := range typed {
			collectInlineReferences(v, idToType, visitor, nested)
		}
	}
}

func topologicalSortPriorityMap(graph map[string]map[string]struct{}) (map[string]int, error) {
	inDegree := make(map[string]int, len(graph))
	children := make(map[string]map[string]struct{})
	for node := range graph {
		inDegree[node] = 0
		children[node] = make(map[string]struct{})
	}
	for node, parents := range graph {
		for parent := range parents {
			if _, ok := graph[parent]; !ok {
				graph[parent] = make(map[string]struct{})
				inDegree[parent] = 0
				children[parent] = make(map[string]struct{})
			}
			inDegree[node]++
			children[parent][node] = struct{}{}
		}
	}

	queue := make([]string, 0, len(graph))
	for node, degree := range inDegree {
		if degree == 0 {
			queue = append(queue, node)
		}
	}

	priority := 1
	result := make(map[string]int, len(graph))
	for len(queue) > 0 {
		nextQueue := make([]string, 0)
		for _, node := range queue {
			result[node] = priority
			for child := range children[node] {
				inDegree[child]--
				if inDegree[child] == 0 {
					nextQueue = append(nextQueue, child)
				}
			}
		}
		queue = nextQueue
		priority++
	}

	if len(result) != len(graph) {
		return nil, fmt.Errorf("inline reference dependencies contain a cycle")
	}
	return result, nil
}

func relationshipRealms(relationships []RelationshipOperation, realmParam string) []string {
	seen := make(map[string]struct{})
	realms := make([]string, 0)
	for _, rel := range relationships {
		realm := rel.PathParams[realmParam]
		if realm == "" {
			continue
		}
		if _, ok := seen[realm]; ok {
			continue
		}
		seen[realm] = struct{}{}
		realms = append(realms, realm)
	}
	return realms
}

func relationshipKey(rel RelationshipOperation, identityFromPath bool) string {
	data := ""
	if len(rel.Data) > 0 && !identityFromPath {
		var payload interface{}
		if err := json.Unmarshal(rel.Data, &payload); err == nil {
			if canonical, err := json.Marshal(payload); err == nil {
				data = string(canonical)
			}
		}
	}
	return strings.Join([]string{rel.Kind, rel.Path, data}, "|")
}

func identityFromPath(spec *kcapi.Spec, rel RelationshipOperation) bool {
	kind, ok := spec.Registry().ByName(rel.Kind)
	if !ok {
		return false
	}
	return !kind.BulkPayload && kind.ItemParamName != ""
}

func reconcileRelationshipSets(spec *kcapi.Spec, desired, actual []RelationshipOperation) (toAdd, toRemove []RelationshipOperation) {
	actualByKey := make(map[string]RelationshipOperation, len(actual))
	for _, rel := range actual {
		actualByKey[relationshipKey(rel, identityFromPath(spec, rel))] = rel
	}

	desiredKeys := make(map[string]struct{}, len(desired))
	desiredParents := make(map[string]struct{}, len(desired))
	desiredData := make(map[string][]json.RawMessage, len(desired))
	// Explicit and inferred removals may coincide only after the POST payload
	// has been converted to the DELETE path. Compare the final requests.
	removals := make(map[string]bool)
	remove := func(rel RelationshipOperation) {
		key := relationshipKey(rel, false)
		if !removals[key] {
			removals[key] = true
			toRemove = append(toRemove, rel)
		}
	}
	for _, rel := range desired {
		key := relationshipKey(rel, identityFromPath(spec, rel))
		desiredKeys[key] = struct{}{}
		if rel.Delete {
			// An explicit delete does not enroll its parent in reconciliation.
			remove(rel)
			continue
		}
		desiredParents[relationshipParentKey(spec, rel)] = struct{}{}
		desiredData[relationshipParentKey(spec, rel)] = append(desiredData[relationshipParentKey(spec, rel)], rel.Data)
		if _, ok := actualByKey[key]; !ok {
			toAdd = append(toAdd, rel)
		}
	}

	for _, rel := range actual {
		// Only parents the manifest mentions are reconciled; the rest of the realm is left alone.
		if _, ok := desiredParents[relationshipParentKey(spec, rel)]; !ok {
			continue
		}
		if _, ok := desiredKeys[relationshipKey(rel, identityFromPath(spec, rel))]; ok {
			continue
		}
		if kind, ok := spec.Registry().ByName(rel.Kind); ok && kind.BulkPayload {
			// A bulk relationship carries the full server list: delete only the items the manifest does not list.
			rel.Data = bulkItemsNotDesired(rel.Data, desiredData[relationshipParentKey(spec, rel)])
			if rel.Data == nil {
				continue
			}
		}
		deleteOp, ok := buildRelationshipDeleteOperation(spec, rel)
		if !ok {
			continue
		}
		deleteOp.Kind = rel.Kind
		remove(deleteOp)
	}
	return toAdd, toRemove
}

// bulkItemsNotDesired returns the items of actual that no desired list holds,
// or nil when there is none. Two items are the same when their ids are equal,
// or their names when one of them has no id.
func bulkItemsNotDesired(actual json.RawMessage, desired []json.RawMessage) json.RawMessage {
	var actualItems, wanted []map[string]interface{}
	if json.Unmarshal(actual, &actualItems) != nil {
		return nil
	}
	for _, data := range desired {
		var items []map[string]interface{}
		_ = json.Unmarshal(data, &items)
		wanted = append(wanted, items...)
	}
	var extra []map[string]interface{}
	for _, item := range actualItems {
		id, name := stringID(item, "id"), stringID(item, "name")
		if !slices.ContainsFunc(wanted, func(w map[string]interface{}) bool {
			if wantedID := stringID(w, "id"); id != "" && wantedID != "" {
				return id == wantedID
			}
			return name != "" && name == stringID(w, "name")
		}) {
			extra = append(extra, item)
		}
	}
	if len(extra) == 0 {
		return nil
	}
	data, err := json.Marshal(extra)
	if err != nil {
		return nil
	}
	return data
}

// relationshipParentKey identifies the (kind, parent path) a relationship sits
// under: the path without its item segment when the item is in the path, the
// whole path when the item is in the payload.
func relationshipParentKey(spec *kcapi.Spec, rel RelationshipOperation) string {
	parent := rel.Path
	kind, _ := spec.Registry().ByName(rel.Kind)
	if identityFromPath(spec, rel) || (rel.Delete && kind.DeleteItemParam != "") {
		parent = path.Dir(parent)
	}
	return rel.Kind + "|" + parent
}

func buildRelationshipDeleteOperation(spec *kcapi.Spec, rel RelationshipOperation) (RelationshipOperation, bool) {
	kind, ok := spec.Registry().ByName(rel.Kind)
	if !ok {
		return RelationshipOperation{}, false
	}
	op, err := kcapi.BuildDeleteOperation(rel, kind)
	if err != nil {
		return RelationshipOperation{}, false
	}
	return op, true
}
