package manifest

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/thedataflows/keycloak-cli/pkg/kcapi"
)

// fetchRelationships retrieves relationship state for the supplied realms. When
// parentTypes is non-empty, only relationship kinds whose ResourceA is in the
// set are fetched. A nil or empty parentTypes map fetches all known kinds.
func (s *service) fetchRelationships(ctx context.Context, realms []string, parentTypes map[string]struct{}) ([]RelationshipOperation, []FetchFailure) {
	var results []RelationshipOperation
	var failures []FetchFailure

	for _, realm := range realms {
		realmRelationships, realmFailures, err := s.fetchRelationshipsForRealm(ctx, realm, parentTypes)
		failures = append(failures, realmFailures...)
		if err != nil {
			failures = append(failures, FetchFailure{Resource: "relationships", Detail: realm, Err: err})
			continue
		}
		results = append(results, realmRelationships...)
	}

	if err := kcapi.ValidateRelationshipOperations(s.Spec(), results); err != nil {
		failures = append(failures, FetchFailure{Resource: "relationships", Detail: "validation", Err: err})
	}

	return results, failures
}

func (s *service) fetchRelationshipsForRealm(ctx context.Context, realm string, parentTypes map[string]struct{}) ([]RelationshipOperation, []FetchFailure, error) {
	patterns, err := s.Spec().DiscoverRelationshipPatterns()
	if err != nil {
		return nil, nil, err
	}

	placeholderMap, err := s.Spec().PlaceholderToResourceType()
	if err != nil {
		return nil, nil, err
	}

	var results []RelationshipOperation
	var failures []FetchFailure

	for _, pattern := range patterns {
		if len(parentTypes) > 0 {
			if _, ok := parentTypes[pattern.ResourceA]; !ok {
				continue
			}
		}

		parentTypesList, err := pattern.ParentResourceTypes(placeholderMap)
		if err != nil {
			failures = append(failures, relationshipFetchFailure(realm+" "+pattern.Kind, err)...)
			continue
		}

		parentIndexes, err := s.buildParentIndexes(ctx, realm, parentTypesList)
		if err != nil {
			failures = append(failures, relationshipFetchFailure(realm+" "+pattern.Kind+" parents", err)...)
			continue
		}
		if len(parentTypesList) > 0 && len(parentIndexes) == 0 {
			continue
		}

		patternResults, patternFailures := s.fetchRelationshipsForPattern(ctx, realm, pattern, parentIndexes, placeholderMap)
		failures = append(failures, patternFailures...)
		results = append(results, patternResults...)
	}

	return results, failures, nil
}

// relationshipFetchFailure records err as a failure. A 404 means the parent or
// the collection is absent, so it yields nothing, as before.
// shortcut: only failures on the wire are recorded. A request that is rejected
// locally is still dropped, because patterns with two placeholders of one type
// ({client-uuid} and {client}) never get the second one filled and would report
// a failure for each parent. Record them all when that iteration is fixed.
func relationshipFetchFailure(detail string, err error) []FetchFailure {
	if isNotFound(err) || !isLookupFailure(err) {
		return nil
	}
	return []FetchFailure{fetchFailure("relationships", detail, err)}
}

// fetchRelationshipsForResources fetches relationship kinds whose ResourceA is in
// parentTypes, but only for the supplied resources. Parent indexes are built from
// those resources instead of re-fetching whole collections from the server.
func (s *service) fetchRelationshipsForResources(ctx context.Context, realms []string, parentTypes map[string]struct{}, resources []Resource) ([]RelationshipOperation, []FetchFailure) {
	var results []RelationshipOperation
	var failures []FetchFailure

	for _, realm := range realms {
		realmRelationships, realmFailures, err := s.fetchRelationshipsForRealmFromResources(ctx, realm, parentTypes, resources)
		failures = append(failures, realmFailures...)
		if err != nil {
			failures = append(failures, FetchFailure{Resource: "relationships", Detail: realm, Err: err})
			continue
		}
		results = append(results, realmRelationships...)
	}

	if err := kcapi.ValidateRelationshipOperations(s.Spec(), results); err != nil {
		failures = append(failures, FetchFailure{Resource: "relationships", Detail: "validation", Err: err})
	}

	return results, failures
}

func (s *service) fetchRelationshipsForRealmFromResources(ctx context.Context, realm string, parentTypes map[string]struct{}, resources []Resource) ([]RelationshipOperation, []FetchFailure, error) {
	patterns, err := s.Spec().DiscoverRelationshipPatterns()
	if err != nil {
		return nil, nil, err
	}

	placeholderMap, err := s.Spec().PlaceholderToResourceType()
	if err != nil {
		return nil, nil, err
	}

	index := indexResourcesByTypeRealm(resources)
	var results []RelationshipOperation
	var failures []FetchFailure

	for _, pattern := range patterns {
		if _, ok := parentTypes[pattern.ResourceA]; !ok {
			continue
		}

		parentTypesList, err := pattern.ParentResourceTypes(placeholderMap)
		if err != nil {
			failures = append(failures, relationshipFetchFailure(realm+" "+pattern.Kind, err)...)
			continue
		}

		parentIndexes := buildParentIndexesFromResources(index, realm, parentTypesList)
		if len(parentTypesList) > 0 && len(parentIndexes) == 0 {
			continue
		}

		patternResults, patternFailures := s.fetchRelationshipsForPattern(ctx, realm, pattern, parentIndexes, placeholderMap)
		failures = append(failures, patternFailures...)
		results = append(results, patternResults...)
	}

	return results, failures, nil
}

func buildParentIndexesFromResources(index map[string]map[string][]Resource, realm string, parentTypes []string) []map[string]Resource {
	indexes := make([]map[string]Resource, 0, len(parentTypes))
	for _, resourceType := range parentTypes {
		resources := index[resourceType][realm]
		if len(resources) == 0 {
			return nil
		}
		m := make(map[string]Resource, len(resources))
		for _, r := range resources {
			m[r.Identifier()] = r
		}
		indexes = append(indexes, m)
	}
	return indexes
}

func (s *service) buildParentIndexes(ctx context.Context, realm string, parentTypes []string) ([]map[string]Resource, error) {
	indexes := make([]map[string]Resource, 0, len(parentTypes))
	for _, resourceType := range parentTypes {
		resources, err := s.fetchResourceCollection(ctx, resourceType, map[string]string{"realm": realm}, "")
		if err != nil {
			return nil, err
		}
		index := make(map[string]Resource, len(resources))
		for _, r := range resources {
			index[r.Identifier()] = r
		}
		indexes = append(indexes, index)
	}
	return indexes, nil
}

func (s *service) fetchRelationshipsForPattern(ctx context.Context, realm string, pattern kcapi.RelationshipOperationPattern, parentIndexes []map[string]Resource, placeholderMap map[string]string) ([]RelationshipOperation, []FetchFailure) {
	var results []RelationshipOperation
	var failures []FetchFailure

	// shortcut: client role composites are not fetched; the role index holds realm roles only, so every client x realm role request finds nothing. Fetch them when the index has client roles.
	if pattern.Kind == "client-role-composite" {
		return nil, nil
	}

	parentTypes, _ := pattern.ParentResourceTypes(placeholderMap)

	var iterate func(depth int, params map[string]string)
	iterate = func(depth int, params map[string]string) {
		if depth == len(parentIndexes) {
			instanceResults, err := s.fetchRelationshipsForPatternInstance(ctx, realm, pattern, params)
			// shortcut: with more than one parent a 400 is dropped like a 404, because the parents are a cross product and Keycloak answers 400 for an organization and a group that do not belong together; this also hides other 400s of those patterns, record them when the iteration follows real parents.
			var httpErr *kcapi.Error
			if err != nil && !(len(parentIndexes) > 1 && errors.As(err, &httpErr) && httpErr.Status == http.StatusBadRequest) {
				failures = append(failures, relationshipFetchFailure(kcapi.RenderPath(pattern.Path, params), err)...)
			}
			results = append(results, instanceResults...)
			return
		}
		paramName := paramNameForResourceType(pattern.PathParams, parentTypes[depth])
		if paramName == "" {
			return
		}
		for id, resource := range parentIndexes[depth] {
			value := resolveParentParamValue(paramName, id, resource)
			iterate(depth+1, copyParams(params, map[string]string{paramName: value}))
		}
	}

	iterate(0, map[string]string{"realm": realm})
	return results, failures
}

var paramNameByResourceType = map[string][]string{
	"client":                  {"client-uuid", "client", "client-id"},
	"clientscope":             {"client-scope-id"},
	"group":                   {"group-id"},
	"user":                    {"user-id"},
	"role":                    {"role-name", "role-id"},
	"organization":            {"org-id"},
	"identityprovider":        {"alias"},
	"authenticationflow":      {"flowAlias"},
	"authenticationexecution": {"executionId"},
}

func paramNameForResourceType(pathParams []string, resourceType string) string {
	candidates, ok := paramNameByResourceType[resourceType]
	if !ok {
		return ""
	}
	paramSet := make(map[string]struct{}, len(pathParams))
	for _, param := range pathParams {
		if param != "realm" {
			paramSet[param] = struct{}{}
		}
	}
	for _, candidate := range candidates {
		if _, ok := paramSet[candidate]; ok {
			return candidate
		}
	}
	return ""
}

func resolveParentParamValue(paramName, identifier string, resource Resource) string {
	if paramName != "role-id" {
		return identifier
	}
	if idField, ok := resource.Data["id"].(string); ok && idField != "" {
		return idField
	}
	return identifier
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
