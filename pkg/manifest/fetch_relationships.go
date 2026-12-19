package manifest

import (
	"context"
	"strings"

	"github.com/thedataflows/keycloak-cli/pkg/kcapi"
)

// fetchRelationships retrieves relationship state for the supplied realms. When
// parentTypes is non-empty, only relationship kinds whose ResourceA is in the
// set are fetched. A nil or empty parentTypes map fetches all known kinds.
func (s *service) fetchRelationships(ctx context.Context, realms []string, parentTypes map[string]struct{}) ([]RelationshipOperation, []FetchFailure) {
	return s.fetchRelationshipsWith(ctx, realms, parentTypes, func(realm string) *parentLister {
		return s.newParentLister(realm)
	})
}

// fetchRelationshipsForResources fetches relationship kinds whose ResourceA is in
// parentTypes, but only for the supplied resources. Top-level parents come from
// those resources instead of whole collections from the server.
func (s *service) fetchRelationshipsForResources(ctx context.Context, realms []string, parentTypes map[string]struct{}, resources []Resource) ([]RelationshipOperation, []FetchFailure) {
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

func (s *service) fetchRelationshipsWith(ctx context.Context, realms []string, parentTypes map[string]struct{}, newLister func(realm string) *parentLister) ([]RelationshipOperation, []FetchFailure) {
	var results []RelationshipOperation
	var failures []FetchFailure

	patterns, err := s.Spec().DiscoverRelationshipPatterns()
	if err != nil {
		return nil, []FetchFailure{{Resource: "relationships", Err: err}}
	}

	for _, realm := range realms {
		lister := newLister(realm)
		for _, pattern := range patterns {
			if len(parentTypes) > 0 {
				if _, ok := parentTypes[pattern.ResourceA]; !ok {
					continue
				}
			}
			patternResults, patternFailures := s.fetchRelationshipsForPattern(ctx, lister, pattern)
			failures = append(failures, patternFailures...)
			results = append(results, patternResults...)
		}
	}

	if err := kcapi.ValidateRelationshipOperations(s.Spec(), results); err != nil {
		failures = append(failures, FetchFailure{Resource: "relationships", Detail: "validation", Err: err})
	}

	return results, failures
}

// fetchRelationshipsForPattern reads the relationship collection of pattern
// for each set of real parents. A 404 means that the parent or the collection
// is absent: it gives no relationship and no failure.
func (s *service) fetchRelationshipsForPattern(ctx context.Context, lister *parentLister, pattern kcapi.RelationshipOperationPattern) ([]RelationshipOperation, []FetchFailure) {
	var results []RelationshipOperation
	var failures []FetchFailure

	bindings, bindingFailures := lister.bindings(ctx, "relationships", pattern.Path, nil)
	for _, failure := range bindingFailures {
		if !failure.NotFound {
			failure.Detail = lister.realm + " " + pattern.Kind + " parents " + failure.Detail
			failures = append(failures, failure)
		}
	}
	for _, binding := range bindings {
		instanceResults, err := s.fetchRelationshipsForPatternInstance(ctx, lister.realm, pattern, binding.scope)
		if err != nil && !isNotFound(err) {
			failures = append(failures, fetchFailure("relationships", kcapi.RenderPath(pattern.Path, binding.scope), err))
		}
		results = append(results, instanceResults...)
	}
	return results, failures
}

func (s *service) fetchRelationshipsForPatternInstance(ctx context.Context, realm string, pattern kcapi.RelationshipOperationPattern, params map[string]string) ([]RelationshipOperation, error) {
	var results []RelationshipOperation

	payload, err := s.specClient.FetchPathCollection(ctx, pattern.Path, params)
	if err != nil {
		return nil, err
	}

	if pattern.BulkPayload {
		if len(payload) == 0 {
			return results, nil
		}
		rel := s.buildRelationship(pattern, params, params, payload)
		if rel != nil {
			results = append(results, *rel)
		}
		return results, nil
	}

	for _, item := range payload {
		itemParams := copyParams(params, nil)
		itemValue := extractItemValue(pattern.ItemParamName, item)
		if pattern.ItemParamName != "" {
			if itemValue == "" {
				continue
			}
			if leaf := extractLeafParam(pattern.RelationshipTemplate); leaf != "" {
				itemParams[leaf] = itemValue
			}
		}

		data := relationshipPayload(pattern, item)
		rel := s.buildRelationship(pattern, params, itemParams, data)
		if rel != nil {
			results = append(results, *rel)
		}
	}

	return results, nil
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

func extractItemValue(paramName string, item map[string]interface{}) string {
	if paramName == "" {
		return ""
	}
	if paramName == "identityProvider" {
		if v := stringValue(item, "identityProvider"); v != "" {
			return v
		}
		return stringValue(item, "provider")
	}
	return stringValue(item, paramName)
}

func relationshipPayload(pattern kcapi.RelationshipOperationPattern, item map[string]interface{}) interface{} {
	if pattern.PayloadField != "" {
		return stringValue(item, pattern.PayloadField)
	}
	if pattern.ItemParamName == "" {
		return item
	}
	return nil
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
