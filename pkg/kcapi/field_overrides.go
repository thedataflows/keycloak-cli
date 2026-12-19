// Package-level volatile/write-only field state and the round-trip strip
// helpers, moved verbatim from pkg/manifest/manifest.go so that pkg/kcapi owns
// the mutable state (a manifest-side snapshot copy would go stale on reinstall).
// CloneResource and NormalizeValueForRoundTrip are exported (renamed from
// cloneResource / normalizeValueForRoundTrip) because pkg/manifest's remaining
// round-trip paths read them across the package boundary.

package kcapi

import (
	"sort"
	"strings"
)

// volatileRoundTripFields is the set of volatile field names in use: the
// names of the volatile table of the registry (identity.go), in lower case.
var volatileRoundTripFields = mergedVolatileFields(volatileFieldMap())

// baseVolatileFields are the volatile names that no per-type list supplies.
// InstallVolatileFields adds the per-type names to this base, so a name that
// an override removed from every type is no longer volatile.
var baseVolatileFields = []string{"internalid"}

// writeOnlyResourceFields is the write-only table of the registry in use.
var writeOnlyResourceFields = writeOnlyFieldMap()

// InstallVolatileFields replaces the global set of volatile round-trip field
// names. It is used by the catalog package after loading field overrides.
func InstallVolatileFields(fields map[string]map[string]struct{}) {
	volatileRoundTripFields = mergedVolatileFields(fields)
}

func mergedVolatileFields(fields map[string]map[string]struct{}) map[string]struct{} {
	merged := make(map[string]struct{})
	for _, name := range baseVolatileFields {
		merged[name] = struct{}{}
	}
	for _, set := range fields {
		for name := range set {
			merged[strings.ToLower(name)] = struct{}{}
		}
	}
	return merged
}

// InstallWriteOnlyFields replaces the per-resource-type write-only field sets.
// It is used by the catalog package after loading field overrides.
func InstallWriteOnlyFields(fields map[string]map[string]struct{}) {
	writeOnlyResourceFields = fields
}

// StripVolatileFields returns a copy of the resource with server-managed and
// write-only fields removed, suitable for validation before apply.
func StripVolatileFields(resource Resource) Resource {
	return CloneResource(resource, nil)
}

// CloneResource returns a copy of the resource with server-managed and volatile
// fields removed. Volatile fields are removed at every depth of the data,
// but not in the user-data maps under the keys attributes and config.
// If preserveIDs is non-nil, any resource whose "id" appears in
// the set keeps its id so that inline references from other resources can be
// remapped during apply.
func CloneResource(resource Resource, preserveIDs map[string]struct{}) Resource {
	clone := Resource{
		Type:       resource.Type,
		Realm:      strings.TrimSpace(resource.Realm),
		Delete:     resource.Delete,
		ParentType: resource.ParentType,
	}
	if len(resource.Data) > 0 {
		clone.Data = normalizeMapForRoundTrip(resource.Data, true, false)
	}
	if clone.Realm == "" {
		clone.Realm = rawStringField(clone.Data, "realm")
	}
	if clone.Data != nil {
		if fields, ok := writeOnlyResourceFields[clone.Type]; ok {
			deleteWriteOnlyFields(clone.Data, fields)
		}
		if preserveIDs != nil {
			if id := rawStringField(resource.Data, "id"); id != "" {
				if _, ok := preserveIDs[id]; ok {
					clone.Data["id"] = id
				}
			}
		}
	}
	return clone
}

func deleteWriteOnlyFields(data map[string]interface{}, fields map[string]struct{}) {
	for field := range fields {
		delete(data, field)
	}
	for _, value := range data {
		switch typed := value.(type) {
		case map[string]interface{}:
			deleteWriteOnlyFields(typed, fields)
		case []interface{}:
			for _, item := range typed {
				if m, ok := item.(map[string]interface{}); ok {
					deleteWriteOnlyFields(m, fields)
				}
			}
		}
	}
}

func normalizeMapForRoundTrip(values map[string]interface{}, stripVolatile, sortLists bool) map[string]interface{} {
	if len(values) == 0 {
		return nil
	}

	result := make(map[string]interface{}, len(values))
	for key, value := range values {
		if stripVolatile && isVolatileField(key) {
			continue
		}
		// attributes and config hold user data: a volatile name in them stays.
		result[key] = normalizeValue(value, stripVolatile && key != "attributes" && key != "config", sortLists)
	}
	return result
}

func isVolatileField(name string) bool {
	_, ok := volatileRoundTripFields[strings.ToLower(strings.TrimSpace(name))]
	return ok
}

// NormalizeValueForRoundTrip recursively normalizes a parsed JSON value,
// optionally stripping volatile fields; exported for pkg/manifest's
// relationship round-trip path (renamed from normalizeValueForRoundTrip).
func NormalizeValueForRoundTrip(value interface{}, stripVolatile bool) interface{} {
	return normalizeValue(value, stripVolatile, true)
}

// WithoutVolatileFields returns a copy of a parsed JSON value with no
// volatile field. Each list keeps its order: an update writes the order.
func WithoutVolatileFields(value interface{}) interface{} {
	return normalizeValue(value, true, false)
}

func normalizeValue(value interface{}, stripVolatile, sortLists bool) interface{} {
	switch typed := value.(type) {
	case map[string]interface{}:
		return normalizeMapForRoundTrip(typed, stripVolatile, sortLists)
	case []interface{}:
		normalized := make([]interface{}, len(typed))
		canSort := sortLists
		for idx, item := range typed {
			normalized[idx] = normalizeValue(item, stripVolatile, sortLists)
			if _, ok := sortIdentity(normalized[idx]); !ok {
				canSort = false
			}
		}
		if canSort {
			// The key is read from the element: the sort moves the elements.
			sort.SliceStable(normalized, func(left, right int) bool {
				leftKey, _ := sortIdentity(normalized[left])
				rightKey, _ := sortIdentity(normalized[right])
				return leftKey < rightKey
			})
		}
		return normalized
	default:
		return value
	}
}

// listSortKeys are the fields that give the order of a list of objects: the
// first one that an object has is its sort key. The sortKeys list of
// field-overrides.yaml replaces them.
var listSortKeys = []string{"name", "username", "clientId", "alias", "realm", "provider", "identityProvider", "path", "type"}

func sortIdentity(value interface{}) (string, bool) {
	mapped, ok := value.(map[string]interface{})
	if !ok {
		return "", false
	}
	for _, key := range listSortKeys {
		if s, ok := mapped[key].(string); ok && strings.TrimSpace(s) != "" {
			return key + ":" + strings.TrimSpace(s), true
		}
	}
	return "", false
}
