package kcapi

import (
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
)

// Derive the inventory from the OpenAPI document, not the resolver. A
// single-object write names the object it changes. Otherwise use the
// returned object (or list item). Bulk action items must have a contract
// but their action is not a second create endpoint for the item type.
type inventoryContent struct {
	Content map[string]struct {
		Schema struct {
			Ref   string `json:"$ref"`
			Items struct {
				Ref string `json:"$ref"`
			}
		}
	}
}

func inventorySchema(raw json.RawMessage) (object, bulk string, err error) {
	var op struct {
		RequestBody inventoryContent
		Responses   map[string]inventoryContent
	}
	if err = json.Unmarshal(raw, &op); err != nil {
		return
	}
	for _, media := range op.RequestBody.Content {
		if media.Schema.Ref != "" {
			return strings.TrimPrefix(media.Schema.Ref, "#/components/schemas/"), "", nil
		}
		bulk = strings.TrimPrefix(media.Schema.Items.Ref, "#/components/schemas/")
	}
	for status, response := range op.Responses {
		if !strings.HasPrefix(status, "2") {
			continue
		}
		for _, media := range response.Content {
			ref := media.Schema.Ref
			if ref == "" {
				ref = media.Schema.Items.Ref
			}
			if ref != "" {
				return strings.TrimPrefix(ref, "#/components/schemas/"), bulk, nil
			}
		}
	}
	return "", bulk, nil
}

// ADR 0004: each resource of the spec has a contract. The resources are the
// collection segments of the raw spec paths (the last literal segment of a
// path), not the contracts. Each operation that the spec declares on a
// segment must be in the contract of a resource type. An operation that has
// no contract is in the test output with the cause, and the test fails. A
// write operation of a type with no schema and no GET is an action (C1): it
// is in the test output, it is an operation of the spec, and Invoke reaches it.
func TestConformance_EverySpecResourceHasAContract(t *testing.T) {
	raw, err := os.ReadFile(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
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
	schemas := make(map[string]bool)
	for resourceType, contract := range contracts {
		schemas[contract.SchemaName] = true
		for method, operations := range contract.AllOperations {
			for _, operation := range operations {
				key := method + " " + operation.Path
				contractTypes[key] = append(contractTypes[key], resourceType)
			}
		}
	}

	methods := []string{"get", "put", "post", "delete", "patch", "head", "options", "trace"}
	typesBySegment := make(map[string]map[string]struct{})
	operations := 0
	var actions, missing []string
	for path, item := range doc.Paths {
		parts := strings.Split(path, "/")
		segment := path
		for _, part := range parts {
			if part != "" && !strings.HasPrefix(part, "{") {
				segment = part
			}
		}
		if typesBySegment[segment] == nil {
			typesBySegment[segment] = make(map[string]struct{})
		}
		for _, verb := range methods {
			rawOperation, ok := item[verb]
			if !ok {
				continue
			}
			method := strings.ToUpper(verb)
			operations++
			key := method + " " + path
			types := contractTypes[key]
			object, bulk, err := inventorySchema(rawOperation)
			require.NoError(t, err, "%s", key)
			if bulk != "" && !schemas[bulk] {
				missing = append(missing, key+": no contract for bulk item "+bulk)
			}
			if object != "" && !slices.ContainsFunc(types, func(name string) bool { return contracts[name].SchemaName == object }) {
				missing = append(missing, key+": no contract for declared schema "+object)
				continue
			}
			for _, resourceType := range types {
				typesBySegment[segment][resourceType] = struct{}{}
			}
			switch {
			case len(types) == 0 && item["get"] == nil:
				_, err := spec.OperationContract(path, method)
				if err != nil {
					missing = append(missing, key+": no operation contract: "+err.Error())
					continue
				}
				actions = append(actions, key)
			case len(types) == 0:
				missing = append(missing, method+" "+path+": no resource type has this operation in its contract")
			}
		}
	}

	slices.Sort(actions)
	for _, path := range actions {
		t.Logf("%s: action with no GET or single-object schema; has operation contract", path)
	}
	t.Logf("raw inventory: %d paths, %d operations, %d actions, %d resource contracts, %d missing", len(doc.Paths), operations, len(actions), len(contracts), len(missing))
	for _, segment := range slices.Sorted(maps.Keys(typesBySegment)) {
		t.Logf("%s -> %v", segment, slices.Sorted(maps.Keys(typesBySegment[segment])))
	}
	slices.Sort(missing)
	for _, line := range missing {
		t.Error(line)
	}
}
