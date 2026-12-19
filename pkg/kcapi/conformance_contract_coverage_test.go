package kcapi

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// ADR 0004: each resource of the spec has a contract. The resources are the
// collection segments of the raw spec paths (the last literal segment of a
// path), not the contracts. Each operation that the spec declares on a
// segment must be in the contract of a resource type. An operation that has
// no contract is in the test output with the cause, and the test fails. A
// write operation of a type with no schema and no GET is an action (C1): it
// is in the test output, it is an operation of the spec, and Invoke reaches it.
func TestConformance_EverySpecResourceHasAContract(t *testing.T) {
	raw := realSpecBytes(t)
	var doc struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	require.NoError(t, json.Unmarshal(raw, &doc))
	require.NotEmpty(t, doc.Paths)
	spec, err := NewSpecFromBytes(raw)
	require.NoError(t, err)
	contracts, err := spec.ResourceContracts()
	require.NoError(t, err)

	contractTypes := make(map[string][]string) // "METHOD path" -> resource types
	for resourceType, contract := range contracts {
		for method, operations := range contract.AllOperations {
			for _, operation := range operations {
				key := method + " " + operation.Path
				contractTypes[key] = append(contractTypes[key], resourceType)
			}
		}
	}

	methods := []string{"get", "put", "post", "delete", "patch", "head", "options"}
	typesBySegment := make(map[string]map[string]struct{})
	var actions, missing []string
	for path, item := range doc.Paths {
		parts := strings.Split(path, "/")
		segment := parts[slices.IndexFunc(parts, func(part string) bool { return part != "" })]
		for _, part := range parts {
			if part != "" && !isPathPlaceholderSegment(part) {
				segment = part
			}
		}
		if typesBySegment[segment] == nil {
			typesBySegment[segment] = make(map[string]struct{})
		}
		var declared []string
		for _, method := range methods {
			if _, ok := item[method]; ok {
				declared = append(declared, strings.ToUpper(method))
			}
		}
		for _, method := range declared {
			types := contractTypes[method+" "+path]
			for _, resourceType := range types {
				typesBySegment[segment][resourceType] = struct{}{}
			}
			switch {
			case len(types) == 0 && method != "GET":
				_, err := spec.OperationContract(path, method)
				require.NoError(t, err, "%s %s", method, path)
				actions = append(actions, method+" "+path)
			case len(types) == 0:
				missing = append(missing, method+" "+path+": no resource type has this operation in its contract")
			}
		}
	}

	slices.Sort(actions)
	for _, path := range actions {
		t.Logf("%s: action, reachable through Invoke", path)
	}
	for _, segment := range slices.Sorted(maps.Keys(typesBySegment)) {
		t.Logf("%s -> %v", segment, slices.Sorted(maps.Keys(typesBySegment[segment])))
	}
	slices.Sort(missing)
	for _, line := range missing {
		t.Error(line)
	}
}
