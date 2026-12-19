package kcapi

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	v3 "github.com/pb33f/libopenapi/datamodel/high/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ADR 0001, in part: outside the registry files, pkg/kcapi and pkg/manifest
// have no literal admin prefix ("/admin/realms") and no literal name of a
// paging or filter query parameter of the registry. The test does not look
// for other endpoint paths or parameter names.
func TestConformance_NoAdminPrefixOrPagingLiteralOutsideRegistry(t *testing.T) {
	registryFiles := []string{"field_rules.go", "relationship_registry.go"}
	paramNames := slices.Collect(maps.Values(defaultQueryParams()))

	scanned := 0
	for _, dir := range []string{".", filepath.Join("..", "manifest")} {
		require.NoError(t, filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			if dir == "." && slices.Contains(registryFiles, path) {
				return nil
			}
			fileSet := token.NewFileSet()
			file, err := parser.ParseFile(fileSet, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			scanned++
			ast.Inspect(file, func(node ast.Node) bool {
				literal, ok := node.(*ast.BasicLit)
				if !ok || literal.Kind != token.STRING {
					return true
				}
				value, err := strconv.Unquote(literal.Value)
				if err != nil {
					return true
				}
				if strings.Contains(value, "/admin/realms") || slices.Contains(paramNames, value) {
					t.Errorf("%s: literal %s", fileSet.Position(literal.Pos()), literal.Value)
				}
				return true
			})
			return nil
		}))
	}
	assert.Greater(t, scanned, 20, "the scan must read the source files of both packages")
}

// vocabularyRegistryFiles are the files of pkg/kcapi that hold the tables of
// Keycloak knowledge (ADR 0005). The scan does not read them.
var vocabularyRegistryFiles = []string{"relationship_registry.go", "field_rules.go", "identity.go", "builtins.go"}

// vocabularyCommonWords are type names of the spec that are also common words.
var vocabularyCommonWords = []string{"provider", "search"}

// vocabularyBaseline is the number of literals with Keycloak vocabulary in
// each file outside the registry. A number can only go down: lower it in the
// commit that removes a literal. The end condition is an empty map.
var vocabularyBaseline = map[string]int{
	"contracts.go":            6,
	"field_overrides.go":      2,
	"runtime.go":              1,
	"../manifest/manifest.go": 1,
	"../mcpserver/server.go":  1,
}

// keycloakVocabulary returns the function that says if a string literal is
// Keycloak vocabulary of the bundled spec: a type name, a schema name, or a
// path fragment (it starts with "/" or has a placeholder, and one of its
// segments is a literal segment of a spec path).
func keycloakVocabulary(t *testing.T) func(string) bool {
	t.Helper()
	spec, err := NewSpecFromBytes(realSpecBytes(t))
	require.NoError(t, err)
	contracts, err := spec.ResourceContracts()
	require.NoError(t, err)
	schemas, err := spec.GetSchemas()
	require.NoError(t, err)
	rootSegments := strings.Split(spec.RealmCollectionPath(), "/")
	segments := make(map[string]bool)
	spec.ForEachOperation(func(path, _ string, _ *v3.Operation, _ *v3.PathItem) {
		for _, segment := range strings.Split(path, "/") {
			if segment != "" && !isPathPlaceholderSegment(segment) && !slices.Contains(rootSegments[:len(rootSegments)-1], segment) {
				segments[segment] = true
			}
		}
	})
	return func(value string) bool {
		if slices.Contains(vocabularyCommonWords, value) {
			return false
		}
		if _, isType := contracts[value]; isType {
			return true
		}
		if _, isSchema := schemas[value]; isSchema {
			return true
		}
		if !strings.HasPrefix(value, "/") && !strings.Contains(value, "{") {
			return false
		}
		return slices.ContainsFunc(strings.Split(wildcardPath(value), "/"), func(segment string) bool { return segments[segment] })
	}
}

// vocabularyLiterals returns the string literals of the Go source that are
// Keycloak vocabulary. Import paths and struct tags are not literals of the code.
func vocabularyLiterals(t *testing.T, name string, source interface{}, isVocabulary func(string) bool) []string {
	t.Helper()
	fileSet := token.NewFileSet()
	file, err := parser.ParseFile(fileSet, name, source, parser.SkipObjectResolution)
	require.NoError(t, err)
	skip := make(map[*ast.BasicLit]bool)
	ast.Inspect(file, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.ImportSpec:
			skip[typed.Path] = true
		case *ast.Field:
			if typed.Tag != nil {
				skip[typed.Tag] = true
			}
		}
		return true
	})
	var found []string
	ast.Inspect(file, func(node ast.Node) bool {
		literal, ok := node.(*ast.BasicLit)
		if !ok || literal.Kind != token.STRING || skip[literal] {
			return true
		}
		if value, err := strconv.Unquote(literal.Value); err == nil && isVocabulary(value) {
			found = append(found, fmt.Sprintf("%d:%s", fileSet.Position(literal.Pos()).Line, literal.Value))
		}
		return true
	})
	return found
}

// ADR 0001 and ADR 0005: a search of the code finds no Keycloak vocabulary
// (type name, schema name, path fragment of the spec) outside the registry
// files. The vocabulary comes from the bundled spec. The files that still
// have such literals are in vocabularyBaseline with their count.
func TestConformance_NoKeycloakVocabularyOutsideRegistry(t *testing.T) {
	isVocabulary := keycloakVocabulary(t)

	probe := vocabularyLiterals(t, "probe.go", "package p\n\nimport \"client\"\n\nvar a, b, c, d = \"clientscope\", \"/users/{id}/groups\", \"UserRepresentation\", \"created\"\n", isVocabulary)
	require.Len(t, probe, 3, "the scan finds a type name, a path fragment and a schema name: %v", probe)

	counts := make(map[string]int)
	scanned := 0
	for _, dir := range []string{".", "../manifest", "../mcpserver", "../../cmd"} {
		require.NoError(t, filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			if dir == "." && slices.Contains(vocabularyRegistryFiles, path) {
				return nil
			}
			scanned++
			key := filepath.ToSlash(path)
			found := vocabularyLiterals(t, path, nil, isVocabulary)
			if len(found) > 0 {
				counts[key] = len(found)
			}
			switch baseline := vocabularyBaseline[key]; {
			case len(found) > baseline:
				t.Errorf("%s: %d literals with Keycloak vocabulary, the baseline is %d: put the knowledge in the registry of pkg/kcapi\n%s", key, len(found), baseline, strings.Join(found, " "))
			case len(found) < baseline:
				t.Errorf("%s: %d literals with Keycloak vocabulary, the baseline is %d: lower the baseline", key, len(found), baseline)
			}
			return nil
		}))
	}
	assert.Greater(t, scanned, 30, "the scan must read the source files of the four directories")
	for key := range vocabularyBaseline {
		if _, ok := counts[key]; !ok {
			t.Errorf("%s: the baseline has an entry for a file with no literal: remove the entry", key)
		}
	}
}
