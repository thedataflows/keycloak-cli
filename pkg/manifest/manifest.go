package manifest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
)

// Resource and RelationshipOperation are owned by pkg/kcapi since the
// kcapi library absorbed the catalog; aliased here for API stability.
type Resource = kcapi.Resource

type RelationshipOperation = kcapi.RelationshipOperation

type RelationshipManifest struct {
	Relationships []RelationshipOperation `json:"relationships"`
}

type ResourceMismatch struct {
	Expected Resource `json:"expected"`
	Actual   Resource `json:"actual"`
}

type ComparisonReport struct {
	Match                   bool                    `json:"match"`
	MissingResources        []Resource              `json:"missingResources,omitempty"`
	MismatchedResources     []ResourceMismatch      `json:"mismatchedResources,omitempty"`
	UnexpectedResources     []Resource              `json:"unexpectedResources,omitempty"`
	MissingRelationships    []RelationshipOperation `json:"missingRelationships,omitempty"`
	UnexpectedRelationships []RelationshipOperation `json:"unexpectedRelationships,omitempty"`
}

type LoadResult struct {
	Resources     []Resource
	Relationships []RelationshipOperation
}

// errNilSpec is the error of a function that needs the registry of a spec
// and got no spec.
var errNilSpec = errors.New("manifest: spec is nil: pass the Spec of the service (Service.Spec)")

// requireSpec stops a function that has no error result when it gets no
// spec: this is a mistake of the caller, and a result with the wrong
// registry would hide it.
func requireSpec(spec *kcapi.Spec, function string) {
	if spec == nil {
		panic("manifest." + function + ": spec is nil: pass the Spec of the service (Service.Spec), or a report of Service.Fetch")
	}
}

// ParseResources decodes a resource manifest from JSON or YAML.
func ParseResources(data []byte) ([]Resource, bool, error) {
	resources, ok, _, err := parseResourceList(data, json.Unmarshal)
	if ok || err != nil {
		return resources, ok, err
	}

	resources, ok, _, err = parseResourceList(data, yaml.Unmarshal)
	if ok || err != nil {
		return resources, ok, err
	}

	resources, ok, _, err = parseSingleResource(data, json.Unmarshal)
	if ok || err != nil {
		return resources, ok, err
	}

	resources, ok, _, err = parseSingleResource(data, yaml.Unmarshal)
	return resources, ok, err
}

// ParseRelationshipManifest decodes a relationship manifest. spec gives the
// admin prefix that a relationship path can have.
func ParseRelationshipManifest(spec *kcapi.Spec, data []byte) (*RelationshipManifest, bool, error) {
	if spec == nil {
		return nil, false, errNilSpec
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, false, err
	}

	if _, ok := envelope["relationships"]; !ok {
		return nil, false, nil
	}

	if len(envelope) > 1 {
		extra := make([]string, 0, len(envelope)-1)
		for key := range envelope {
			if key == "relationships" {
				continue
			}
			extra = append(extra, key)
		}
		sort.Strings(extra)
		return nil, false, fmt.Errorf("unexpected keys in relationship manifest: %s", strings.Join(extra, ", "))
	}

	var manifest RelationshipManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, false, err
	}

	for i := range manifest.Relationships {
		manifest.Relationships[i].Path = normalizeRelationshipPath(spec, manifest.Relationships[i].Path)
	}

	return &manifest, true, nil
}

// LoadPaths reads the manifest files of paths. spec is the spec of the
// service that uses the manifest (Service.Spec).
func LoadPaths(spec *kcapi.Spec, paths []string) (LoadResult, error) {
	if spec == nil {
		return LoadResult{}, errNilSpec
	}
	files, err := collectManifestFiles(paths)
	if err != nil {
		return LoadResult{}, err
	}

	var result LoadResult

	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			return LoadResult{}, err
		}

		if ext := strings.ToLower(filepath.Ext(path)); (ext == ".yaml" || ext == ".yml") && isMultiDocumentYAML(data) {
			return LoadResult{}, fmt.Errorf("%s: multi-document YAML is not supported; use one file per document", path)
		}

		resources, relationships, err := parseManifestData(spec, data)
		if err != nil {
			return LoadResult{}, fmt.Errorf("%s: %w", path, err)
		}

		result.Resources = append(result.Resources, resources...)
		result.Relationships = append(result.Relationships, relationships...)
	}

	return result, nil
}

// isMultiDocumentYAML reports whether data holds a second YAML document.
// yaml.Unmarshal reads only the first one, so the rest would be lost.
func isMultiDocumentYAML(data []byte) bool {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var document interface{}
	return decoder.Decode(&document) == nil && decoder.Decode(&document) == nil
}

// NewRelationshipOperation is owned by pkg/kcapi (it constructs the
// kcapi-owned RelationshipOperation); this delegator keeps external callers
// unchanged.
func NewRelationshipOperation(template, method string, params map[string]string, payload interface{}) (RelationshipOperation, error) {
	return kcapi.NewRelationshipOperation(template, method, params, payload)
}

// ValidateResources ensures each resource has the minimum manifest fields required.
func ValidateResources(resources []Resource) error {
	var errs []error
	for index, resource := range resources {
		switch {
		case strings.TrimSpace(resource.Type) == "":
			errs = append(errs, fmt.Errorf("resource at index %d has empty type", index))
		case len(resource.Data) == 0:
			errs = append(errs, fmt.Errorf("resource '%s' missing data", resource.Type))
		}
	}
	return errors.Join(errs...)
}

// SortResources applies the resource dependency ordering used by uploads. A
// type that is not in priorityMap goes after the types that are in it.
func SortResources(resources []Resource, priorityMap map[string]int) []Resource {
	if len(resources) == 0 {
		return resources
	}
	sorted := make([]Resource, len(resources))
	copy(sorted, resources)
	sort.SliceStable(sorted, func(left, right int) bool {
		return resolvePriority(sorted[left].Type, priorityMap) < resolvePriority(sorted[right].Type, priorityMap)
	})
	return sorted
}

func resolvePriority(resourceType string, priorityMap map[string]int) int {
	if p, ok := priorityMap[resourceType]; ok {
		return p
	}
	return len(priorityMap) + 1
}

// NormalizeRoundTrip returns canonical resource and relationship slices for
// round-trip comparisons. It removes volatile server-managed resource fields,
// canonicalizes relationship payload JSON, and sorts both collections.
// spec gives the registry: the spec of the service (Service.Spec).
func NormalizeRoundTrip(spec *kcapi.Spec, resources []Resource, relationships []RelationshipOperation) ([]Resource, []RelationshipOperation) {
	requireSpec(spec, "NormalizeRoundTrip")
	index := buildResourceIndex(spec, resources)
	return normalizeResourcesForRoundTrip(spec, resources, nil), normalizeRelationshipsForRoundTrip(spec, relationships, index)
}

// NormalizeForApply returns a canonical manifest suitable for re-applying to a
// different Keycloak server. Like NormalizeRoundTrip it strips volatile fields.
// A field that holds the id of its parent or of an object that a field rule
// of the registry names is written as the name of that object: apply changes
// the name to the id of its server. The id of a resource stays only when a
// value in the manifest still holds it (a name that is not unique, a
// reference that has no rule), so that apply can map it.
// spec gives the registry: the spec of the service (Service.Spec).
func NormalizeForApply(spec *kcapi.Spec, resources []Resource, relationships []RelationshipOperation, realmIDs ...string) ([]Resource, []RelationshipOperation) {
	requireSpec(spec, "NormalizeForApply")
	return normalizeForApply(spec, resources, relationships, nil, realmIDs)
}

// NormalizeExport returns the canonical manifest of a fetch report. It is
// NormalizeForApply, and a relationship that names an object that is not in
// the report resources (a subset of the types) gets the name of that object
// from the report references: an other server finds the object by its name.
// It uses the registry of the spec of the service that made the report: the
// report must come from Service.Fetch.
func NormalizeExport(report FetchReport) ([]Resource, []RelationshipOperation) {
	requireSpec(report.spec, "NormalizeExport")
	return normalizeForApply(report.spec, report.Resources, report.Relationships, report.References, nil)
}

func referenceIndex(spec *kcapi.Spec, resources, references []Resource) (map[scopedID]Resource, map[string]resourceIndex) {
	byID := resourcesByID(resources)
	named := resources
	if len(references) > 0 {
		// An object that is in the resources is not counted a second time.
		named = slices.Clone(resources)
		for _, reference := range references {
			id := stringID(reference.Data, "id")
			key := scopedID{reference.Type, reference.Realm, id}
			if _, ok := byID[key]; !ok && id != "" {
				byID[key] = reference
				named = append(named, reference)
			}
		}
	}
	return byID, buildResourceIndex(spec, named)
}

func normalizeForApply(spec *kcapi.Spec, resources []Resource, relationships []RelationshipOperation, references []Resource, realmIDs []string) ([]Resource, []RelationshipOperation) {
	byID, index := referenceIndex(spec, resources, references)
	normalizedRelationships := normalizeRelationshipsForRoundTrip(spec, relationships, index)
	if len(resources) == 0 {
		return nil, normalizedRelationships
	}
	normalized := make([]Resource, 0, len(resources))
	for _, resource := range resources {
		clone := spec.CloneResource(resource, nil)
		referencesToNames(spec, clone, byID, index[resource.Realm], realmIDs...)
		sortSetFields(spec, clone)
		normalized = append(normalized, clone)
	}
	preserveIDs := collectReferencedIDs(spec, normalized)
	for _, relationship := range normalizedRelationships {
		realm := relationshipRealm(spec, relationship)
		if preserveIDs[realm] == nil {
			preserveIDs[realm] = make(map[string]struct{})
		}
		for _, value := range relationship.PathParams {
			if looksLikeUUID(value) {
				preserveIDs[realm][value] = struct{}{}
			}
		}
	}
	for i, resource := range resources {
		if id := stringID(resource.Data, "id"); id != "" && normalized[i].Data != nil {
			if _, ok := preserveIDs[resource.Realm][id]; ok {
				normalized[i].Data["id"] = id
			}
		}
	}
	sort.Slice(normalized, func(left, right int) bool {
		return resourceSortKey(spec, normalized[left]) < resourceSortKey(spec, normalized[right])
	})
	return normalized, normalizedRelationships
}

// sortSetFields sorts each list of strings and each list of objects in the
// set fields of the resource (the field rules "unordered" of the registry),
// in place. The server gives such a list in a changing order: two exports of
// one state must be equal. All other lists keep their order: it is state.
func sortSetFields(spec *kcapi.Spec, resource Resource) {
	for _, field := range spec.UnorderedFields(resource.Type) {
		if value, ok := resource.Data[field]; ok {
			resource.Data[field] = sortStringLists(spec.NormalizeValueForRoundTrip(value, false))
		}
	}
}

func sortStringLists(value interface{}) interface{} {
	switch typed := value.(type) {
	case map[string]interface{}:
		for key, item := range typed {
			typed[key] = sortStringLists(item)
		}
	case []interface{}:
		if sorted, ok := sortedStrings(typed); ok {
			for i, item := range sorted {
				typed[i] = item
			}
			return typed
		}
		for i, item := range typed {
			typed[i] = sortStringLists(item)
		}
	}
	return value
}

func resourcesByID(resources []Resource) map[scopedID]Resource {
	byID := make(map[scopedID]Resource, len(resources))
	for _, resource := range resources {
		if resource.Key != "" {
			continue
		}
		if id := stringID(resource.Data, "id"); id != "" {
			byID[scopedID{resource.Type, resource.Realm, id}] = resource
		}
	}
	return byID
}

func parentBindingFields(spec *kcapi.Spec, resource Resource) []string {
	if resource.ParentType == "" {
		return nil
	}
	resolver := spec.Resolver()
	op, err := resolver.ResolveResourceOperation(resource.Type, resource.ParentType, http.MethodGet, kcapi.OperationCollection)
	if err != nil {
		return nil
	}
	var fields []string
	for _, parent := range resolver.PathParents(op.Path) {
		if parent.Type == resource.ParentType && parent.AddressField == "" {
			fields = append(fields, parent.Field, parent.Placeholder)
		}
	}
	return fields
}

// referencesToNames replaces IDs only in parent bindings and fields that
// the registry declares as references. Other fields can contain the same
// ID as literal data. Keep IDs for ambiguous names and nested parents.
// A rule that refers to the realm itself needs no field: it is the default.
func referencesToNames(spec *kcapi.Spec, resource Resource, byID map[scopedID]Resource, index resourceIndex, realmIDs ...string) {
	parentFields := parentBindingFields(spec, resource)
	rules := spec.FieldReferences()
	for field, value := range resource.Data {
		id, _ := value.(string)
		if id == "" {
			continue
		}
		ruleTarget := ""
		for _, rule := range rules {
			if rule.ByID && rule.Type == resource.Type && rule.Field == field {
				ruleTarget = rule.Target
			}
		}
		target, known := byID[scopedID{ruleTarget, resource.Realm, id}]
		if !known && slices.Contains(parentFields, field) {
			target, known = byID[scopedID{resource.ParentType, resource.Realm, id}]
		}
		if ruleTarget != "" && (!known || target.Type == spec.RootType()) {
			if _, root := byID[scopedID{spec.RootType(), resource.Realm, id}]; root || slices.Contains(realmIDs, id) {
				delete(resource.Data, field)
			}
			continue
		}
		if known && (target.ParentType == "" || target.ParentType == resource.ParentType && target.Type == ruleTarget) {
			name := index.lookup(target.Type, id)
			if name != "" && index.count[[2]string{target.Type, name}] <= 1 {
				resource.Data[field] = name
			}
		}
	}
	// A rule for a map field: each value of the map is the reference.
	for _, rule := range rules {
		values, isMap := resource.Data[rule.Field].(map[string]interface{})
		if !rule.MapValues || rule.Type != resource.Type || !isMap {
			continue
		}
		for key, value := range values {
			id, _ := value.(string)
			if target, known := byID[scopedID{rule.Target, resource.Realm, id}]; known && target.ParentType == "" {
				name := index.lookup(target.Type, id)
				if name != "" && index.count[[2]string{target.Type, name}] <= 1 {
					values[key] = name
				}
			}
		}
	}
}

// CompareRoundTrip compares expected manifests with actual fetched state using
// round-trip normalization. Resource comparison is subset-based per matching
// resource key, while relationship comparison is exact on normalized entries.
// The two sides get the canonical form first (names in the reference fields),
// so a canonical export and a raw export compare with a raw fetch.
// spec gives the registry: the spec of the service (Service.Spec).
func CompareRoundTrip(spec *kcapi.Spec, expectedResources []Resource, expectedRelationships []RelationshipOperation, actualResources []Resource, actualRelationships []RelationshipOperation) ComparisonReport {
	requireSpec(spec, "CompareRoundTrip")
	return compareRoundTrip(expectedResources, expectedRelationships, FetchReport{spec: spec, Resources: actualResources, Relationships: actualRelationships})
}

func compareRoundTrip(expectedResources []Resource, expectedRelationships []RelationshipOperation, actual FetchReport) ComparisonReport {
	spec := actual.spec
	canonicalResources, canonicalRelationships := normalizeForApply(spec, expectedResources, expectedRelationships, nil, nil)
	// A manifest can hold the id of a server object that it has with no id
	// (or does not have): the actual side gives the name of that id.
	actualByID, actualIndex := referenceIndex(spec, actual.Resources, actual.References)
	for _, resource := range canonicalResources {
		referencesToNames(spec, resource, actualByID, actualIndex[resource.Realm])
	}
	canonicalRelationships = normalizeRelationshipsForRoundTrip(spec, canonicalRelationships, actualIndex)
	normalizedExpectedResources, normalizedExpectedRelationships := NormalizeRoundTrip(spec, canonicalResources, canonicalRelationships)
	actualCanonicalResources, actualCanonicalRelationships := NormalizeExport(actual)
	normalizedActualResources, normalizedActualRelationships := NormalizeRoundTrip(spec, actualCanonicalResources, actualCanonicalRelationships)

	report := ComparisonReport{
		Match:                   true,
		MissingResources:        make([]Resource, 0),
		MismatchedResources:     make([]ResourceMismatch, 0),
		UnexpectedResources:     make([]Resource, 0),
		MissingRelationships:    make([]RelationshipOperation, 0),
		UnexpectedRelationships: make([]RelationshipOperation, 0),
	}

	// More than one object can have a key (type, parent type, name): a name is
	// unique only below one parent, and not at all for some types. Each expected
	// object is paired with one actual object of its key: one that has its
	// values (the parent is one of them), or else one that is not paired.
	// Inside a key group, the pairs are a maximum matching, so the order of the
	// objects has no effect.
	actualByKey := make(map[string][]int, len(normalizedActualResources))
	pairedTo := make([]int, len(normalizedActualResources)) // expected index, or -1
	for i, resource := range normalizedActualResources {
		key := roundTripResourceKey(spec, resource)
		actualByKey[key] = append(actualByKey[key], i)
		pairedTo[i] = -1
	}
	fits := func(e, a int) bool {
		expected := normalizedExpectedResources[e]
		return isMapSubset(expected.Data, normalizedActualResources[a].Data, spec.UnorderedFields(expected.Type))
	}
	var unmatched []Resource
	for e, resource := range normalizedExpectedResources {
		group := actualByKey[roundTripResourceKey(spec, resource)]
		// Fast case: a free actual object has the values.
		if match := slices.IndexFunc(group, func(a int) bool { return pairedTo[a] < 0 && fits(e, a) }); match >= 0 {
			pairedTo[group[match]] = e
			continue
		}
		if len(group) < 2 || !pairExpected(e, group, fits, pairedTo, make(map[int]bool, len(group))) {
			unmatched = append(unmatched, resource)
		}
	}
	for _, resource := range unmatched {
		key := roundTripResourceKey(spec, resource)
		rest := slices.IndexFunc(actualByKey[key], func(i int) bool { return pairedTo[i] < 0 })
		switch {
		case len(actualByKey[key]) == 0:
			report.MissingResources = append(report.MissingResources, resource)
		case rest < 0:
			// Each actual object of the key belongs to an other expected object.
			report.MismatchedResources = append(report.MismatchedResources, ResourceMismatch{Expected: resource, Actual: normalizedActualResources[actualByKey[key][0]]})
		default:
			pairedTo[actualByKey[key][rest]] = len(normalizedExpectedResources) // paired as a mismatch
			report.MismatchedResources = append(report.MismatchedResources, ResourceMismatch{Expected: resource, Actual: normalizedActualResources[actualByKey[key][rest]]})
		}
	}
	for i, resource := range normalizedActualResources {
		if pairedTo[i] >= 0 || isIgnoredActualResource(spec, resource) {
			continue
		}
		report.UnexpectedResources = append(report.UnexpectedResources, resource)
	}

	expectedRelationshipCounts := countRelationships(normalizedExpectedRelationships)
	actualRelationshipCounts := countRelationships(normalizedActualRelationships)
	for _, relationship := range normalizedExpectedRelationships {
		key := relationshipSortKey(relationship)
		if actualRelationshipCounts[key] == 0 {
			report.MissingRelationships = append(report.MissingRelationships, relationship)
			continue
		}
		actualRelationshipCounts[key]--
	}
	for _, relationship := range normalizedActualRelationships {
		key := relationshipSortKey(relationship)
		if expectedRelationshipCounts[key] == 0 {
			report.UnexpectedRelationships = append(report.UnexpectedRelationships, relationship)
			continue
		}
		expectedRelationshipCounts[key]--
	}
	if len(report.MissingResources) > 0 || len(report.MismatchedResources) > 0 || len(report.UnexpectedResources) > 0 || len(report.MissingRelationships) > 0 || len(report.UnexpectedRelationships) > 0 {
		report.Match = false
	}

	return report
}

// pairExpected pairs expected object e with an actual object of group that
// fits it. When that object has a pair, the pair moves to an other object of
// group that fits it (an augmenting path). pairedTo maps an actual object to
// its expected object, or -1. seen holds the actual objects of this search.
func pairExpected(e int, group []int, fits func(e, a int) bool, pairedTo []int, seen map[int]bool) bool {
	for _, a := range group {
		if seen[a] || !fits(e, a) {
			continue
		}
		seen[a] = true
		if pairedTo[a] < 0 || pairExpected(pairedTo[a], group, fits, pairedTo, seen) {
			pairedTo[a] = e
			return true
		}
	}
	return false
}

type unmarshalFunc func(data []byte, v interface{}) error

func parseResourceList(data []byte, unmarshal unmarshalFunc) ([]Resource, bool, string, error) {
	var resources []Resource
	if err := unmarshal(data, &resources); err != nil {
		return nil, false, err.Error(), nil
	}
	if len(resources) == 0 {
		return nil, false, "empty", nil
	}
	if err := ValidateResources(resources); err != nil {
		return nil, true, "", err
	}
	return resources, true, "", nil
}

func parseSingleResource(data []byte, unmarshal unmarshalFunc) ([]Resource, bool, string, error) {
	var resource Resource
	if err := unmarshal(data, &resource); err != nil {
		return nil, false, err.Error(), nil
	}
	if strings.TrimSpace(resource.Type) == "" {
		return nil, false, "missing 'type' field", nil
	}
	if err := ValidateResources([]Resource{resource}); err != nil {
		return nil, true, "", err
	}
	return []Resource{resource}, true, "", nil
}

// resourceIndex gives names by type and identifier and counts duplicate
// names of each type within one realm.
type resourceIndex struct {
	names map[[2]string]string
	count map[[2]string]int
}

func isBuiltinResource(resource Resource) bool {
	if builtin, ok := resource.Data["builtIn"].(bool); ok {
		return builtin
	}
	return false
}

func isIgnoredActualResource(spec *kcapi.Spec, resource Resource) bool {
	if isBuiltinResource(resource) {
		return true
	}
	if spec.IsBuiltIn(resource) {
		return true
	}
	return false
}

func normalizeResourcesForRoundTrip(spec *kcapi.Spec, resources []Resource, preserveIDs map[string]struct{}) []Resource {
	if len(resources) == 0 {
		return nil
	}

	normalized := make([]Resource, 0, len(resources))
	for _, resource := range resources {
		normalized = append(normalized, spec.CloneResource(resource, preserveIDs))
	}

	sort.Slice(normalized, func(left, right int) bool {
		return resourceSortKey(spec, normalized[left]) < resourceSortKey(spec, normalized[right])
	})

	return normalized
}

func normalizeRelationshipsForRoundTrip(spec *kcapi.Spec, relationships []RelationshipOperation, indexes map[string]resourceIndex) []RelationshipOperation {
	if len(relationships) == 0 {
		return nil
	}

	normalized := make([]RelationshipOperation, 0, len(relationships))
	for _, relationship := range relationships {
		index := indexes[relationshipRealm(spec, relationship)]
		clone := RelationshipOperation{
			Kind:     strings.TrimSpace(relationship.Kind),
			Delete:   relationship.Delete,
			Method:   strings.ToUpper(strings.TrimSpace(relationship.Method)),
			Template: strings.TrimPrefix(strings.TrimSpace(relationship.Template), "/"),
			Path:     normalizeRelationshipPath(spec, relationship.Path),
		}
		if len(relationship.PathParams) > 0 {
			clone.PathParams = normalizeRelationshipPathParams(spec, relationship, index)
			if clone.Template != "" {
				clone.RebuildPath()
			}
		}
		if len(relationship.Data) > 0 {
			clone.Data = normalizeRelationshipDataForRoundTrip(spec, relationship, index)
		}
		normalized = append(normalized, clone)
	}

	sort.Slice(normalized, func(left, right int) bool {
		leftKey := relationshipSortKey(normalized[left])
		rightKey := relationshipSortKey(normalized[right])
		return leftKey < rightKey
	})

	return normalized
}

func buildResourceIndex(spec *kcapi.Spec, resources []Resource) map[string]resourceIndex {
	indexes := make(map[string]resourceIndex)
	for _, resource := range resources {
		display := strings.TrimSpace(spec.NameOf(resource))
		if display == "" {
			display = strings.TrimSpace(spec.DisplayNameOf(resource))
		}
		if display == "" {
			continue
		}
		realm := strings.TrimSpace(resource.Realm)
		if realm == "" {
			// The realm object names its realm in its own data.
			for field := range spec.RootResource("").Data {
				realm = stringID(resource.Data, field)
			}
		}
		index, exists := indexes[realm]
		if !exists {
			index = resourceIndex{names: make(map[[2]string]string), count: make(map[[2]string]int)}
			indexes[realm] = index
		}
		index.count[[2]string{resource.Type, display}]++
		for _, identifier := range resourceLookupKeys(spec, resource) {
			index.names[[2]string{resource.Type, identifier}] = display
		}
	}
	return indexes
}

// collectReferencedIDs groups inline UUID references by their source realm.
func collectReferencedIDs(spec *kcapi.Spec, resources []Resource) map[string]map[string]struct{} {
	idsByRealm := make(map[string]map[string]struct{})
	for _, r := range resources {
		if r.Key != "" {
			continue
		}
		ids := idsByRealm[r.Realm]
		if ids == nil {
			ids = make(map[string]struct{})
			idsByRealm[r.Realm] = ids
		}
		idFields := spec.IDFields(r.Type)
		for key, value := range r.Data {
			if strings.EqualFold(key, "id") || slices.Contains(idFields, key) {
				continue
			}
			collectReferencedIDsFromValue(value, ids)
		}
	}
	return idsByRealm
}

func collectReferencedIDsFromValue(value interface{}, ids map[string]struct{}) {
	switch typed := value.(type) {
	case string:
		if looksLikeUUID(typed) {
			ids[typed] = struct{}{}
		}
	case map[string]interface{}:
		for _, v := range typed {
			collectReferencedIDsFromValue(v, ids)
		}
	case []interface{}:
		for _, v := range typed {
			collectReferencedIDsFromValue(v, ids)
		}
	}
}

func resourceLookupKeys(spec *kcapi.Spec, resource Resource) []string {
	if resource.Key != "" {
		return []string{resource.Key}
	}
	id := strings.TrimSpace(spec.IdentifierOf(resource))
	dataID := strings.TrimSpace(stringID(resource.Data, "id"))
	if id == "" {
		if dataID != "" {
			return []string{dataID}
		}
		return nil
	}
	if dataID != "" && dataID != id {
		return []string{id, dataID}
	}
	return []string{id}
}

func relationshipRealm(spec *kcapi.Spec, relationship RelationshipOperation) string {
	if realm := relationship.PathParams[spec.RealmParam()]; realm != "" {
		return realm
	}
	realm, _, _ := strings.Cut(normalizeRelationshipPath(spec, relationship.Path), "/")
	return realm
}

func normalizeRelationshipPathParams(spec *kcapi.Spec, relationship RelationshipOperation, index resourceIndex) map[string]string {
	params := maps.Clone(relationship.PathParams)
	if params == nil {
		params = make(map[string]string)
	}
	for key, resourceType := range spec.RelationshipParamTypes(relationship.Kind) {
		resolved := index.lookup(resourceType, relationship.PathParams[key])
		// A name is unique only below one parent (a group). When more than one
		// object of the type has the name in the realm, the id stays.
		if resolved != "" && index.count[[2]string{resourceType, resolved}] <= 1 {
			params[key] = resolved
		}
	}
	return params
}

func normalizeRelationshipDataForRoundTrip(spec *kcapi.Spec, relationship RelationshipOperation, index resourceIndex) json.RawMessage {
	var payload interface{}
	if err := json.Unmarshal(relationship.Data, &payload); err != nil {
		return append(json.RawMessage(nil), relationship.Data...)
	}

	payload = rewriteRelationshipPayloadForRoundTrip(spec, relationship.Kind, payload, index)
	payload = spec.NormalizeValueForRoundTrip(payload, true)

	normalized, err := json.Marshal(payload)
	if err != nil {
		return append(json.RawMessage(nil), relationship.Data...)
	}
	return normalized
}

// rewriteRelationshipPayloadForRoundTrip writes the payload of a relationship
// in the canonical form: names, not ids. The shape of the payload comes from
// the kind of the registry (ADR 0005), not from the name of the kind.
func rewriteRelationshipPayloadForRoundTrip(spec *kcapi.Spec, kindName string, payload interface{}, index resourceIndex) interface{} {
	kind, ok := spec.Registry().ByName(kindName)
	if !ok {
		return payload
	}
	switch typed := payload.(type) {
	case string:
		// The payload is one field of the object ResourceB (the id of a member).
		if resolved := index.lookup(kind.ResourceB, typed); kind.PayloadField != "" && resolved != "" {
			return resolved
		}
	case map[string]interface{}:
		// The payload is an item that names the object ResourceB in
		// ItemParamName or in one of its aliases (a federated identity).
		if kind.ItemParamName == "" {
			return payload
		}
		normalized := maps.Clone(typed)
		value := coalesceString(typed, append([]string{kind.ItemParamName}, kind.ItemParamAliases...)...)
		for _, alias := range kind.ItemParamAliases {
			delete(normalized, alias)
		}
		if resolved := index.lookup(kind.ResourceB, value); resolved != "" {
			value = resolved
		}
		if value != "" {
			normalized[kind.ItemParamName] = value
		}
		return normalized
	case []interface{}:
		// The payload is a list of objects ResourceB (mappings, composites).
		if kind.BulkPayload {
			return normalizeBulkRelationshipPayload(spec, kind.ResourceB, typed, index)
		}
	}
	return payload
}

// normalizeBulkRelationshipPayload keeps the name of each item of a list of
// objects of itemType. The owner rule of the registry for the type says which
// item belongs to an object of an other type (a client role to its client):
// such an item also keeps the field When and gets the name of its owner in
// NameField.
func normalizeBulkRelationshipPayload(spec *kcapi.Spec, itemType string, items []interface{}, index resourceIndex) interface{} {
	owner, _ := spec.OwnerRule(itemType)
	normalized := make([]interface{}, 0, len(items))
	for _, item := range items {
		mapped, ok := item.(map[string]interface{})
		if !ok {
			normalized = append(normalized, item)
			continue
		}

		kept := make(map[string]interface{})
		if name := stringValue(mapped, "name"); name != "" {
			kept["name"] = name
		}
		if owned, _ := mapped[owner.When].(bool); owner.When != "" && owned {
			kept[owner.When] = true
			if resolved := index.lookup(owner.Target, stringValue(mapped, owner.Field)); resolved != "" {
				kept[owner.NameField] = resolved
			} else if name := stringValue(mapped, owner.NameField); name != "" {
				// A payload that is already canonical keeps the name of its owner.
				kept[owner.NameField] = name
			}
		}
		if len(kept) == 0 {
			normalized = append(normalized, mapped)
			continue
		}
		normalized = append(normalized, kept)
	}
	return normalized
}

func resourceSortKey(spec *kcapi.Spec, resource Resource) string {
	encoded, _ := json.Marshal(resource.Data)
	return strings.Join([]string{resource.Type, resource.Realm, resource.Collection, spec.NameOf(resource), spec.DisplayNameOf(resource), string(encoded)}, "|")
}

func roundTripResourceKey(spec *kcapi.Spec, resource Resource) string {
	name := strings.TrimSpace(spec.NameOf(resource))
	if name == "" {
		name = strings.TrimSpace(spec.DisplayNameOf(resource))
	}
	return strings.Join([]string{resource.Type, resource.ParentType, resource.Collection, strings.TrimSpace(resource.Realm), name}, "|")
}

func relationshipSortKey(relationship RelationshipOperation) string {
	return strings.Join([]string{relationship.Kind, relationship.Method, relationship.Path, string(relationship.Data)}, "|")
}

func coalesceString(m map[string]interface{}, keys ...string) string {
	for _, key := range keys {
		if v := stringValue(m, key); v != "" {
			return v
		}
	}
	return ""
}

func stringValue(m map[string]interface{}, key string) string {
	if s, ok := m[key].(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func (i resourceIndex) lookup(resourceType, identifier string) string {
	return i.names[[2]string{resourceType, strings.TrimSpace(identifier)}]
}

func isMapSubset(expected, actual map[string]any, unordered []string) bool {
	if len(expected) == 0 {
		return len(actual) == 0
	}
	for key, value := range expected {
		other, ok := actual[key]
		if !ok || !isValueSubset(value, other, slices.Contains(unordered, key)) {
			return false
		}
	}
	return true
}

func isValueSubset(expected interface{}, actual interface{}, unordered bool) bool {
	// An export writes an empty object as null: a null, an empty object and an
	// empty list are the same value.
	if isBlank(expected) {
		return isBlank(actual)
	}
	switch expectedTyped := expected.(type) {
	case map[string]interface{}:
		actualTyped, ok := actual.(map[string]interface{})
		return ok && isMapSubset(expectedTyped, actualTyped, nil)
	case []interface{}:
		actualTyped, ok := actual.([]interface{})
		if !ok || len(actualTyped) < len(expectedTyped) {
			return false
		}
		// Both sets are sorted. Extra server values may precede a match.
		for _, value := range expectedTyped {
			for len(actualTyped) > 0 && !isValueSubset(value, actualTyped[0], false) {
				if !unordered {
					return false
				}
				actualTyped = actualTyped[1:]
			}
			if len(actualTyped) == 0 {
				return false
			}
			actualTyped = actualTyped[1:]
		}
		return true
	default:
		return sameScalar(expected, actual)
	}
}

// sortedStrings returns the items of a list of strings in sorted order. The
// second value is false when an item is not a string.
func sortedStrings(list []interface{}) ([]string, bool) {
	sorted := make([]string, 0, len(list))
	for _, item := range list {
		text, ok := item.(string)
		if !ok {
			return nil, false
		}
		sorted = append(sorted, text)
	}
	slices.Sort(sorted)
	return sorted, true
}

// isBlank reports whether value is null, an empty object or an empty list.
func isBlank(value interface{}) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case map[string]interface{}:
		return len(typed) == 0
	case []interface{}:
		return len(typed) == 0
	}
	return false
}

func countRelationships(relationships []RelationshipOperation) map[string]int {
	counts := make(map[string]int, len(relationships))
	for _, relationship := range relationships {
		counts[relationshipSortKey(relationship)]++
	}
	return counts
}

func normalizeRelationshipPath(spec *kcapi.Spec, path string) string {
	return spec.NormalizeRelationshipPath(path)
}

func collectManifestFiles(paths []string) ([]string, error) {
	var files []string
	for _, input := range paths {
		info, err := os.Stat(input)
		if err != nil {
			return nil, err
		}

		if info.IsDir() {
			if err := filepath.WalkDir(input, func(path string, d fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				if !d.IsDir() && supportedManifestPath(path) {
					files = append(files, path)
				}
				return nil
			}); err != nil {
				return nil, err
			}
			continue
		}

		if !supportedManifestPath(input) {
			return nil, fmt.Errorf("%s: unsupported manifest file extension (supported: .json, .yaml, .yml)", input)
		}
		files = append(files, input)
	}

	// A directory with no supported file is a wrong input, not an empty
	// manifest: an explicit empty export is a file.
	if len(files) == 0 {
		return nil, fmt.Errorf("%s: no manifest files found (supported: .json, .yaml, .yml)", strings.Join(paths, ", "))
	}

	sort.Strings(files)
	return files, nil
}

func supportedManifestPath(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".json" || ext == ".yaml" || ext == ".yml"
}

type resourceParser func([]byte) ([]Resource, bool, string, error)

type resourceParserAttempt struct {
	name   string
	parser resourceParser
}

func tryEnvelope(spec *kcapi.Spec, data []byte, unmarshal unmarshalFunc) ([]Resource, []RelationshipOperation, bool, string, error) {
	// Pointers tell a present empty array, as fetch writes for an empty
	// selection, from a missing key.
	var envelope struct {
		Resources     *[]Resource              `json:"resources"`
		Relationships *[]RelationshipOperation `json:"relationships"`
	}
	if err := unmarshal(data, &envelope); err != nil {
		return nil, nil, false, err.Error(), nil
	}
	if envelope.Resources == nil && envelope.Relationships == nil {
		return nil, nil, false, "missing 'resources' or 'relationships' key", nil
	}
	var resources []Resource
	if envelope.Resources != nil {
		resources = *envelope.Resources
	}
	var relationships []RelationshipOperation
	if envelope.Relationships != nil {
		relationships = *envelope.Relationships
	}
	for i := range relationships {
		relationships[i].Path = normalizeRelationshipPath(spec, relationships[i].Path)
	}
	return resources, relationships, true, "", nil
}

func parseManifestData(spec *kcapi.Spec, data []byte) ([]Resource, []RelationshipOperation, error) {
	trimmed := strings.TrimSpace(string(data))
	var reasons []string

	if strings.HasPrefix(trimmed, "{") {
		resources, relationships, ok, reason, err := tryEnvelope(spec, data, json.Unmarshal)
		if err != nil {
			return nil, nil, err
		}
		if ok {
			return resources, relationships, nil
		}
		if reason != "" {
			reasons = append(reasons, "JSON envelope: "+reason)
		}

		relationshipManifest, ok, err := ParseRelationshipManifest(spec, []byte(trimmed))
		if err != nil {
			return nil, nil, fmt.Errorf("relationship manifest: %w", err)
		}
		if ok {
			return nil, relationshipManifest.Relationships, nil
		}
		reasons = append(reasons, "relationship manifest: missing 'relationships' key")
	}

	if !strings.HasPrefix(trimmed, "{") {
		resources, relationships, ok, reason, err := tryEnvelope(spec, data, yaml.Unmarshal)
		if err != nil {
			return nil, nil, err
		}
		if ok {
			return resources, relationships, nil
		}
		if reason != "" {
			reasons = append(reasons, "YAML envelope: "+reason)
		}
	}

	for _, attempt := range resourceParsers() {
		resources, ok, reason, err := attempt.parser(data)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", attempt.name, err)
		}
		if ok {
			return resources, nil, nil
		}
		if reason != "" {
			reasons = append(reasons, attempt.name+": "+reason)
		}
	}

	return nil, nil, fmt.Errorf("unsupported manifest format; attempted the following parsers:\n- %s", strings.Join(reasons, "\n- "))
}

func resourceParsers() []resourceParserAttempt {
	unmarshalers := []struct {
		name string
		fn   unmarshalFunc
	}{
		{"JSON", json.Unmarshal},
		{"YAML", yaml.Unmarshal},
	}

	parsers := make([]resourceParserAttempt, 0, len(unmarshalers)*2)
	for _, unmarshaler := range unmarshalers {
		fn := unmarshaler.fn
		parsers = append(parsers,
			resourceParserAttempt{name: unmarshaler.name + " resource list", parser: func(data []byte) ([]Resource, bool, string, error) {
				return parseResourceList(data, fn)
			}},
			resourceParserAttempt{name: unmarshaler.name + " single resource", parser: func(data []byte) ([]Resource, bool, string, error) {
				return parseSingleResource(data, fn)
			}},
		)
	}
	return parsers
}
