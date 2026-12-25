package manifest_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// TestConformance_RelationshipKindsAreFetched is the evidence for ADR 0005
// gap 1: each relationship kind of the registry that has data on the server
// is in the fetch output. The kinds come from the spec patterns; a kind that
// this test does not seed fails the test, so a new registry kind needs a seed.
func TestConformance_RelationshipKindsAreFetched(t *testing.T) {
	fk, service, kinds, org, group, orgGroup := seedRelationshipKinds(t)

	report, err := service.Fetch(context.Background(), manifest.FetchQuery{Realm: "demo", Resources: "relationships", IncludeRelationships: true})
	require.NoError(t, err)
	assert.Empty(t, report.Failures)

	fetched := map[string]int{}
	for _, rel := range report.Relationships {
		fetched[rel.Kind]++
	}
	var missing []string
	for _, kind := range kinds {
		if fetched[kind] == 0 {
			missing = append(missing, kind)
		}
	}
	assert.Empty(t, missing, "kinds with data on the server that are not in the fetch output (fetched: %v)", fetched)

	// The parents are real pairs: no request names a realm group under an
	// organization, or a group of an organization under the realm.
	for _, request := range fk.Requests() {
		assert.NotContains(t, request.Path, "/organizations/"+org+"/groups/"+group, "a realm group is not a group of the organization")
		assert.NotContains(t, request.Path, "/admin/realms/demo/groups/"+orgGroup, "an organization group is not addressed through the realm group API")
	}
}

// TestConformance_RelationshipFetchWithRenamedPathParameters is the evidence
// that relationship fetch takes no path parameter name from the code: on a
// copy of the spec with all path parameters renamed, {realm} included, it
// returns the same relationships as on the bundled spec.
func TestConformance_RelationshipFetchWithRenamedPathParameters(t *testing.T) {
	fk, service, _, _, _, _ := seedRelationshipKinds(t)

	raw, err := os.ReadFile(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
	var doc map[string]interface{}
	require.NoError(t, json.Unmarshal(raw, &doc))
	rename := func(name string) string { return fmt.Sprintf("p%x", name) }
	renameParams := func(node interface{}) {
		params, _ := node.([]interface{})
		for _, entry := range params {
			if param, _ := entry.(map[string]interface{}); param["in"] == "path" {
				param["name"] = rename(param["name"].(string))
			}
		}
	}
	placeholder := regexp.MustCompile(`\{[^/{}]*\}`)
	renamed := map[string]interface{}{}
	for path, rawItem := range doc["paths"].(map[string]interface{}) {
		item := rawItem.(map[string]interface{})
		renameParams(item["parameters"])
		for _, rawOp := range item {
			if op, ok := rawOp.(map[string]interface{}); ok {
				renameParams(op["parameters"])
			}
		}
		renamed[placeholder.ReplaceAllStringFunc(path, func(p string) string { return "{" + rename(p[1:len(p)-1]) + "}" })] = item
	}
	doc["paths"] = renamed
	out, err := json.Marshal(doc)
	require.NoError(t, err)
	specPath := filepath.Join(t.TempDir(), "renamed.spec.json")
	require.NoError(t, os.WriteFile(specPath, out, 0o600))
	renamedService, err := manifest.NewService(manifest.Config{BaseURL: fk.URL(), SpecPath: specPath, Timeout: time.Second})
	require.NoError(t, err)

	relationships := func(service manifest.Service) []string {
		t.Helper()
		report, err := service.Fetch(context.Background(), manifest.FetchQuery{Realm: "demo", Resources: "relationships", IncludeRelationships: true})
		require.NoError(t, err)
		assert.Empty(t, report.Failures)
		var lines []string
		for _, rel := range report.Relationships {
			lines = append(lines, rel.Kind+" "+rel.Method+" "+rel.Path+" "+string(rel.Data))
		}
		sort.Strings(lines)
		return lines
	}
	require.Equal(t, rename("realm"), renamedService.Spec().RealmParam(), "the second service uses the renamed spec")
	want := relationships(service)
	require.NotEmpty(t, want)
	t.Logf("%d relationships on each spec", len(want))
	assert.Equal(t, want, relationships(renamedService))
}

// seedRelationshipKinds starts a fake server with one relationship of each
// kind that the fake can hold. It returns the kinds that have data, and the
// ids of the organization, the realm group and the top organization group.
func seedRelationshipKinds(t *testing.T) (*fakeKeycloak, manifest.Service, []string, string, string, string) {
	t.Helper()
	fk := newFakeKeycloak(t)
	const realm = "/admin/realms/demo"
	seed := func(method, path string, body interface{}) string {
		t.Helper()
		status, id := fk.Seed(method, path, body)
		require.Less(t, status, 300, "seed %s %s", method, path)
		return id
	}
	named := func(collection, name string) map[string]interface{} {
		t.Helper()
		for _, object := range fk.Objects(collection) {
			if object["name"] == name {
				return map[string]interface{}{"id": object["id"], "name": name}
			}
		}
		t.Fatalf("no object %q in %s", name, collection)
		return nil
	}
	list := func(items ...map[string]interface{}) []map[string]interface{} { return items }

	seed("POST", "/admin/realms", map[string]interface{}{"realm": "demo"})
	user := seed("POST", realm+"/users", map[string]interface{}{"username": "alice"})
	group := seed("POST", realm+"/groups", map[string]interface{}{"name": "devs"})
	seed("POST", realm+"/roles", map[string]interface{}{"name": "viewer"})
	seed("POST", realm+"/roles", map[string]interface{}{"name": "editor"})
	viewer, editor := named(realm+"/roles", "viewer"), named(realm+"/roles", "editor")
	app := seed("POST", realm+"/clients", map[string]interface{}{"clientId": "app"})
	api := seed("POST", realm+"/clients", map[string]interface{}{"clientId": "api"})
	seed("POST", realm+"/clients/"+app+"/roles", map[string]interface{}{"name": "reader"})
	seed("POST", realm+"/clients/"+api+"/roles", map[string]interface{}{"name": "writer"})
	reader := named(realm+"/clients/"+app+"/roles", "reader")
	writer := named(realm+"/clients/"+api+"/roles", "writer")
	scope := seed("POST", realm+"/client-scopes", map[string]interface{}{"name": "profile-x", "protocol": "openid-connect"})
	org := seed("POST", realm+"/organizations", map[string]interface{}{"name": "acme", "alias": "acme"})
	orgGroup := seed("POST", realm+"/organizations/"+org+"/groups", map[string]interface{}{"name": "org-top"})
	orgChild := seed("POST", realm+"/organizations/"+org+"/groups/"+orgGroup+"/children", map[string]interface{}{"name": "org-child"})
	seed("POST", realm+"/identity-provider/instances", map[string]interface{}{"alias": "corp", "providerId": "oidc"})

	// One seed for each relationship kind. The key is the kind name.
	seeds := map[string]func(){
		"user-group-membership":   func() { seed("PUT", realm+"/users/"+user+"/groups/"+group, nil) },
		"user-realm-role-mapping": func() { seed("POST", realm+"/users/"+user+"/role-mappings/realm", list(viewer)) },
		"user-client-role-mapping": func() {
			seed("POST", realm+"/users/"+user+"/role-mappings/clients/"+app, list(reader))
		},
		// The two identity provider links name the provider by its alias.
		"user-federated-identity": func() {
			seed("POST", realm+"/users/"+user+"/federated-identity/corp", map[string]interface{}{"identityProvider": "corp", "userId": "ext-1", "userName": "alice"})
		},
		"organization-identity-provider": func() { seed("POST", realm+"/organizations/"+org+"/identity-providers", "corp") },
		"group-realm-role-mapping":       func() { seed("POST", realm+"/groups/"+group+"/role-mappings/realm", list(viewer)) },
		"group-client-role-mapping": func() {
			seed("POST", realm+"/groups/"+group+"/role-mappings/clients/"+app, list(reader))
		},
		"role-composite-mapping": func() {
			seed("POST", realm+"/roles-by-id/"+viewer["id"].(string)+"/composites", list(editor))
		},
		// R1a: a composite of a client role, read through the roles of that client.
		"client-role-composite": func() {
			seed("POST", realm+"/clients/"+app+"/roles/reader/composites", list(editor))
		},
		"client-scope-realm-role-mapping": func() {
			seed("POST", realm+"/client-scopes/"+scope+"/scope-mappings/realm", list(viewer))
		},
		"client-scope-client-role-mapping": func() {
			seed("POST", realm+"/client-scopes/"+scope+"/scope-mappings/clients/"+api, list(writer))
		},
		"client-realm-scope-mapping": func() {
			seed("POST", realm+"/clients/"+app+"/scope-mappings/realm", list(viewer))
		},
		// R1b: two placeholders of the type client in one path.
		"client-client-scope-mapping": func() {
			seed("POST", realm+"/clients/"+app+"/scope-mappings/clients/"+api, list(writer))
		},
		"organization-member": func() { seed("POST", realm+"/organizations/"+org+"/members", user) },
		// R1c: the groups of an organization, also below the top level.
		"organization-group-member": func() {
			seed("PUT", realm+"/organizations/"+org+"/groups/"+orgChild+"/members/"+user, nil)
		},
		"organization-group-child": func() {}, // org-child under org-top, seeded above
		"organization-group-realm-role-mapping": func() {
			seed("POST", realm+"/organizations/"+org+"/groups/"+orgChild+"/role-mappings/realm", list(viewer))
		},
		"organization-group-client-role-mapping": func() {
			seed("POST", realm+"/organizations/"+org+"/groups/"+orgChild+"/role-mappings/clients/"+app, list(reader))
		},
		"default-group-membership":    func() { seed("PUT", realm+"/default-groups/"+group, nil) },
		"realm-default-client-scope":  func() { seed("PUT", realm+"/default-default-client-scopes/"+scope, nil) },
		"realm-optional-client-scope": func() { seed("PUT", realm+"/default-optional-client-scopes/"+scope, nil) },
		"client-default-scope": func() {
			seed("PUT", realm+"/clients/"+app+"/default-client-scopes/"+scope, nil)
		},
		"client-optional-scope": func() {
			seed("PUT", realm+"/clients/"+api+"/optional-client-scopes/"+scope, nil)
		},
	}

	service := newServiceForTest(t, fk.URL())
	patterns, err := service.Spec().DiscoverRelationshipPatterns()
	require.NoError(t, err)
	var kinds []string
	for _, pattern := range patterns {
		seedKind, ok := seeds[pattern.Kind]
		require.True(t, ok, "relationship kind %q has no seed in this test", pattern.Kind)
		if seedKind != nil {
			kinds = append(kinds, pattern.Kind)
			seedKind()
		}
	}
	sort.Strings(kinds)
	fk.ResetRequests()
	return fk, service, kinds, org, group, orgGroup
}

// TestConformance_ServiceAccountRoleMappingsAreFetched is the evidence for
// ADR 0005 gap 2 (fetch side): the user list does not have the service
// account user of a client, so fetch reads that user through the client, and
// only for a client that has service accounts enabled.
func TestConformance_ServiceAccountRoleMappingsAreFetched(t *testing.T) {
	var gets []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gets = append(gets, r.URL.Path)
		switch r.URL.Path {
		case "/admin/realms/demo/users":
			writeJSON(t, w, []map[string]interface{}{{"id": "u-alice", "username": "alice"}})
		case "/admin/realms/demo/clients":
			writeJSON(t, w, []map[string]interface{}{
				{"id": "c-bot", "clientId": "bot", "serviceAccountsEnabled": true},
				{"id": "c-web", "clientId": "web", "serviceAccountsEnabled": false},
			})
		case "/admin/realms/demo/clients/c-bot/service-account-user":
			writeJSON(t, w, map[string]interface{}{"id": "u-sa", "username": "service-account-bot"})
		case "/admin/realms/demo/users/u-sa/role-mappings/realm":
			writeJSON(t, w, []map[string]interface{}{{"id": "r-1", "name": "auditor"}})
		default:
			writeJSON(t, w, []map[string]interface{}{})
		}
	}))
	defer server.Close()

	service := newServiceForTest(t, server.URL)
	report, err := service.Fetch(context.Background(), manifest.FetchQuery{Realm: "demo", Resources: "relationships", IncludeRelationships: true})
	require.NoError(t, err)
	assert.Empty(t, report.Failures)

	var paths []string
	for _, rel := range report.Relationships {
		paths = append(paths, rel.Kind+" "+rel.Path)
	}
	assert.Contains(t, paths, "user-realm-role-mapping demo/users/u-sa/role-mappings/realm")
	assert.NotContains(t, strings.Join(gets, "\n"), "/clients/c-web/service-account-user", "no request for a client without service accounts")
}
