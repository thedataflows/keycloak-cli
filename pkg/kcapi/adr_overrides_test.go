package kcapi

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestADRRelationshipOverrides(t *testing.T) {
	// Establish the active rule set before replacing or disabling it.
	original, err := NewSpecFromBytes(realSpecBytes(t))
	require.NoError(t, err)
	var matched []FieldRule
	for _, role := range fieldRuleRoles {
		for _, rule := range original.fieldRules(role) {
			if rule.Path != "" {
				rule.Path = readPathKey(original.NormalizeRelationshipPath(rule.Path))
			}
			matched = append(matched, rule)
		}
	}
	want := defaultFieldRules()
	for i := range want {
		if want[i].Path != "" {
			want[i].Path = readPathKey(want[i].Path)
		}
	}
	assert.ElementsMatch(t, want, matched, "field rules not backed by this spec")

	// An override must replace all indexes, not just the entry by name.
	// Keep the original routes in the spec so that stale paths remain visible.
	kinds := defaultRelationshipKinds()
	for _, disabled := range []bool{false, true} {
		name := "replace"
		if disabled {
			name = "disable"
		}
		t.Run(name, func(t *testing.T) {
			var file RelationshipOverridesFile
			mirror := func(path string) string { return strings.Replace(path, "{realm}/", "{realm}/mirror/", 1) }
			for _, k := range kinds {
				file.Overrides = append(file.Overrides, RelationshipOverride{
					Name: k.Name, ResourceA: k.ResourceA, ResourceB: k.ResourceB,
					ReadPath: "/mirror" + k.ReadPath, WriteTemplate: mirror(k.WriteTemplate), WriteMethod: k.WriteMethod,
					DeleteTemplate: mirror(k.DeleteTemplate), ItemParamName: k.ItemParamName, PayloadField: k.PayloadField,
					BulkPayload: k.BulkPayload, Disabled: disabled,
				})
			}
			for _, rule := range defaultFieldRules() {
				rule.Disabled = disabled
				// Replace the condition with a field absent from every source schema.
				// Replacing a rule must stop the previous rule from matching.
				if !disabled {
					rule.When = "absentCondition"
				}
				file.FieldRules = append(file.FieldRules, rule)
			}
			data, err := yaml.Marshal(file)
			require.NoError(t, err)
			path := specDir(t, map[string]string{"relationship-overrides.yaml": string(data)})
			if !disabled {
				raw := renamedSpecBytes(t, func(s string) string { return s }, func(doc map[string]any) {
					paths := doc["paths"].(map[string]any)
					for path, item := range paths {
						if strings.Contains(path, "{realm}/mirror/") {
							continue
						}
						for _, k := range kinds {
							key := readPathKey(strings.TrimPrefix(path, "/admin/realms/"))
							if key == readPathKey(k.ReadPath) || key == readPathKey(k.WriteTemplate) || key == readPathKey(k.DeleteTemplate) {
								paths[mirror(path)] = item
								break
							}
						}
					}
				})
				require.NoError(t, os.WriteFile(path, raw, 0600))
			}
			spec, err := NewSpec(path)
			require.NoError(t, err)
			found := discoveredKinds(t, spec)
			registry := spec.Registry()
			for _, role := range fieldRuleRoles {
				assert.Empty(t, spec.fieldRules(role), role)
			}
			if disabled {
				assert.Empty(t, found)
				assert.Empty(t, registry.FieldRules())
				for _, k := range kinds {
					assertInactiveRelationship(t, spec, k)
				}
				return
			}
			operations := specOperations(spec)
			for _, k := range kinds {
				_, active := operations[k.WriteMethod+" "+writeTemplateKey(k.WriteTemplate)]
				if !active {
					assertInactiveRelationship(t, spec, k)
					continue
				}
				assert.Equal(t, mirror(k.WriteTemplate), found[k.Name].RelationshipTemplate, k.Name)
				_, oldRead := registry.ByPath(k.ReadPath)
				_, oldWrite := registry.ByWriteTemplate(k.WriteTemplate)
				_, oldDelete := registry.ByWriteTemplate(k.DeleteTemplate)
				assert.False(t, oldRead || oldWrite || oldDelete, "%s kept a replaced route: read=%t write=%t delete=%t", k.Name, oldRead, oldWrite, oldDelete)
			}
			t.Logf("%d relationship routes replaced, %d field rules checked", len(found), len(file.FieldRules))
		})
	}
}

func TestADRFieldOverrides(t *testing.T) {
	var file FieldOverridesFile
	for typ, fields := range defaultVolatileFields {
		file.Overrides = append(file.Overrides, FieldOverride{
			Type: typ, RemoveVolatile: fields, RemoveWriteOnly: defaultWriteOnlyFields[typ],
			AddVolatile: []string{"localStamp"}, AddWriteOnly: []string{"localSecret"},
			Identifiers: []string{"localKey"}, Display: "localName",
		})
	}
	data, err := yaml.Marshal(file)
	require.NoError(t, err)
	spec, err := NewSpec(specDir(t, map[string]string{"field-overrides.yaml": string(data)}))
	require.NoError(t, err)
	for _, rule := range file.Overrides {
		item := Resource{Type: rule.Type, Data: map[string]any{"localStamp": "stamp", "localSecret": "secret", "localKey": "key", "localName": "label"}}
		restored := slices.Concat(rule.RemoveVolatile, rule.RemoveWriteOnly)
		for _, field := range restored {
			item.Data[field] = "restored"
		}
		assert.Equal(t, "key", spec.IdentifierOf(item), rule.Type)
		assert.Equal(t, "label", spec.NameOf(item), rule.Type)
		out := spec.CloneResource(item, nil)
		for _, field := range restored {
			assert.Contains(t, out.Data, field, rule.Type)
		}
		assert.NotContains(t, out.Data, "localStamp", rule.Type)
		assert.NotContains(t, out.Data, "localSecret", rule.Type)
	}
}
