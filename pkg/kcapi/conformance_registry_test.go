package kcapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// restoreDefaultRegistry puts the process-wide registry back after a test
// that installs an other one.
func restoreDefaultRegistry(t *testing.T) {
	t.Helper()
	registry, paramTypes := defaultRelationshipRegistry, relationshipParamTypes
	t.Cleanup(func() { defaultRelationshipRegistry, relationshipParamTypes = registry, paramTypes })
}

// ADR 0001: the admin prefix of a request is the prefix of the spec paths. A
// spec with an other prefix gets requests under that prefix.
func TestConformance_AdminPrefixComesFromSpec(t *testing.T) {
	raw := bytes.ReplaceAll(realSpecBytes(t), []byte(`"/admin/realms`), []byte(`"/mgmt/tenants`))
	spec, err := NewSpecFromBytes(raw)
	require.NoError(t, err)
	assert.Equal(t, "/mgmt/tenants", spec.RealmCollectionPath())
	assert.Equal(t, "/mgmt/tenants/{realm}", spec.RealmPath())

	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.Path)
		_, _ = w.Write([]byte(`{"realm":"demo"}`))
	}))
	defer srv.Close()
	client, err := NewRuntimeClient(RuntimeConfig{BaseURL: srv.URL, Spec: spec}, staticTokenProvider("test-token"))
	require.NoError(t, err)

	rel, err := NewRelationshipOperation("{realm}/users/{user-id}/groups/{groupId}", http.MethodPut,
		map[string]string{"realm": "demo", "user-id": "u1", "groupId": "g1"}, nil)
	require.NoError(t, err)
	_, err = client.ExecuteRelationship(context.Background(), rel)
	require.NoError(t, err)
	_, _, err = client.FetchResource(context.Background(), Resource{Type: "realm", Realm: "demo", Data: map[string]interface{}{"realm": "demo"}})
	require.NoError(t, err)

	assert.Equal(t, []string{"PUT /mgmt/tenants/demo/users/u1/groups/g1", "GET /mgmt/tenants/demo"}, got)
}

// ADR 0001 and 0005: the names of the paging parameters are registry rules.
// A spec with other names pages when the override file gives these names.
func TestConformance_PagingParamsComeFromRegistry(t *testing.T) {
	restoreDefaultRegistry(t)
	var doc interface{}
	require.NoError(t, json.Unmarshal(realSpecBytes(t), &doc))
	renames := map[string]string{"first": "offset", "max": "limit"}
	var walk func(node interface{})
	walk = func(node interface{}) {
		switch typed := node.(type) {
		case map[string]interface{}:
			if name, _ := typed["name"].(string); typed["in"] == "query" && renames[name] != "" {
				typed["name"] = renames[name]
			}
			for _, child := range typed {
				walk(child)
			}
		case []interface{}:
			for _, child := range typed {
				walk(child)
			}
		}
	}
	walk(doc)
	raw, err := json.Marshal(doc)
	require.NoError(t, err)

	dir := t.TempDir()
	specPath := filepath.Join(dir, "spec.json")
	require.NoError(t, os.WriteFile(specPath, raw, 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "relationship-overrides.yaml"), []byte(strings.Join([]string{
		"queryParams:",
		"  page-offset: offset",
		"  page-size: limit",
		"",
	}, "\n")), 0o644))

	const total = 150
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		users := []string{}
		for i := offset; i < min(offset+100, total); i++ {
			users = append(users, fmt.Sprintf(`{"id":"u-%d","username":"user-%d"}`, i, i))
		}
		_, _ = w.Write([]byte("[" + strings.Join(users, ",") + "]"))
	}))
	defer srv.Close()

	client, err := NewRuntimeClient(RuntimeConfig{BaseURL: srv.URL, SpecPath: specPath}, staticTokenProvider("test-token"))
	require.NoError(t, err)
	assert.Equal(t, "offset", client.Spec().QueryParamName(QueryParamPageOffset))
	assert.Equal(t, "limit", client.Spec().QueryParamName(QueryParamPageSize))
	assert.Equal(t, "search", client.Spec().QueryParamName(QueryParamSearch), "a role with no override keeps its default")

	users, err := client.FetchResources(context.Background(), "user", map[string]string{"realm": "demo"})
	require.NoError(t, err)
	assert.Len(t, users, total, "queries: %v", queries)
	assert.Equal(t, []string{"limit=100&offset=0", "limit=100&offset=100"}, queries)
}

// A rule whose parameter no operation of the spec declares is not in use.
func TestQueryParamName_OnlyWhenSpecDeclaresIt(t *testing.T) {
	restoreDefaultRegistry(t)
	bundled, err := NewSpecFromBytes(realSpecBytes(t))
	require.NoError(t, err)
	for role, want := range map[string]string{
		QueryParamPageOffset: "first", QueryParamPageSize: "max", QueryParamSearch: "search",
		QueryParamExactMatch: "exact", QueryParamFullRepresentation: "briefRepresentation",
	} {
		assert.Equal(t, want, bundled.QueryParamName(role), role)
	}

	require.NoError(t, ApplyQueryParamOverrides(defaultRelationshipRegistry, map[string]string{QueryParamSearch: "noSuchParam"}))
	assert.Empty(t, bundled.QueryParamName(QueryParamSearch))
	require.ErrorContains(t, ApplyQueryParamOverrides(NewRegistry(), map[string]string{"bogus": "x"}), "bogus")
}

// ADR 0005: each install starts from the default rules, so an entry that an
// override file disabled is in use again for a spec that has no such file.
func TestInstallDefaultRegistry_StartsFromDefaults(t *testing.T) {
	restoreDefaultRegistry(t)
	withOverrides, plain := t.TempDir(), t.TempDir()
	for _, dir := range []string{withOverrides, plain} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "spec.json"), realSpecBytes(t), 0o644))
	}
	require.NoError(t, os.WriteFile(filepath.Join(withOverrides, "relationship-overrides.yaml"), []byte(strings.Join([]string{
		"overrides:",
		"  - name: user-group-membership",
		"    disabled: true",
		"fieldRules:",
		"  - role: reference",
		"    type: user",
		"    field: serviceAccountClientId",
		"    disabled: true",
		"",
	}, "\n")), 0o644))
	reference := FieldRule{Role: FieldRuleReference, Type: "user", Field: "serviceAccountClientId", Target: "client"}

	first, err := NewSpec(filepath.Join(withOverrides, "spec.json"))
	require.NoError(t, err)
	require.NoError(t, InstallDefaultRegistry(filepath.Join(withOverrides, "spec.json"), first))
	_, ok := DefaultRegistry().ByName("user-group-membership")
	require.False(t, ok, "the override file disables the kind")
	require.NotContains(t, first.FieldReferences(), reference)

	second, err := NewSpec(filepath.Join(plain, "spec.json"))
	require.NoError(t, err)
	require.NoError(t, InstallDefaultRegistry(filepath.Join(plain, "spec.json"), second))
	_, ok = DefaultRegistry().ByName("user-group-membership")
	assert.True(t, ok, "the kind is in use again")
	assert.Contains(t, second.FieldReferences(), reference)
	assert.NotEmpty(t, currentSpec.RelationshipParamTypes("user-group-membership"))
}

func TestApplyFieldRuleOverridesRejectsUnknownRole(t *testing.T) {
	err := ApplyFieldRuleOverrides(NewRegistry(), []FieldRule{{Role: "refrence", Type: "user", Field: "x"}})
	require.ErrorContains(t, err, `unknown role "refrence"`)
}
