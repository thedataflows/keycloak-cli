// Helpers for the volatile and write-only field sets of a spec (knowledge.go).

package kcapi

import "strings"

type volatileFields map[string]struct{}

func (fields volatileFields) isVolatile(name string) bool {
	_, ok := fields[strings.ToLower(strings.TrimSpace(name))]
	return ok
}

func volatileFieldSet(names []string) volatileFields {
	fields := volatileFields{"internalid": {}}
	for _, name := range names {
		fields[strings.ToLower(name)] = struct{}{}
	}
	return fields
}

func (k *knowledge) volatileFor(resourceType string) volatileFields {
	if fields, ok := k.volatileByType[resourceType]; ok {
		return fields
	}
	return k.volatileByType[""]
}

func deleteWriteOnlyFields(data map[string]interface{}, fields map[string]struct{}) {
	for field := range fields {
		delete(data, field)
	}
	for key, value := range data {
		if isUserKeyMap(key) {
			continue
		}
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
