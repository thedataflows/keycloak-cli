package kcapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// defaultsSpec returns a spec with no paths and with the built-in registry
// and tables.
func defaultsSpec() *Spec {
	spec := &Spec{}
	spec.bind(newKnowledge())
	return spec
}

// tablesSpec returns a spec with no paths and with the registry and the
// tables of the given override files.
func tablesSpec(t *testing.T, files map[string]string) *Spec {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644))
	}
	k, err := loadKnowledge(filepath.Join(dir, "spec.json"))
	require.NoError(t, err)
	spec := &Spec{}
	spec.bind(k)
	return spec
}

func bundledSpec(t *testing.T) *Spec {
	t.Helper()
	spec, err := NewSpecFromBytes(realSpecBytes(t))
	require.NoError(t, err)
	return spec
}

// The root type is the type of the realm placeholder of the spec.
func TestSpec_RootTypeAndRootResource(t *testing.T) {
	spec := bundledSpec(t)
	assert.Equal(t, "realm", spec.RootType())
	assert.Equal(t, Resource{Type: "realm", Realm: "demo", Data: map[string]interface{}{"realm": "demo"}}, spec.RootResource("demo"))
}

// ADR 0005: the knowledge that pkg/manifest had in its code is a field rule
// of the registry, and the spec accessors give it.
func TestFieldRules_KnowledgeRolesOfTheRegistry(t *testing.T) {
	spec := bundledSpec(t)

	assert.Equal(t, map[string][]string{"attributes": {"client.session.idle.timeout", "client.session.max.lifespan"}}, spec.NotPortableKeys("client"))
	assert.Empty(t, spec.NotPortableKeys("clientscope"))

	assert.True(t, spec.NeedsFullRepresentation("organization"))
	assert.False(t, spec.NeedsFullRepresentation("user"))

	assert.Equal(t, []string{"attributes"}, spec.MergedFields("realm"))
	assert.Equal(t, []string{"attributes"}, spec.MergedFields("client"), "the server keeps its own keys in the attributes of a client")
	assert.Empty(t, spec.MergedFields("user"))

	assert.Equal(t, map[string][]string{"domains": {"verified"}}, spec.ServerDefaultKeys("organization"))
	assert.Equal(t, map[string][]string{"protocolMappers": {"consentRequired"}}, spec.ServerDefaultKeys("client"))
	assert.Equal(t, map[string][]string{"protocolMappers": {"consentRequired"}}, spec.ServerDefaultKeys("clientscope"))
	assert.Empty(t, spec.ServerDefaultKeys("user"))

	for _, resourceType := range []string{"authenticationflow", "client", "group", "realm", "protocolmapper"} {
		assert.Equal(t, []string{"id"}, spec.OmitOnCreateFields(resourceType), resourceType)
	}
	assert.Empty(t, spec.OmitOnCreateFields("user"))

	assert.Contains(t, spec.FieldReferences(), FieldRule{Role: FieldRuleReference, Type: "user", Field: "federationLink", Target: "component", ByID: true})
	assert.Contains(t, spec.FieldReferences(), FieldRule{Role: FieldRuleReference, Type: "client", Field: "authenticationFlowBindingOverrides", Target: "authenticationflow", ByID: true, MapValues: true})

	// The user disables a rule with the override list.
	require.NoError(t, ApplyFieldRuleOverrides(spec.Registry(), []FieldRule{
		{Role: FieldRuleNotPortable, Type: "client", Field: "attributes", Key: "client.session.idle.timeout", Disabled: true},
		{Role: FieldRuleFullRepresentation, Type: "organization", Disabled: true},
		{Role: FieldRuleOmitOnCreate, Type: "client", Field: "id", Disabled: true},
		{Role: FieldRuleServerDefault, Type: "organization", Field: "domains", Key: "verified", Disabled: true},
		{Role: FieldRuleServerDefault, Type: "client", Field: "protocolMappers", Key: "consentRequired", Disabled: true},
		{Role: FieldRuleMerged, Type: "client", Field: "attributes", Disabled: true},
	}))
	assert.Empty(t, spec.ServerDefaultKeys("organization"))
	assert.Empty(t, spec.ServerDefaultKeys("client"), "the rule is disabled")
	assert.Equal(t, map[string][]string{"protocolMappers": {"consentRequired"}}, spec.ServerDefaultKeys("clientscope"), "the rule of an other type stays")
	assert.Empty(t, spec.MergedFields("client"), "the rule is disabled")
	assert.Equal(t, map[string][]string{"attributes": {"client.session.max.lifespan"}}, spec.NotPortableKeys("client"))
	assert.False(t, spec.NeedsFullRepresentation("organization"))
	assert.Empty(t, spec.OmitOnCreateFields("client"))
}

// A type is a view of a relationship when its collection GET is the read
// path of a relationship kind of the registry.
func TestSpec_IsRelationshipView(t *testing.T) {
	spec := bundledSpec(t)
	contracts, err := spec.ResourceContracts()
	require.NoError(t, err)
	var views []string
	for resourceType := range contracts {
		if spec.IsRelationshipView(resourceType) {
			views = append(views, resourceType)
		}
	}
	sort.Strings(views)
	t.Logf("relationship views: %v", views)
	assert.Contains(t, views, "member")
	for _, resourceType := range []string{"realm", "user", "client", "group", "role", "organization", "clientscope", "identityprovider"} {
		assert.NotContains(t, views, resourceType)
	}

	require.NoError(t, ApplyRelationshipOverrides(spec.Registry(), []RelationshipOverride{{Name: "organization-member", Disabled: true}}))
	assert.False(t, spec.IsRelationshipView("member"), "the kind is disabled")
}

// The server makes some objects: apply does not create them. The names are
// in the built-in table, and built-in-resources.yaml changes them.
func TestSpec_DoNotCreate(t *testing.T) {
	spec := defaultsSpec()
	defaultResource := Resource{Type: "resource", Data: map[string]interface{}{"name": "Default Resource"}}
	assert.True(t, spec.DoNotCreate(defaultResource))
	assert.False(t, spec.DoNotCreate(Resource{Type: "resource", Data: map[string]interface{}{"name": "My Resource"}}))
	assert.False(t, spec.DoNotCreate(Resource{Type: "client", Data: map[string]interface{}{"clientId": "Default Resource"}}))

	overrides := "resources:\n  - type: resource\n    doNotCreate: true\n    names:\n      - Other\n    remove:\n      - Default Resource\n"
	spec = tablesSpec(t, map[string]string{"built-in-resources.yaml": overrides})
	assert.False(t, spec.DoNotCreate(defaultResource))
	assert.True(t, spec.DoNotCreate(Resource{Type: "resource", Data: map[string]interface{}{"name": "Other"}}))
}

// K2: the fields that a create request does not send come from the registry
// (role omit-on-create), and from the spec when the schema has no id.
func TestCreateResource_OmitOnCreateFollowsTheRegistry(t *testing.T) {
	var bodies []map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, body)
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()
	spec := bundledSpec(t)
	client, err := NewRuntimeClient(RuntimeConfig{BaseURL: server.URL, Spec: spec}, staticTokenProvider("x"))
	require.NoError(t, err)
	create := func(resourceType string, data map[string]interface{}) map[string]interface{} {
		t.Helper()
		_, _, err := client.CreateResource(context.Background(), Resource{Type: resourceType, Realm: "demo", Data: data})
		require.NoError(t, err)
		return bodies[len(bodies)-1]
	}

	assert.NotContains(t, create("client", map[string]interface{}{"id": "1", "clientId": "c"}), "id")
	assert.NotContains(t, create("identityprovider", map[string]interface{}{"id": "1", "alias": "a"}), "id", "the schema has no id")
	assert.Contains(t, create("user", map[string]interface{}{"id": "1", "username": "u"}), "id")

	require.NoError(t, ApplyFieldRuleOverrides(spec.Registry(), []FieldRule{{Role: FieldRuleOmitOnCreate, Type: "client", Field: "id", Disabled: true}}))
	assert.Contains(t, create("client", map[string]interface{}{"id": "1", "clientId": "c"}), "id", "the rule is disabled")
}

// B2: a clone keeps the order of each list. A list whose order has no
// meaning is a field rule (role unordered); pkg/manifest sorts only those.
func TestCloneResource_KeepsListOrder(t *testing.T) {
	item := func(name string) interface{} { return map[string]interface{}{"name": name} }
	resource := Resource{Type: "authenticationflow", Realm: "demo", Data: map[string]interface{}{
		"alias":                    "browser",
		"authenticationExecutions": []interface{}{item("z"), item("a"), item("m")},
	}}
	assert.Equal(t, []interface{}{item("z"), item("a"), item("m")}, defaultsSpec().CloneResource(resource, nil).Data["authenticationExecutions"])
}
