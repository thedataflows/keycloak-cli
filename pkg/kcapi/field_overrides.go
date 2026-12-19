// The volatile and write-only field sets of the last load. The Spec methods
// (StripVolatileFields, CloneResource, NormalizeValueForRoundTrip) use them
// through the knowledge of the spec (knowledge.go).

package kcapi

import (
	"strings"
)

// volatileRoundTripFields is the set of volatile field names in use: the
// names of the volatile table of the registry (identity.go), in lower case.
var volatileRoundTripFields = mergedVolatileFields(fieldSets(defaultVolatileFields))

// baseVolatileFields are the volatile names that no per-type list supplies.
// InstallVolatileFields adds the per-type names to this base, so a name that
// an override removed from every type is no longer volatile.
var baseVolatileFields = []string{"internalid"}

// writeOnlyResourceFields is the write-only table of the registry in use.
var writeOnlyResourceFields = fieldSets(defaultWriteOnlyFields)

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
