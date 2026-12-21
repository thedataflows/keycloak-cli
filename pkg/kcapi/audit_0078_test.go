package kcapi

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Issue 0078: the MCP server publishes a reloaded spec only when it differs
// from the live one. SameVersion must say "same" for the same OpenAPI bytes
// with the same effective override tables, and "not same" when any table differs.

func audit0078Load(t *testing.T, document string, files map[string]string) *Spec {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "spec.json")
	require.NoError(t, os.WriteFile(path, []byte(document), 0o644))
	for name, body := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644))
	}
	spec, err := NewSpec(path)
	require.NoError(t, err)
	return spec
}

func audit0078Client(name string) Resource {
	return Resource{Type: "client", Data: map[string]interface{}{"clientId": name, "name": "My App", "description": "d"}}
}

func TestAudit0078SpecSameVersion(t *testing.T) {
	const relationships = "edgeNames:\n  users->groups: membership\npathPreferences:\n  - contains: [\"/roles-by-id/\"]\n    score: 40\n"
	const fields = "sortKeys: [alias, name]\noverrides:\n  - type: client\n    identifiers: [name]\n    display: name\n    addVolatile: [description]\n    addWriteOnly: [pin]\n"
	const builtIns = "resources:\n  - type: client\n    names: [my-app]\n"
	all := map[string]string{"relationship-overrides.yaml": relationships, "field-overrides.yaml": fields, "built-in-resources.yaml": builtIns}

	t.Run("equal", func(t *testing.T) {
		reworded := map[string]string{
			"relationship-overrides.yaml": "# same tables, other spelling\npathPreferences:\n  - score: 40\n    contains:\n      - /roles-by-id/\nedgeNames:\n  users->groups: membership\n",
			"field-overrides.yaml":        "overrides:\n  # client\n  - addWriteOnly:\n      - pin\n    addVolatile: [description]\n    display: name\n    identifiers:\n      - name\n    type: client\nsortKeys:\n  - alias\n  - name\n",
			"built-in-resources.yaml":     "resources:\n  - names:\n      - my-app\n    type: client\n",
		}
		for _, tc := range []struct {
			name string
			a, b map[string]string
		}{
			{"no_override_files_in_two_directories", nil, nil},
			{"same_override_files_in_two_directories", all, all},
			{"same_tables_with_other_spelling", all, reworded},
		} {
			t.Run(tc.name, func(t *testing.T) {
				a := audit0078Load(t, syntheticSpec, tc.a)
				b := audit0078Load(t, syntheticSpec, tc.b)
				require.NotSame(t, a, b)
				assert.True(t, a.SameVersion(b))
				assert.True(t, b.SameVersion(a))
			})
		}

		t.Run("bytes_loader_and_path_loader_with_no_overrides", func(t *testing.T) {
			fromBytes, err := NewSpecFromBytes([]byte(syntheticSpec))
			require.NoError(t, err)
			fromPath := audit0078Load(t, syntheticSpec, nil)
			assert.True(t, fromBytes.SameVersion(fromPath))
			assert.True(t, fromPath.SameVersion(fromBytes))
		})
	})

	// Same bytes, so only an override can make the specs differ. Each probe
	// proves that the override changes the spec before SameVersion is judged.
	t.Run("same_bytes_different_overrides", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			a, b  map[string]string
			probe func(*Spec) interface{}
		}{
			{"field_identifiers", nil, map[string]string{"field-overrides.yaml": "overrides:\n  - type: client\n    identifiers: [name]\n"},
				func(s *Spec) interface{} { return s.IdentifierOf(audit0078Client("app")) }},
			{"two_different_field_identifiers", map[string]string{"field-overrides.yaml": "overrides:\n  - type: client\n    identifiers: [name]\n"},
				map[string]string{"field-overrides.yaml": "overrides:\n  - type: client\n    identifiers: [clientId]\n"},
				func(s *Spec) interface{} { return s.IdentifierOf(audit0078Client("app")) }},
			{"field_volatile", nil, map[string]string{"field-overrides.yaml": "overrides:\n  - type: client\n    addVolatile: [description]\n"},
				func(s *Spec) interface{} {
					_, kept := s.StripVolatileFields(audit0078Client("app")).Data["description"]
					return kept
				}},
			{"field_write_only", nil, map[string]string{"field-overrides.yaml": "overrides:\n  - type: client\n    addWriteOnly: [pin]\n"},
				func(s *Spec) interface{} { return slices.Contains(s.k().writeOnly["client"], "pin") }},
			{"field_sort_keys", nil, map[string]string{"field-overrides.yaml": "sortKeys: [alias, name]\n"},
				func(s *Spec) interface{} { return slices.Clone(s.k().sortKeys) }},
			{"built_in_resource_names", nil, map[string]string{"built-in-resources.yaml": builtIns},
				func(s *Spec) interface{} {
					return s.IsBuiltIn(Resource{Type: "client", Data: map[string]interface{}{"clientId": "my-app"}})
				}},
			{"relationship_edge_names", nil, map[string]string{"relationship-overrides.yaml": "edgeNames:\n  users->groups: audit-0078-members\n"},
				func(s *Spec) interface{} { return s.k().registry.edgeNames["users->groups"] }},
			{"relationship_path_preferences", nil, map[string]string{"relationship-overrides.yaml": "pathPreferences:\n  - contains: [\"/audit-0078/\"]\n    score: 7\n"},
				func(s *Spec) interface{} { return slices.Clone(s.k().registry.pathPreferences) }},
		} {
			t.Run(tc.name, func(t *testing.T) {
				a := audit0078Load(t, syntheticSpec, tc.a)
				b := audit0078Load(t, syntheticSpec, tc.b)
				require.NotEqual(t, tc.probe(a), tc.probe(b), "the override must change the spec")
				assert.False(t, a.SameVersion(b))
				assert.False(t, b.SameVersion(a))
			})
		}
	})

	t.Run("different_bytes_same_overrides", func(t *testing.T) {
		newer := strings.Replace(syntheticSpec, `"version": "0.0.0"`, `"version": "0.0.1"`, 1)
		require.NotEqual(t, syntheticSpec, newer)
		a := audit0078Load(t, syntheticSpec, all)
		b := audit0078Load(t, newer, all)
		assert.False(t, a.SameVersion(b))
		assert.False(t, b.SameVersion(a))
	})

	t.Run("same_spec_and_missing_spec", func(t *testing.T) {
		spec := audit0078Load(t, syntheticSpec, all)
		assert.True(t, spec.SameVersion(spec))
		assert.False(t, spec.SameVersion(nil))
		assert.False(t, (*Spec)(nil).SameVersion(spec))
		assert.False(t, (&Spec{}).SameVersion(spec))
		assert.False(t, spec.SameVersion(&Spec{}))
	})
}
