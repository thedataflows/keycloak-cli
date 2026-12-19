package kcapi

import (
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
