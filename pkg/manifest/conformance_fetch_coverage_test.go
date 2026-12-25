package manifest_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// collectionTypes lists the resource types of the spec that have a GET on a
// collection path (a path that does not end in a placeholder).
func collectionTypes(t *testing.T, spec *kcapi.Spec) map[string]kcapi.OperationContract {
	t.Helper()
	contracts, err := spec.ResourceContracts()
	require.NoError(t, err)
	out := map[string]kcapi.OperationContract{}
	for resourceType := range contracts {
		op, err := spec.Resolver().ResolveResourceOperation(resourceType, "", http.MethodGet, kcapi.OperationCollection)
		if err != nil || strings.HasSuffix(op.Path, "}") {
			continue
		}
		out[resourceType] = op
	}
	return out
}

// TestConformance_EveryCollectionTypeIsFetchable is the evidence for ADR 0004
// gaps 2 and 3: each resource type of the bundled spec that has a collection
// GET is fetched through the manifest layer with no error, also when the type
// is nested under a parent and when the collection GET returns one object or
// an array of strings. The types come from the spec, not from a list.
func TestConformance_EveryCollectionTypeIsFetchable(t *testing.T) {
	service := newServiceForTest(t, "http://unused.invalid")
	types := collectionTypes(t, service.Spec())
	require.Greater(t, len(types), 60, "the bundled spec has more than 60 types with a collection GET")

	server := newSpecShapedServer(t, service.Spec())
	service = newServiceForTest(t, server.URL)

	names := make([]string, 0, len(types))
	for name := range types {
		names = append(names, name)
	}
	sort.Strings(names)

	var failed []string
	for _, name := range names {
		report, err := service.Fetch(context.Background(), manifest.FetchQuery{Realm: "demo", Resources: name})
		switch {
		case err != nil:
			failed = append(failed, name+" ("+types[name].Path+"): "+err.Error())
		case len(report.Failures) > 0:
			failed = append(failed, name+" ("+types[name].Path+"): "+report.Failures[0].String())
		case len(report.Resources) == 0:
			failed = append(failed, name+" ("+types[name].Path+"): no resource returned")
		}
	}
	assert.Empty(t, failed, "%d of %d types cannot be fetched:\n%s", len(failed), len(names), strings.Join(failed, "\n"))
}

// TestConformance_NestedTypeIsFetchedThroughItsParents is the evidence for
// ADR 0004 gap 2: with no --parent a nested type is fetched through each of
// its parents (all parent types of the spec), and --parent selects one parent
// by name or by id for any nested type.
func TestConformance_NestedTypeIsFetchedThroughItsParents(t *testing.T) {
	fk := newFakeKeycloak(t)
	const realm = "/admin/realms/demo"
	seed := func(path string, body interface{}) string {
		t.Helper()
		status, id := fk.Seed("POST", path, body)
		require.Less(t, status, 300, "seed %s", path)
		return id
	}
	seed("/admin/realms", map[string]interface{}{"realm": "demo"})
	app := seed(realm+"/clients", map[string]interface{}{"clientId": "app"})
	api := seed(realm+"/clients", map[string]interface{}{"clientId": "api"})
	scope := seed(realm+"/client-scopes", map[string]interface{}{"name": "profile-x"})
	mapper := func(name string) map[string]interface{} {
		return map[string]interface{}{"name": name, "protocol": "openid-connect", "protocolMapper": "oidc-usermodel-attribute-mapper"}
	}
	seed(realm+"/clients/"+app+"/protocol-mappers/models", mapper("of-app"))
	seed(realm+"/clients/"+api+"/protocol-mappers/models", mapper("of-api"))
	seed(realm+"/client-scopes/"+scope+"/protocol-mappers/models", mapper("of-scope"))

	service := newServiceForTest(t, fk.URL())
	fetch := func(parent string) map[string]manifest.Resource {
		t.Helper()
		report, err := service.Fetch(context.Background(), manifest.FetchQuery{Realm: "demo", Resources: "protocolmapper", Parent: parent})
		require.NoError(t, err)
		require.Empty(t, report.Failures)
		byName := map[string]manifest.Resource{}
		for _, r := range report.Resources {
			byName[bundledSpec(t).NameOf(r)] = r
		}
		return byName
	}

	all := fetch("")
	require.Len(t, all, 3, "the mappers of each client and of each client scope")
	assert.Equal(t, "client", all["of-app"].ParentType)
	assert.Equal(t, app, all["of-app"].Data["clientUuid"], "the child has the parent reference field")
	assert.Equal(t, "clientscope", all["of-scope"].ParentType)
	assert.Equal(t, scope, all["of-scope"].Data["clientScopeId"])

	fk.ResetRequests()
	byName := fetch("api")
	require.Len(t, byName, 1, "--parent with the name of the client")
	assert.Contains(t, byName, "of-api")
	for _, request := range fk.Requests() {
		assert.NotContains(t, request.Path, "/clients/"+app+"/", "no request under an other parent")
	}

	byID := fetch(scope)
	require.Len(t, byID, 1, "--parent with the id of the client scope")
	assert.Contains(t, byID, "of-scope")
}

// TestConformance_FetchAsksForJSON is the evidence for ADR 0004 gap 4: the
// spec lets the server answer a workflow GET in YAML, and the server does so
// when the request has no Accept header. Fetch asks for JSON.
func TestConformance_FetchAsksForJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/json" {
			w.Header().Set("Content-Type", "application/yaml")
			_, _ = w.Write([]byte("- name: onboarding\n"))
			return
		}
		// The spec declares one workflow object here; the server sends a list.
		writeJSON(t, w, []map[string]interface{}{{"id": "w-1", "name": "onboarding"}})
	}))
	defer server.Close()

	service := newServiceForTest(t, server.URL)
	report, err := service.Fetch(context.Background(), manifest.FetchQuery{Realm: "demo", Resources: "workflow"})
	require.NoError(t, err)
	require.Empty(t, report.Failures)
	require.Len(t, report.Resources, 1)
	assert.Equal(t, "onboarding", report.Resources[0].Data["name"])
}
