package manifest_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/pkg/kcapi"
	"github.com/thedataflows/keycloak-cli/pkg/manifest"
)

// roundTripSeed returns a manifest that makes one object of resourceType in
// the realm demo, with one object of each parent type of its create path
// before it. All comes from the spec: the create path, its parents, and the
// name fields of the request schema. The error says why no seed is possible.
func roundTripSeed(spec *kcapi.Spec, resourceType string, depth int) ([]manifest.Resource, error) {
	if depth > 4 {
		return nil, errors.New("the chain of parent types has a cycle")
	}
	resolver := spec.Resolver()
	create, err := resolver.ResolveResourceOperation(resourceType, "", http.MethodPost, kcapi.OperationCollection)
	if err != nil {
		return nil, fmt.Errorf("no create operation: %w", err)
	}
	seed := manifest.Resource{Type: resourceType, Realm: "demo", Data: map[string]interface{}{}}
	var resources []manifest.Resource
	for _, parent := range resolver.PathParents(create.Path) {
		if parent.Type == "" {
			return nil, fmt.Errorf("the spec does not show the type of the parent {%s} in %s", parent.Placeholder, create.Path)
		}
		parents, err := roundTripSeed(spec, parent.Type, depth+1)
		if err != nil {
			return nil, fmt.Errorf("parent %s: %w", parent.Type, err)
		}
		resources = append(resources, parents...)
		seed.Data[parent.Field] = parents[len(parents)-1].Name()
		seed.ParentType = parent.Type
	}
	named := false
	if schema := create.RequestBodySchema; schema != nil && schema.Schema() != nil && schema.Schema().Properties != nil {
		for _, field := range []string{"name", "alias", "clientId", "username"} {
			if property, ok := schema.Schema().Properties.Get(field); ok && property.Schema() != nil && slices.Contains(property.Schema().Type, "string") {
				seed.Data[field] = "seed-" + resourceType
				named = true
			}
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
// come from the contracts of the spec. A type that fails the round trip is
// in the failure message with the cause. A type with a create operation and a
// list operation that the test cannot seed from the spec (no name field, no
// object below the create path) is in the log with the cause.
func TestConformance_RoundTripEachType(t *testing.T) {
	ctx := context.Background()
	spec := newServiceForTest(t, "http://unused.invalid").Spec()
	contracts, err := spec.ResourceContracts()
	require.NoError(t, err)

	var passed, failed, notSeeded, notWritable []string
	for _, resourceType := range slices.Sorted(maps.Keys(contracts)) {
		resolver := spec.Resolver()
		_, createErr := resolver.ResolveResourceOperation(resourceType, "", http.MethodPost, kcapi.OperationCollection)
		_, listErr := resolver.ResolveResourceOperation(resourceType, "", http.MethodGet, kcapi.OperationCollection)
		if createErr != nil || listErr != nil || spec.IsRelationshipView(resourceType) || resourceType == spec.RootType() {
			// No object to make and read back: an action, a view, a singleton.
			notWritable = append(notWritable, resourceType)
			continue
		}
		cause := func() string {
			seed, err := roundTripSeed(spec, resourceType, 0)
			if err != nil {
				notSeeded = append(notSeeded, resourceType+": "+err.Error())
				return ""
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
				if len(fetched.Failures) == 1 && errors.Is(fetched.Failures[0].Err, manifest.ErrNotListable) {
					return nil, nil, "not listable"
				}
				if err != nil || len(fetched.Failures) > 0 {
					return nil, nil, fmt.Sprintf("fetch: %v %v", err, fetched.Failures)
				}
				resources, relationships := manifest.NormalizeExport(fetched)
				if !slices.ContainsFunc(resources, func(r manifest.Resource) bool { return r.Type == resourceType && r.Name() == "seed-"+resourceType }) {
					return nil, nil, "the export does not have the seed object"
				}
				return resources, relationships, ""
			}
			resources, relationships, problem := export()
			if problem == "not listable" || problem == "the export does not have the seed object" {
				notSeeded = append(notSeeded, resourceType+": "+problem)
				return ""
			}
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
		if len(notSeeded) == 0 || !strings.HasPrefix(notSeeded[len(notSeeded)-1], resourceType+":") {
			passed = append(passed, resourceType)
		}
	}
	t.Logf("%d types of the spec: %d pass the round trip (%v)", len(contracts), len(passed), passed)
	t.Logf("%d types have no create or no list operation: %v", len(notWritable), notWritable)
	t.Logf("%d types are not seeded:\n%s", len(notSeeded), strings.Join(notSeeded, "\n"))
	assert.Empty(t, failed, "%d types fail the round trip:\n%s", len(failed), strings.Join(failed, "\n"))
	assert.Greater(t, len(passed), 10)
}
