// Helpers for the volatile and write-only field sets of a spec (knowledge.go).

package kcapi

import (
	"strings"
)

// baseVolatileFields are the volatile names that no per-type list supplies.
// The per-type names are added to this base, so a name that an override
// removed from every type is no longer volatile.
var baseVolatileFields = []string{"internalid"}

// mergedVolatileFields returns the set of the volatile field names of all
// types, in lower case.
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
