package kcapi

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// operationSelection lists the operation that the library selects for each
// type and method of the spec: the main operation of the contract, and the
// operation that the resolver gives for each shape and each parent type (a
// parent type is in the list only when it changes the answer).
func operationSelection(t *testing.T, spec *Spec) string {
	t.Helper()
	contracts, err := spec.ResourceContracts()
	require.NoError(t, err)
	types := make([]string, 0, len(contracts))
	for name := range contracts {
		types = append(types, name)
	}
	sort.Strings(types)
	methods := []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}
	shapes := map[string]OperationShape{"any": OperationAny, "single": OperationSingle, "collection": OperationCollection}
	shapeNames := []string{"any", "collection", "single"}
	resolver := spec.Resolver()
	var lines []string
	for _, name := range types {
		for _, method := range methods {
			main, ok := contracts[name].Operations[method]
			if !ok {
				continue
			}
			lines = append(lines, fmt.Sprintf("%s %s main %s", name, method, main.Path))
			for _, shapeName := range shapeNames {
				base, err := resolver.ResolveResourceOperation(name, "", method, shapes[shapeName])
				require.NoError(t, err)
				lines = append(lines, fmt.Sprintf("%s %s %s %s", name, method, shapeName, base.Path))
				for _, parent := range types {
					scoped, err := resolver.ResolveResourceOperation(name, parent, method, shapes[shapeName])
					require.NoError(t, err)
					if scoped.Path != base.Path {
						lines = append(lines, fmt.Sprintf("%s %s %s parent=%s %s", name, method, shapeName, parent, scoped.Path))
					}
				}
			}
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

// K4b: the operation that the library selects for each type and method of
// the bundled spec is fixed in testdata/operation_selection.<version>.golden,
// where <version> is KEYCLOAK_VERSION. A change of the selection rules must
// keep the lines of the file. The test is skipped for a spec version that
// has no file. To make the file for a spec version, run the test with
// KCAPI_UPDATE_GOLDEN=1.
func TestConformance_OperationSelectionSnapshot(t *testing.T) {
	version := os.Getenv("KEYCLOAK_VERSION")
	golden := filepath.Join("testdata", "operation_selection."+version+".golden")
	got := operationSelection(t, bundledSpec(t))
	if os.Getenv("KCAPI_UPDATE_GOLDEN") == "1" {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(golden, []byte(got), 0o644))
	}
	want, err := os.ReadFile(golden)
	if os.IsNotExist(err) {
		t.Skipf("no golden file %s for KEYCLOAK_VERSION=%s: run the test with KCAPI_UPDATE_GOLDEN=1 to make it", golden, version)
	}
	require.NoError(t, err)

	// The lines are a set: the order of the lines is not a difference.
	lineSet := func(text string) map[string]bool {
		set := make(map[string]bool)
		for _, line := range strings.Split(text, "\n") {
			if line != "" {
				set[line] = true
			}
		}
		return set
	}
	wantSet, gotSet := lineSet(string(want)), lineSet(got)
	var removed, added []string
	for line := range wantSet {
		if !gotSet[line] {
			removed = append(removed, line)
		}
	}
	for line := range gotSet {
		if !wantSet[line] {
			added = append(added, line)
		}
	}
	sort.Strings(removed)
	sort.Strings(added)
	if len(removed)+len(added) > 0 {
		t.Errorf("the selection changed: %d lines removed, %d lines added\nremoved:\n  %s\nadded:\n  %s",
			len(removed), len(added), strings.Join(removed, "\n  "), strings.Join(added, "\n  "))
	}
}
