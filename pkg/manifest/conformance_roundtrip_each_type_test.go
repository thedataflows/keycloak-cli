package manifest_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	v3 "github.com/pb33f/libopenapi/datamodel/high/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/pkg/kcapi"
	"github.com/thedataflows/keycloak-cli/pkg/manifest"
)

// roundTripSpecReason returns why the spec gives no way to make one object
// of the type and to read it back in a list, or "" when the spec gives a way.
// Each reason is a fact of the spec (or of the registry for a view): no
// reason comes from a list of type names. methods has the methods of each
// spec path.
func roundTripSpecReason(spec *kcapi.Spec, methods map[string]map[string]bool, resourceType string, depth int) string {
	resolver := spec.Resolver()
	switch {
	case depth > 4:
		return "the chain of parent types has a cycle"
	case resourceType == spec.RootType():
		return "the root type: the realm that holds the objects"
	case spec.IsRelationshipView(resourceType):
		return "a relationship view of the registry: it is written as a relationship"
	}
	create, err := resolver.ResolveResourceOperation(resourceType, "", http.MethodPost, kcapi.OperationCollection)
	if err != nil {
		return "no create operation"
	}
	if _, err := resolver.ResolveResourceOperation(resourceType, "", http.MethodGet, kcapi.OperationCollection); err != nil {
		return "no list operation"
	}
	hasItemPath := false
	for path := range methods {
		if rest, below := strings.CutPrefix(path, create.Path+"/"); below && strings.HasPrefix(rest, "{") && !strings.Contains(rest, "/") {
			hasItemPath = true
		}
	}
	switch {
	case !hasItemPath:
		return "no create operation of an object: the POST path " + create.Path + " has no item path below it"
	case !methods[create.Path][http.MethodGet]:
		return "no list operation on the create path " + create.Path
	case create.RequestBodySchema == nil || create.RequestBodySchema.Schema() == nil || create.RequestBodySchema.Schema().Properties == nil:
		return "the create body of " + create.Path + " is not an object"
	}
	for _, parent := range resolver.PathParents(create.Path) {
		if parent.Type == "" {
			return "the spec does not show the type of the parent {" + parent.Placeholder + "} of " + create.Path
		}
		if reason := roundTripSpecReason(spec, methods, parent.Type, depth+1); reason != "" && parent.Type != spec.RootType() {
			return "parent " + parent.Type + ": " + reason
		}
	}
	return ""
}

// roundTripSeed returns a manifest that makes one object of resourceType in
// the realm demo, with one object of each parent type of its create path
// before it. All comes from the spec: the create path, its parents, and the
// name fields of the request schema. The error says why no seed is possible.
func roundTripSeed(spec *kcapi.Spec, resourceType string) ([]manifest.Resource, error) {
	resolver := spec.Resolver()
	create, err := resolver.ResolveResourceOperation(resourceType, "", http.MethodPost, kcapi.OperationCollection)
	if err != nil {
		return nil, fmt.Errorf("no create operation: %w", err)
	}
	seed := manifest.Resource{Type: resourceType, Realm: "demo", Data: map[string]interface{}{}}
	var resources []manifest.Resource
	for _, parent := range resolver.PathParents(create.Path) {
		parents, err := roundTripSeed(spec, parent.Type)
		if err != nil {
			return nil, fmt.Errorf("parent %s: %w", parent.Type, err)
		}
		resources = append(resources, parents...)
		seed.Data[parent.Field] = spec.NameOf(parents[len(parents)-1])
		seed.ParentType = parent.Type
	}
	named := false
	for _, field := range []string{"name", "alias", "clientId", "username"} {
		if property, ok := create.RequestBodySchema.Schema().Properties.Get(field); ok && property.Schema() != nil && slices.Contains(property.Schema().Type, "string") {
			seed.Data[field] = "seed-" + resourceType
			named = true
		}
	}
	if !named {
		return nil, fmt.Errorf("the request schema of %s has no name field", create.Path)
	}
	return append(resources, seed), nil
}

// TestConformance_RoundTripEachType is the compliance check of ADR 0003 for
// each object type of the spec: fetch of the type alone, apply of the
// canonical export on its server, fetch again. The apply creates nothing,
// fails nothing and sends no write, and the two exports are equal. The types
// come from the contracts of the spec, not from a list. Each type is in one
// of two groups: the spec gives no way to make an object and to list it
// (the reason is a fact of the spec, see roundTripSpecReason), or the type
// passes the round trip. A type in neither group fails the test: this is
// also the guard for a type that passed before and stops passing.
func TestConformance_RoundTripEachType(t *testing.T) {
	ctx := context.Background()
	spec := bundledSpec(t)
	contracts, err := spec.ResourceContracts()
	require.NoError(t, err)
	methods := map[string]map[string]bool{}
	spec.ForEachOperation(func(path, method string, _ *v3.Operation, _ *v3.PathItem) {
		if methods[path] == nil {
			methods[path] = map[string]bool{}
		}
		methods[path][strings.ToUpper(method)] = true
	})

	var passed, failed, noWay []string
	for _, resourceType := range slices.Sorted(maps.Keys(contracts)) {
		if reason := roundTripSpecReason(spec, methods, resourceType, 0); reason != "" {
			noWay = append(noWay, resourceType+": "+reason)
			continue
		}
		cause := func() string {
			seed, err := roundTripSeed(spec, resourceType)
			if err != nil {
				return "no seed: " + err.Error()
			}
			fk := newFakeKeycloak(t)
			fk.Seed("POST", "/admin/realms", map[string]interface{}{"realm": "demo"})
			service := newServiceForTest(t, fk.URL())
			seeded, err := service.Apply(ctx, seed, nil, manifest.ApplyOptions{ContinueOnError: true})
			if err != nil || seeded.Failed > 0 {
				return fmt.Sprintf("the seed is not applied: %v %v", err, conformanceFailures(seeded))
			}
			export := func() ([]manifest.Resource, []manifest.RelationshipOperation, string) {
				fetched, err := service.Fetch(ctx, manifest.FetchQuery{Realm: "demo", Resources: resourceType, FullRepresentation: true, IncludeRelationships: true})
				if err != nil || len(fetched.Failures) > 0 {
					return nil, nil, fmt.Sprintf("fetch: %v %v", err, fetched.Failures)
				}
				resources, relationships := manifest.NormalizeExport(fetched)
				if !slices.ContainsFunc(resources, func(r manifest.Resource) bool {
					return r.Type == resourceType && spec.NameOf(r) == "seed-"+resourceType
				}) {
					return nil, nil, "the export does not have the seed object"
				}
				return resources, relationships, ""
			}
			resources, relationships, problem := export()
			if problem != "" {
				return problem
			}
			first, err := json.Marshal(map[string]interface{}{"resources": resources, "relationships": relationships})
			require.NoError(t, err)
			before := fk.Snapshot()
			fk.ResetRequests()
			report, err := service.Apply(ctx, resources, relationships, manifest.ApplyOptions{ContinueOnError: true})
			switch {
			case err != nil || report.Failed > 0:
				return fmt.Sprintf("apply rejects the export: %v %v", err, conformanceFailures(report))
			case conformanceActions(report)["created"] > 0 || len(fk.Writes()) > 0 || before != fk.Snapshot():
				return fmt.Sprintf("the import of the export changes its server: %v %v", conformanceActions(report), fk.Writes())
			}
			resources, relationships, problem = export()
			if problem != "" {
				return "second " + problem
			}
			second, err := json.Marshal(map[string]interface{}{"resources": resources, "relationships": relationships})
			require.NoError(t, err)
			if string(first) != string(second) {
				return "the two exports are not equal"
			}
			return ""
		}()
		if cause != "" {
			failed = append(failed, resourceType+": "+strings.ReplaceAll(cause, "\n", " "))
			continue
		}
		passed = append(passed, resourceType)
	}
	t.Logf("%d types of the spec: %d pass the round trip (%v)", len(contracts), len(passed), passed)
	t.Logf("%d types: the spec gives no way to make an object and to list it:\n%s", len(noWay), strings.Join(noWay, "\n"))
	assert.Empty(t, failed, "%d types have a create and a list operation in the spec and fail the round trip:\n%s", len(failed), strings.Join(failed, "\n"))

	// The types that pass, in sorted order, are equal to the golden file of
	// this spec version: a type that stops passing, and a type that a change
	// of the rules in roundTripSpecReason moves to the other group, fail here.
	golden := filepath.Join("testdata", "roundtrip-types-"+os.Getenv("KEYCLOAK_VERSION")+".txt")
	want, err := os.ReadFile(golden)
	require.NoError(t, err, "no golden file for this spec version: write the sorted names of the types that pass, one in each line, to %s", golden)
	assert.Equal(t, strings.Fields(string(want)), passed, "the types that pass the round trip are not the types of %s", golden)
}
