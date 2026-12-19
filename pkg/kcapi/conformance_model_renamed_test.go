package kcapi

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// renamedParam is the test rename of a path parameter. The new name gives no
// hint of the resource type, so only the position in the path can type it.
func renamedParam(name string) string {
	if name == "realm" {
		return "realmKey"
	}
	return fmt.Sprintf("p%x", name)
}

// renamedSpecBytes returns the bundled spec with every path parameter renamed,
// {realm} included. Extra, when not nil, changes the decoded document first.
func renamedSpecBytes(t *testing.T, rename func(string) string, extra func(doc map[string]interface{})) []byte {
	t.Helper()
	var doc map[string]interface{}
	require.NoError(t, json.Unmarshal(realSpecBytes(t), &doc))
	if extra != nil {
		extra(doc)
	}
	renameParams := func(node interface{}) {
		params, _ := node.([]interface{})
		for _, raw := range params {
			param, _ := raw.(map[string]interface{})
			if param["in"] == "path" {
				param["name"] = rename(param["name"].(string))
			}
		}
	}
	paths := doc["paths"].(map[string]interface{})
	renamed := make(map[string]interface{}, len(paths))
	for path, rawItem := range paths {
		item := rawItem.(map[string]interface{})
		renameParams(item["parameters"])
		for _, rawOp := range item {
			if op, ok := rawOp.(map[string]interface{}); ok {
				renameParams(op["parameters"])
			}
		}
		newPath := placeholderSegment.ReplaceAllStringFunc(path, func(p string) string {
			return "{" + rename(p[1:len(p)-1]) + "}"
		})
		renamed[newPath] = item
	}
	doc["paths"] = renamed
	out, err := json.Marshal(doc)
	require.NoError(t, err)
	return out
}

// modelSnapshot is the part of the model that must not depend on the names
// of the path parameters.
type modelSnapshot struct {
	ResourceTypes []string
	Operations    []string // type method wildcard-path of the selected operation
	Edges         []string // parent->child wildcard-path cardinality
	Patterns      []string // kind wildcard-read-path wildcard-write-template parent types
	Identifiers   map[string][]string
	Dependencies  []string // type<-parent types
}

func snapshotModel(t *testing.T, raw []byte) modelSnapshot {
	t.Helper()
	client, err := New(Config{BaseURL: "http://test", Spec: SpecSource{Raw: raw}})
	require.NoError(t, err)
	spec := client.Spec()

	var snap modelSnapshot
	contracts, err := spec.ResourceContracts()
	require.NoError(t, err)
	for resourceType, contract := range contracts {
		snap.ResourceTypes = append(snap.ResourceTypes, resourceType)
		for method, op := range contract.Operations {
			snap.Operations = append(snap.Operations, resourceType+" "+method+" "+wildcardPath(op.Path))
		}
	}
	sort.Strings(snap.ResourceTypes)
	sort.Strings(snap.Operations)

	for _, edge := range client.Edges() {
		snap.Edges = append(snap.Edges, edge.Parent+"->"+edge.Child+" "+wildcardPath(edge.Path)+" "+edge.Cardinality)
	}
	sort.Strings(snap.Edges)

	patterns, err := spec.DiscoverRelationshipPatterns()
	require.NoError(t, err)
	for _, pattern := range patterns {
		parents := pathParentTypes(t, spec, pattern.Path)
		snap.Patterns = append(snap.Patterns, pattern.Kind+" "+wildcardPath(pattern.Path)+" "+wildcardPath(pattern.RelationshipTemplate)+" "+strings.Join(parents, ","))
	}
	sort.Strings(snap.Patterns)

	identities, err := spec.ResourceIdentities()
	require.NoError(t, err)
	snap.Identifiers = make(map[string][]string)
	for _, resourceType := range []string{"user", "client", "role", "group", "organization"} {
		snap.Identifiers[resourceType] = identities[resourceType].IdentifierFields
	}

	graph, err := spec.BuildDependencyGraph()
	require.NoError(t, err)
	for resourceType, parents := range graph {
		sorted := append([]string(nil), parents...)
		sort.Strings(sorted)
		snap.Dependencies = append(snap.Dependencies, resourceType+"<-"+strings.Join(sorted, ","))
	}
	sort.Strings(snap.Dependencies)
	_, err = spec.DependencyPriorityMap()
	require.NoError(t, err, "the dependency graph must have no cycle")
	return snap
}

// pathParentTypes returns the resource types of the parent placeholders of a
// path, in path order. Each placeholder must have a type.
func pathParentTypes(t *testing.T, spec *Spec, path string) []string {
	t.Helper()
	var types []string
	for _, parent := range spec.Resolver().PathParents(path) {
		require.NotEmpty(t, parent.Type, "placeholder %s of %s has no type", parent.Placeholder, path)
		types = append(types, parent.Type)
	}
	return types
}

// assertSameSet reports only the entries that are in one list and not in the
// other, so a failure is short.
func assertSameSet(t *testing.T, want, got []string, what string) {
	t.Helper()
	var missing, extra []string
	for _, entry := range want {
		if !slices.Contains(got, entry) {
			missing = append(missing, entry)
		}
	}
	for _, entry := range got {
		if !slices.Contains(want, entry) {
			extra = append(extra, entry)
		}
	}
	assert.Empty(t, missing, "%s: in the bundled spec only", what)
	assert.Empty(t, extra, "%s: in the renamed spec only", what)
	assert.Len(t, got, len(want), what)
}

// ADR 0001 gaps 7 and 8: the model comes from the position of a placeholder
// in the path, so a spec with other parameter names gives the same model.
func TestConformance_RenamedSpecKeepsModel(t *testing.T) {
	bundled := snapshotModel(t, realSpecBytes(t))
	renamed := snapshotModel(t, renamedSpecBytes(t, renamedParam, nil))

	require.NotEmpty(t, bundled.ResourceTypes)
	require.NotEmpty(t, bundled.Edges)
	require.NotEmpty(t, bundled.Patterns)
	assertSameSet(t, bundled.ResourceTypes, renamed.ResourceTypes, "resource types")
	assertSameSet(t, bundled.Operations, renamed.Operations, "selected operation of each resource type")
	assertSameSet(t, bundled.Edges, renamed.Edges, "edges")
	assertSameSet(t, bundled.Patterns, renamed.Patterns, "relationship patterns")
	assertSameSet(t, bundled.Dependencies, renamed.Dependencies, "dependency graph")
	assert.Equal(t, bundled.Identifiers, renamed.Identifiers, "identifier fields")
	for resourceType, fields := range bundled.Identifiers {
		assert.NotEmpty(t, fields, "identifier fields of %s", resourceType)
	}
}
