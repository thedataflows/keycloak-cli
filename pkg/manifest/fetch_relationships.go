package manifest

import (
	"context"
	"net/http"
	"strings"

	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
)

// Read each requested collection once, using the resolved owner and scope.
// An explicit delete alone does not enroll its parent in reconciliation.
func (s *service) fetchReconcileRelationships(ctx context.Context, desired []RelationshipOperation, index resourceIdentityIndex) ([]RelationshipOperation, map[string]bool, []ApplyResult) {
	var actual []RelationshipOperation
	var failures []ApplyResult
	failed := make(map[string]bool)
	failAll := func(detail string, err error) {
		failures = append(failures, ApplyResult{
			Resource: "relationship", Action: "failed", Status: http.StatusInternalServerError,
			Error: fetchFailure("relationships", detail, err).String(),
		})
		for _, rel := range desired {
			if !rel.Delete {
				failed[relationshipParentKey(s.Spec(), rel)] = true
			}
		}
	}
	patterns, err := s.Spec().DiscoverRelationshipPatterns()
	if err != nil {
		failAll("patterns", err)
		return nil, failed, failures
	}
	for _, rel := range desired {
		if ctx.Err() != nil {
			break
		}
		name := strings.ToUpper(rel.Method) + " " + rel.Path
		if rel.Delete || index.ambiguous[name] != "" {
			continue
		}
		for _, pattern := range patterns {
			if pattern.Kind != rel.Kind || pattern.RelationshipTemplate != rel.Template {
				continue
			}
			key := rel.Kind + "|" + kcapi.RenderPath(pattern.Path, rel.PathParams)
			read, cached := index.memberships[key]
			if !cached {
				read = s.reconcileMembership(ctx, rel, pattern, index)
				index.memberships[key] = read
			}
			if read.err != nil {
				failed[relationshipParentKey(s.Spec(), rel)] = true
				resource := Resource{Type: "relationship", Realm: rel.PathParams[s.Spec().RealmParam()], Key: name}
				failures = append(failures, s.lookupErrorResult(resource, read.err))
				break
			}
			if !cached {
				actual = append(actual, read.items...)
			}
		}
	}
	if err := kcapi.ValidateRelationshipOperations(s.Spec(), actual); err != nil {
		failAll("validation", err)
	}
	return actual, failed, failures
}

func (s *service) reconcileMembership(ctx context.Context, rel RelationshipOperation, pattern kcapi.RelationshipOperationPattern, index resourceIdentityIndex) membership {
	realm := rel.PathParams[s.Spec().RealmParam()]
	resolver := s.Spec().Resolver()
	// An unresolved name is not a server ID if its lookup failed. Scoped
	// parents use their own listing, not the top-level collection.
	for _, parent := range resolver.PathParents(pattern.Path) {
		err := index.collections[index.cacheKey(parent.Type, realm, "")].err
		if err == nil || looksLikeUUID(rel.PathParams[parent.Placeholder]) || parent.AddressField != "" {
			continue
		}
		if len(resolver.PathParents(parent.CollectionPath)) == 0 && s.pathParamTakesID(parent.Type, parent.Placeholder) {
			return membership{err: err}
		}
	}
	items, _, err := s.fetchRelationshipsForPatternInstance(ctx, realm, pattern, rel.PathParams)
	if isNotFound(err) {
		return membership{}
	}
	return membership{items: items, err: err}
}

// fetchRelationshipsForResources fetches relationship kinds whose ResourceA is in
// parentTypes, but only for the supplied resources. Top-level parents come from
// those resources instead of whole collections from the server. The second
// value has the objects that the relationships name and that the server gave
// (a parent of an other type, the item of a relationship list).
func (s *service) fetchRelationshipsForResources(ctx context.Context, realms []string, parentTypes map[string]struct{}, resources []Resource) ([]RelationshipOperation, []Resource, []FetchFailure) {
	index := indexResourcesByTypeRealm(resources)
	return s.fetchRelationshipsWith(ctx, realms, parentTypes, func(realm string) *parentLister {
		lister := s.newParentLister(realm)
		lister.limited = true
		lister.index = make(map[string][]Resource, len(index))
		for resourceType, byRealm := range index {
			lister.index[resourceType] = byRealm[realm]
		}
		return lister
	})
}

func (s *service) fetchRelationshipsWith(ctx context.Context, realms []string, parentTypes map[string]struct{}, newLister func(realm string) *parentLister) ([]RelationshipOperation, []Resource, []FetchFailure) {
	var results []RelationshipOperation
	var references []Resource
	var failures []FetchFailure

	patterns, err := s.Spec().DiscoverRelationshipPatterns()
	if err != nil {
		return nil, nil, []FetchFailure{{Resource: "relationships", Err: err}}
	}

	for _, realm := range realms {
		lister := newLister(realm)
		for _, pattern := range patterns {
			if len(parentTypes) > 0 {
				if _, ok := parentTypes[pattern.ResourceA]; !ok {
					continue
				}
			}
			patternResults, items, patternFailures := s.fetchRelationshipsForPattern(ctx, lister, pattern)
			failures = append(failures, patternFailures...)
			results = append(results, patternResults...)
			references = append(references, items...)
		}
		for _, parents := range lister.lists {
			references = append(references, parents...)
		}
	}

	if err := kcapi.ValidateRelationshipOperations(s.Spec(), results); err != nil {
		failures = append(failures, FetchFailure{Resource: "relationships", Detail: "validation", Err: err})
	}

	return results, references, failures
}

// fetchRelationshipsForPattern reads the relationship collection of pattern
// for each set of real parents. A 404 means that the parent or the collection
// is absent: it gives no relationship and no failure.
func (s *service) fetchRelationshipsForPattern(ctx context.Context, lister *parentLister, pattern kcapi.RelationshipOperationPattern) ([]RelationshipOperation, []Resource, []FetchFailure) {
	var results []RelationshipOperation
	var references []Resource
	var failures []FetchFailure

	bindings, bindingFailures := lister.bindings(ctx, "relationships", pattern.Path, pattern.ResourceA, nil)
	for _, failure := range bindingFailures {
		if !failure.NotFound {
			failure.Detail = lister.realm + " " + pattern.Kind + " parents " + failure.Detail
			failures = append(failures, failure)
		}
	}
	for _, binding := range bindings {
		instanceResults, items, err := s.fetchRelationshipsForPatternInstance(ctx, lister.realm, pattern, binding.scope)
		if err != nil && !isNotFound(err) {
			failures = append(failures, fetchFailure("relationships", kcapi.RenderPath(pattern.Path, binding.scope), err))
		}
		results = append(results, instanceResults...)
		references = append(references, items...)
	}
	return results, references, failures
}

// fetchRelationshipsForPatternInstance reads one relationship collection. The
// second value has the items of the collection as objects of the type
// ResourceB of the pattern, when each item is one relationship.
func (s *service) fetchRelationshipsForPatternInstance(ctx context.Context, realm string, pattern kcapi.RelationshipOperationPattern, params map[string]string) ([]RelationshipOperation, []Resource, error) {
	var results []RelationshipOperation
	var items []Resource

	payload, err := s.specClient.FetchPathCollection(ctx, pattern.Path, params)
	if err != nil {
		return nil, nil, err
	}

	if pattern.BulkPayload {
		if len(payload) == 0 {
			return results, nil, nil
		}
		rel := s.buildRelationship(pattern, params, params, payload)
		if rel != nil {
			results = append(results, *rel)
		}
		return results, nil, nil
	}

	// Some writes need both the item in the body and one field in the path.
	useItem := pattern.ItemParamName == "" || (len(payload) > 0 && pattern.TakesObject(s.Spec()))
	for _, item := range payload {
		items = append(items, Resource{Type: pattern.ResourceB, Realm: realm, Data: item})
		itemParams := copyParams(params, nil)
		itemValue := coalesceString(item, append([]string{pattern.ItemParamName}, pattern.ItemParamAliases...)...)
		if pattern.ItemParamName != "" {
			if itemValue == "" {
				continue
			}
			if leaf := extractLeafParam(pattern.RelationshipTemplate); leaf != "" {
				itemParams[leaf] = itemValue
			}
		}

		var data any
		if pattern.PayloadField != "" {
			data = stringValue(item, pattern.PayloadField)
		} else if pattern.ResourceA == pattern.ResourceB && pattern.ItemParamName == "" {
			// A child POST is addressed by its parent. Neither server ID
			// belongs in the body or in the comparison with an existing child.
			child := s.Spec().StripVolatileFields(Resource{Type: pattern.ResourceB, Data: item})
			for _, field := range s.sameTypeParentFieldReferences(child.Type) {
				delete(child.Data, field)
			}
			data = child.Data
		} else if useItem {
			data = item
		}
		rel := s.buildRelationship(pattern, params, itemParams, data)
		if rel != nil {
			results = append(results, *rel)
		}
	}

	return results, items, nil
}

func (s *service) buildRelationship(pattern kcapi.RelationshipOperationPattern, baseParams, itemParams map[string]string, data interface{}) *RelationshipOperation {
	relPath := kcapi.RenderPath(pattern.RelationshipTemplate, itemParams)
	rel, err := NewRelationshipOperation(pattern.RelationshipTemplate, pattern.RelationshipMethod, itemParams, data)
	if err != nil {
		return nil
	}
	rel.Path = relPath
	if rel.Path == "" {
		rel.Path = kcapi.RenderPath(pattern.RelationshipTemplate, baseParams)
	}
	return &rel
}

func extractLeafParam(template string) string {
	last := strings.LastIndex(template, "{")
	if last == -1 {
		return ""
	}
	end := strings.Index(template[last:], "}")
	if end == -1 {
		return ""
	}
	return template[last+1 : last+end]
}

func copyParams(base, extra map[string]string) map[string]string {
	result := make(map[string]string, len(base)+len(extra))
	for k, v := range base {
		result[k] = v
	}
	for k, v := range extra {
		result[k] = v
	}
	return result
}
