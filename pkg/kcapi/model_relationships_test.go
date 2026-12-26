package kcapi

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
)

// renamedSpec loads a copy of the bundled spec in which the path parameter
// user-id has the name userId: a second spec with the same endpoints.
func renamedSpec(t *testing.T) *Spec {
	t.Helper()
	data, err := os.ReadFile(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
	require.Contains(t, string(data), "user-id")
	path := filepath.Join(t.TempDir(), "renamed.spec.json")
	require.NoError(t, os.WriteFile(path, bytes.ReplaceAll(data, []byte("user-id"), []byte("userId")), 0o644))
	spec, err := NewSpec(path)
	require.NoError(t, err)
	return spec
}

func patternsByKind(t *testing.T, spec *Spec) map[string]RelationshipOperationPattern {
	t.Helper()
	patterns, err := spec.DiscoverRelationshipPatterns()
	require.NoError(t, err)
	byKind := make(map[string]RelationshipOperationPattern, len(patterns))
	for _, pattern := range patterns {
		byKind[pattern.Kind] = pattern
	}
	require.Len(t, byKind, len(patterns))
	return byKind
}

// Every registered kind must be discovered from the bundled spec.
func TestDiscoverRelationshipPatterns_FindsEveryRegisteredKind(t *testing.T) {
	spec, err := NewSpec(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
	byKind := patternsByKind(t, spec)

	kinds := spec.Registry().Kinds()
	require.NotEmpty(t, kinds)
	assert.Len(t, byKind, len(kinds))
	for _, kind := range kinds {
		assert.Contains(t, byKind, kind.Name)
	}
	assert.Equal(t, "/admin/realms/{realm}/clients/{client-uuid}/roles/{role-name}/composites", byKind["client-role-composite"].Path)
}

// Discovery must not depend on the names of the path parameters in the spec.
func TestDiscoverRelationshipPatterns_SpecWithOtherParameterNames(t *testing.T) {
	original, err := NewSpec(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
	renamed := renamedSpec(t)

	want := patternsByKind(t, original)
	got := patternsByKind(t, renamed)
	assert.Len(t, got, len(want))

	membership := got["user-group-membership"]
	assert.Equal(t, "/admin/realms/{realm}/users/{userId}/groups", membership.Path)
	assert.Equal(t, []string{"realm", "userId"}, membership.PathParams)
	assert.Equal(t, "{realm}/users/{userId}/groups/{groupId}", membership.RelationshipTemplate)

	rels := []RelationshipOperation{{Path: "demo/users/alice/groups/g1"}}
	require.NoError(t, ValidateRelationshipOperations(renamed, rels))
	assert.Equal(t, "user-group-membership", rels[0].Kind)
	assert.Equal(t, map[string]string{"realm": "demo", "userId": "alice", "groupId": "g1"}, rels[0].PathParams)
}

// The delete operation must use the parameter names of the operation it removes.
func TestBuildDeleteOperation_UsesParameterNamesOfActualOperation(t *testing.T) {
	kind, ok := defaultsSpec().Registry().ByName("user-group-membership")
	require.True(t, ok)
	actual, err := NewRelationshipOperation("{realm}/users/{userId}/groups/{groupId}", "PUT",
		map[string]string{"realm": "demo", "userId": "alice", "groupId": "g1"}, nil)
	require.NoError(t, err)

	deleteOp, err := BuildDeleteOperation(actual, kind)
	require.NoError(t, err)
	assert.Equal(t, "{realm}/users/{userId}/groups/{groupId}", deleteOp.Template)
	assert.Equal(t, "demo/users/alice/groups/g1", deleteOp.Path)
}

// A disabled kind must not stay reachable through its paths.
func TestApplyRelationshipOverrides_DisableRemovesPathLookups(t *testing.T) {
	r := NewRegistry()
	r.Register(RelationshipKind{Name: "remove-me", ReadPath: "/to-remove/{some-id}/items", WriteTemplate: "{realm}/to-remove/{some-id}/items"})

	require.NoError(t, ApplyRelationshipOverrides(r, []RelationshipOverride{{Name: "remove-me", Disabled: true}}))

	_, ok := r.ByName("remove-me")
	assert.False(t, ok)
	_, ok = r.ByPath("{realm}/to-remove/{some-id}/items")
	assert.False(t, ok, "read path lookup")
	_, ok = r.ByWriteTemplate("{realm}/to-remove/{some-id}/items")
	assert.False(t, ok, "write template lookup")
}

// A path value read from a fetched path is escaped. Validation must not
// escape it a second time.
func TestValidateRelationshipOperations_KeepsEscapedPathValue(t *testing.T) {
	spec, err := NewSpec(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)

	rels := []RelationshipOperation{{Path: "demo/roles/team%20lead/composites", Data: []byte(`[{"name":"viewer"}]`)}}
	require.NoError(t, ValidateRelationshipOperations(spec, rels))
	rels[0].RebuildPath()

	assert.Equal(t, "demo/roles/team%20lead/composites", rels[0].Path)
}
