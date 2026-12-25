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
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// Check whether the schema supplies a collection creation fixture. The
// inventory below also checks every type that needs a different fixture.
func roundTripSpecReason(spec *kcapi.Spec, methods map[string]map[string]bool, resourceType string, ancestors []string) string {
	resolver := spec.Resolver()
	switch {
	case slices.Contains(ancestors, resourceType):
		return "parent cycle: " + strings.Join(append(ancestors, resourceType), " -> ")
	case resourceType == spec.RootType():
		return "root: replayed by TestADR3MixedSubsetsOnEmptyServer"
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
	switch {
	case !methods[create.Path][http.MethodGet]:
		return "no list operation on the create path " + create.Path
	case create.RequestBodySchema == nil || create.RequestBodySchema.Schema() == nil || create.RequestBodySchema.Schema().Properties == nil:
		return "the create body of " + create.Path + " is not an object"
	}
	for _, parent := range resolver.PathParents(create.Path) {
		if parent.Type == "" {
			return "the spec does not show the type of the parent {" + parent.Placeholder + "} of " + create.Path
		}
		if reason := roundTripSpecReason(spec, methods, parent.Type, append(ancestors, resourceType)); reason != "" && parent.Type != spec.RootType() {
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

// Each contract outside the POST/GET collection matrix needs a supported
// replay scenario or a reason grounded in its operations. A new writable
// contract cannot disappear merely because it has no child item path.
func replayDisposition(t *testing.T, spec *kcapi.Spec, c kcapi.ResourceContract, reason string) string {
	t.Helper()
	var paths []string
	for _, method := range slices.Sorted(maps.Keys(c.AllOperations)) {
		for _, op := range c.AllOperations[method] {
			paths = append(paths, method+" "+op.Path)
		}
	}
	slices.Sort(paths)
	describe := func(label string) string { return fmt.Sprintf("%s: %s [%s]", c.Type, label, strings.Join(paths, ", ")) }
	switch {
	case c.Type == spec.RootType():
		return describe("root replay: TestADR3MixedSubsetsOnEmptyServer")
	case slices.ContainsFunc(replaySettings, func(setting replaySetting) bool { return setting.kind == c.Type }):
		return describe("settings replay: TestADR3WritableSettings/" + c.Type)
	case spec.IsRelationshipView(c.Type):
		return describe("relationship view; replay as a link, not an independent object")
	case len(c.AllOperations[http.MethodGet]) == 0:
		return describe("no GET representation of this type")
	case len(c.AllOperations[http.MethodPost])+len(c.AllOperations[http.MethodPut])+len(c.AllOperations[http.MethodPatch]) == 0:
		return describe("no create or update operation for this representation")
	}
	switch c.Type {
	case "authenticationexecution", "authenticatorconfig":
		for _, op := range c.AllOperations[http.MethodGet] {
			require.True(t, strings.HasSuffix(op.Path, "}"), "%s now has a collection GET; add a replay", c.Type)
		}
		if c.Type == "authenticatorconfig" {
			return describe("linked configuration replay through execution.authenticationConfig: TestADR3ExecutionConfigRoundTrip")
		}
		return describe("execution item replay through the flow alias: TestADR3ExecutionReplay")
	case "certificate", "globalrequestresult", "credential":
		// These POSTs produce the representation. They never accept it.
		require.NotEmpty(t, c.SchemaName, c.Type)
		require.NotEmpty(t, c.AllOperations[http.MethodPost], c.Type)
		for _, op := range c.AllOperations[http.MethodPost] {
			action, _, err := spec.Operation(op.Path, http.MethodPost)
			require.NoError(t, err)
			require.Nil(t, action.RequestBody, "%s now accepts a body; check replay", op.Path)
			require.Equal(t, c.SchemaName, op.ResponseSchemaName, op.Path)
		}
		require.Empty(t, c.AllOperations[http.MethodPatch], c.Type)
		if c.Type == "credential" {
			require.Len(t, c.AllOperations[http.MethodPost], 1)
			rotate := c.AllOperations[http.MethodPost][0]
			require.True(t, strings.HasSuffix(rotate.Path, "/client-secret"), rotate.Path)
			require.Len(t, c.AllOperations[http.MethodPut], 1)
			reset := c.AllOperations[http.MethodPut][0]
			require.True(t, strings.HasSuffix(reset.Path, "/reset-password"), reset.Path)
			require.Equal(t, "CredentialRepresentation", reset.RequestBodySchemaName)
			return describe("the only credential input is a password reset; POST rotates the secret")
		}
		require.Empty(t, c.AllOperations[http.MethodPut], c.Type)
		if c.Type == "globalrequestresult" {
			return describe("result of an administrative action, not an import payload")
		}
		return describe("generation and upload actions do not accept the exported certificate object")
	case "policy":
		require.Empty(t, c.AllOperations[http.MethodPut])
		require.Empty(t, c.AllOperations[http.MethodPatch])
		require.Len(t, c.AllOperations[http.MethodPost], 1)
		post := c.AllOperations[http.MethodPost][0]
		require.NotNil(t, post.RequestBodySchema)
		require.NotNil(t, post.RequestBodySchema.Schema())
		require.Equal(t, []string{"string"}, post.RequestBodySchema.Schema().Type)
		list, err := spec.OperationContract(post.Path, http.MethodGet)
		require.NoError(t, err)
		require.NotNil(t, list.ResponseSchema)
		require.NotNil(t, list.ResponseSchema.Schema())
		items := list.ResponseSchema.Schema().Items
		require.NotNil(t, items)
		require.NotNil(t, items.A)
		require.Equal(t, "#/components/schemas/AbstractPolicyRepresentation", items.A.GetReference())
		return describe("policy POST has a string body; its collection returns abstractpolicy, covered by TestADR3WritableSettings")
	}
	t.Errorf("%s", describe("uncovered writable type: "+reason))
	return describe(reason)
}

// TestConformance_RoundTripEachType tests every collection that creates and
// returns the same object. It verifies the source, then imports the export
// and its explicit parents into a fresh server with different IDs.
// List all other contracts and fail on an unclassified writable type.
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

	var passed, failed, inventory []string
	for _, resourceType := range slices.Sorted(maps.Keys(contracts)) {
		if reason := roundTripSpecReason(spec, methods, resourceType, nil); reason != "" {
			inventory = append(inventory, replayDisposition(t, spec, contracts[resourceType], reason))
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
			t.Run(resourceType, func(t *testing.T) {
				types := append([]string{spec.RootType()}, resourceTypes(seed)...)
				replayOnEmpty(t, fk, service, manifest.FetchQuery{Realm: "demo", Resources: strings.Join(types, ","), FullRepresentation: true, IncludeRelationships: true}, nil)
			})
			return ""
		}()
		if cause != "" {
			failed = append(failed, resourceType+": "+strings.ReplaceAll(cause, "\n", " "))
			continue
		}
		passed = append(passed, resourceType)
	}
	t.Logf("%d types of the spec: %d pass the round trip (%v)", len(contracts), len(passed), passed)
	t.Logf("%d other contracts and their replay status:\n%s", len(inventory), strings.Join(inventory, "\n"))
	require.Equal(t, len(contracts), len(passed)+len(failed)+len(inventory))
	assert.Empty(t, failed, "%d types have a create and a list operation in the spec and fail the round trip:\n%s", len(failed), strings.Join(failed, "\n"))

	// The types that pass, in sorted order, are equal to the golden file of
	// this spec version: a type that stops passing, and a type that a change
	// of the rules in roundTripSpecReason moves to the other group, fail here.
	golden := filepath.Join("testdata", "roundtrip-types-"+os.Getenv("KEYCLOAK_VERSION")+".txt")
	want, err := os.ReadFile(golden)
	require.NoError(t, err, "no golden file for this spec version: write the sorted names of the types that pass, one in each line, to %s", golden)
	assert.Equal(t, strings.Fields(string(want)), passed, "the types that pass the round trip are not the types of %s", golden)
}
