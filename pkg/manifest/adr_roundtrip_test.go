package manifest_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/pkg/manifest"
	"github.com/thedataflows/keycloak-cli/pkg/output"
)

// replayOnEmpty imports a canonical export, including its explicit parents,
// into a fresh store whose generated IDs do not match those of the source.
// Compare the entire export, not just the fields requested by a subset match.
func replayOnEmpty(t *testing.T, source *fakeKeycloak, service manifest.Service, query manifest.FetchQuery, requiredLinks []string) {
	t.Helper()
	target := newFakeKeycloak(t)
	target.idPrefix = "bbbbbbbb"
	replayBetween(t, source, service, target, newServiceForTest(t, target.URL()), query, requiredLinks)
}

func replayBetween(t *testing.T, source *fakeKeycloak, service manifest.Service, target *fakeKeycloak, copyService manifest.Service, query manifest.FetchQuery, requiredLinks []string) {
	t.Helper()
	export := func(s manifest.Service) ([]manifest.Resource, []manifest.RelationshipOperation) {
		t.Helper()
		report, err := s.Fetch(t.Context(), query)
		require.NoError(t, err)
		require.Empty(t, report.Failures)
		return manifest.NormalizeExport(report)
	}
	resources, relationships := export(service)
	for _, kind := range strings.Split(query.Resources, ",") {
		require.Contains(t, resourceTypes(resources), kind, "missing explicit type %s", kind)
	}
	for _, resource := range resources {
		switch resource.Type {
		case "localization":
			require.Equal(t, "en", resource.Key)
			messages, err := json.Marshal(resource.Data)
			require.NoError(t, err)
			require.JSONEq(t, localizationMessages, string(messages))
		case "abstractpolicy":
			require.Contains(t, []string{"policy", "permission"}, resource.Collection)
		}
	}
	for _, kind := range requiredLinks {
		require.True(t, slices.ContainsFunc(relationships, func(link manifest.RelationshipOperation) bool { return link.Kind == kind }), "missing seed relationship %s", kind)
	}
	// Use the canonical fetch output, including its default field exclusion.
	path := filepath.Join(t.TempDir(), "export.json")
	payload := map[string]any{"resources": output.SanitizeResources(resources, []string{"containerId"})}
	if len(relationships) > 0 {
		payload["relationships"] = relationships
	}
	liveWriteJSON(t, path, payload)
	apply := func(s manifest.Service) manifest.ApplyReport {
		t.Helper()
		loaded, err := manifest.LoadPaths(s.Spec(), []string{path})
		require.NoError(t, err)
		require.Len(t, loaded.Resources, len(resources))
		require.Len(t, loaded.Relationships, len(relationships))
		for i, resource := range resources {
			require.Equal(t, resource.Collection, loaded.Resources[i].Collection, "%s collection", resource.Type)
			require.Equal(t, resource.Key, loaded.Resources[i].Key, "%s key", resource.Type)
			if resource.Type == "localization" {
				require.Equal(t, resource.Data, loaded.Resources[i].Data, "CLI export must keep every message key")
			}
		}
		report, err := s.Apply(t.Context(), loaded.Resources, loaded.Relationships, manifest.ApplyOptions{})
		require.NoError(t, err)
		require.Zero(t, report.Failed, "%v", report.Results)
		require.Zero(t, conformanceActions(report)["warning"], "%v", report.Results)
		return report
	}
	equal := func(s manifest.Service) {
		t.Helper()
		objects, links := export(s)
		require.ElementsMatch(t, resources, objects)
		require.ElementsMatch(t, relationships, links)
	}
	unchanged := func(fk *fakeKeycloak, s manifest.Service) {
		t.Helper()
		before := fk.Snapshot()
		fk.ResetRequests()
		require.Zero(t, conformanceActions(apply(s))["created"])
		require.Empty(t, fk.Writes())
		require.Equal(t, before, fk.Snapshot())
		equal(s)
	}
	unchanged(source, service)
	require.Empty(t, target.Objects(service.Spec().RealmCollectionPath()))
	require.Positive(t, conformanceActions(apply(copyService))["created"])
	equal(copyService)
	unchanged(target, copyService)
}

// Build only the selected types and their dependencies on the source.
// Unlike the cross-ID matrix, the destination has no realm or dependencies.
func TestADR3MixedSubsetsOnEmptyServer(t *testing.T) {
	type selection struct {
		name  string
		types string
		links []string
	}
	cases := []selection{
		{types: "realm"},
		{types: "realm,client,protocolmapper,clientscope"},
		{types: "realm,identityprovider,authenticationflow,identityprovidermapper"},
		{types: "realm,component,client"},
		{types: "realm,user,group,organization", links: []string{"user-group-membership", "organization-member"}},
		{types: "realm,user,client,role", links: []string{"user-realm-role-mapping", "user-client-role-mapping"}},
	}
	fixed := len(cases)
	// Count requested subsets separately: adding parents can produce the same export types.
	expanded := make(map[string]bool)
	add := func(requested ...string) {
		types := append([]string{"realm"}, requested...)
		if slices.Contains(types, "protocolmapper") || slices.Contains(types, "role") {
			types = append(types, "client")
		}
		if slices.Contains(types, "identityprovidermapper") {
			types = append(types, "identityprovider")
		}
		if slices.Contains(types, "identityprovider") {
			types = append(types, "authenticationflow")
		}
		slices.Sort(types)
		types = slices.Compact(types)
		tc := selection{name: "subset/" + strings.Join(requested, ","), types: strings.Join(types, ",")}
		if slices.Contains(types, "user") {
			if slices.Contains(types, "group") {
				tc.links = append(tc.links, "user-group-membership")
			}
			if slices.Contains(types, "organization") {
				tc.links = append(tc.links, "organization-member")
			}
			if slices.Contains(types, "role") {
				tc.links = append(tc.links, "user-realm-role-mapping", "user-client-role-mapping")
			}
		}
		expanded[tc.types] = true
		cases = append(cases, tc)
	}
	fixture, _ := conformanceManifest(false)
	types := slices.DeleteFunc(resourceTypes(fixture), func(kind string) bool { return kind == "realm" })
	slices.Sort(types)
	types = slices.Compact(types)
	for i, first := range types {
		add(first)
		for _, second := range types[i+1:] {
			add(first, second)
		}
	}
	require.Equal(t, 66, len(cases)-fixed, "all single types and pairs of the fixture")
	selectedSets := len(expanded)
	for _, tc := range cases[:fixed] {
		kinds := strings.Split(tc.types, ",")
		slices.Sort(kinds)
		expanded[strings.Join(kinds, ",")] = true
	}
	t.Logf("%d selections (%d singles, %d pairs) give %d distinct type sets with prerequisites; including %d fixed cases: %d cases, %d distinct type sets",
		len(cases)-fixed, len(types), len(cases)-fixed-len(types), selectedSets, fixed, len(cases), len(expanded))
	for _, tc := range cases {
		if tc.name == "" {
			tc.name = tc.types
		}
		t.Run(tc.name, func(t *testing.T) {
			source := newFakeKeycloak(t)
			svc := newServiceForTest(t, source.URL())
			resources, links := conformanceManifest(false)
			types := strings.Split(tc.types, ",")
			resources = slices.DeleteFunc(resources, func(r manifest.Resource) bool { return !slices.Contains(types, r.Type) })
			links = slices.DeleteFunc(links, func(r manifest.RelationshipOperation) bool { return !slices.Contains(tc.links, r.Kind) })
			require.Len(t, links, len(tc.links))
			seed, err := svc.Apply(t.Context(), resources, links, manifest.ApplyOptions{})
			require.NoError(t, err)
			require.Zero(t, seed.Failed)
			replayOnEmpty(t, source, svc, manifest.FetchQuery{Realm: "demo", Resources: tc.types, IncludeRelationships: true, FullRepresentation: true, Depth: 1}, tc.links)
		})
	}
}

// A singleton is present when its owner exists. It has no POST or item ID.
// Actions and execution lists use a separate collection GET for discovery.
type replaySetting struct {
	kind, path, initial, changed string
}

// Localization uses arbitrary message keys, not resource metadata.
const localizationMessages = `{"loginTitle":"Welcome","id":"Identifier","realm":"Realm name","containerId":"Container"}`

var replaySettings = []replaySetting{
	{"clientpolicies", "client-policies/policies", `{}`, `{"policies":[{"name":"policy-a","enabled":true}]}`},
	{"clientprofiles", "client-policies/profiles", `{}`, `{"profiles":[{"name":"profile-a"}]}`},
	{"clienttypes", "client-types", `{}`, `{"client-types":[{"name":"type-a"}]}`},
	{"upconfig", "users/profile", `{}`, `{"groups":[{"name":"profile-group"}]}`},
	{"realmeventsconfig", "events/config", `{"eventsEnabled":false}`, `{"eventsEnabled":true}`},
	{"managementpermissionreference", "users-management-permissions", `{"enabled":false}`, `{"enabled":true}`},
	{"resourceserver", "clients/{client-uuid}/authz/resource-server", `{"policyEnforcementMode":"ENFORCING"}`, `{"policyEnforcementMode":"PERMISSIVE"}`},
	{"requiredactionprovider", "authentication/required-actions/VERIFY_EMAIL", `{"alias":"VERIFY_EMAIL","enabled":false}`, `{"alias":"VERIFY_EMAIL","enabled":true}`},
	{"requiredactionconfig", "authentication/required-actions/VERIFY_EMAIL/config", `{}`, `{"config":{"key":"changed"}}`},
	{"authenticationexecutioninfo", "authentication/flows/browser/executions", `{"alias":"otp","requirement":"DISABLED"}`, `{"alias":"otp","requirement":"REQUIRED"}`},
	{"localization", "localization/en", ``, localizationMessages},
	{"abstractpolicy", "clients/{client-uuid}/authz/resource-server/policy", ``, `{"name":"policy-a","type":"role"}`},
	{"abstractpolicy", "clients/{client-uuid}/authz/resource-server/permission", ``, `{"name":"permission-a","type":"scope"}`},
}

func (setting replaySetting) server(t *testing.T, source bool) (*fakeKeycloak, manifest.Service) {
	t.Helper()
	fk := newFakeKeycloak(t)
	const root = "/admin/realms/demo"
	var mu sync.Mutex
	state := setting.initial
	client := strings.Contains(setting.path, "{client-uuid}")
	if source {
		state = setting.changed
		status, _ := fk.Seed(http.MethodPost, "/admin/realms", map[string]any{"realm": "demo"})
		require.Equal(t, http.StatusCreated, status)
		if client {
			status, _ = fk.Seed(http.MethodPost, root+"/clients", map[string]any{"clientId": "app", "authorizationServicesEnabled": true})
			require.Equal(t, http.StatusCreated, status)
		}
	} else {
		fk.idPrefix = "bbbbbbbb"
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, root+"/") || len(fk.Objects("/admin/realms")) == 0 {
			fk.serve(w, r)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, root+"/")
		route := setting.path
		if client {
			if parents := fk.Objects(root + "/clients"); len(parents) > 0 {
				route = strings.ReplaceAll(route, "{client-uuid}", parents[0]["id"].(string))
			}
		}
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodGet {
			switch {
			case path == "authentication/required-actions" && setting.kind == "requiredactionprovider":
				fakeWrite(w, 200, []json.RawMessage{json.RawMessage(state)})
				return
			case path == "authentication/required-actions" && setting.kind == "requiredactionconfig":
				fakeWrite(w, 200, []map[string]string{{"alias": "VERIFY_EMAIL"}})
				return
			case path == "authentication/flows" && setting.kind == "authenticationexecutioninfo":
				fakeWrite(w, 200, []map[string]string{{"alias": "browser"}})
				return
			case path == "localization" && setting.kind == "localization":
				if state == "" {
					fakeWrite(w, 200, []string{})
				} else {
					fakeWrite(w, 200, []string{"en"})
				}
				return
			}
		}
		if path != route {
			if setting.kind == "abstractpolicy" && strings.Contains(path, "/authz/resource-server/") && r.Method == http.MethodPost {
				http.Error(w, "wrong authorization endpoint", http.StatusBadRequest)
				return
			}
			fk.serve(w, r)
			return
		}
		fk.mu.Lock()
		fk.requests = append(fk.requests, fakeRequest{Method: r.Method, Path: r.URL.Path})
		fk.mu.Unlock()
		if r.Method == http.MethodGet {
			switch {
			case setting.kind == "authenticationexecutioninfo" || setting.kind == "abstractpolicy":
				list := []json.RawMessage{}
				if state != "" {
					list = append(list, json.RawMessage(state))
				}
				fakeWrite(w, 200, list)
			case state == "":
				http.NotFound(w, r)
			default:
				fakeWrite(w, 200, json.RawMessage(state))
			}
			return
		}
		method := http.MethodPut
		if setting.initial == "" {
			method = http.MethodPost
		}
		if r.Method != method {
			http.Error(w, "wrong method", 405)
			return
		}
		var body json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if setting.kind == "abstractpolicy" {
			if err := json.Unmarshal(body, &state); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
		} else {
			state = string(body)
		}
		if !assert.JSONEq(t, setting.changed, state) {
			http.Error(w, "incorrect setting", 400)
			return
		}
		if setting.kind == "abstractpolicy" {
			w.WriteHeader(http.StatusCreated)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(func() {
		srv.Close()
		if !t.Failed() {
			require.JSONEq(t, setting.changed, state)
		}
	})
	return fk, newServiceForTest(t, srv.URL)
}

func TestADR3WritableSettings(t *testing.T) {
	for _, setting := range replaySettings {
		name := setting.kind
		if name == "abstractpolicy" {
			name += setting.path[strings.LastIndex(setting.path, "/"):]
		}
		t.Run(name, func(t *testing.T) {
			source, a := setting.server(t, true)
			target, b := setting.server(t, false)
			types := "realm," + setting.kind
			if strings.Contains(setting.path, "{client-uuid}") {
				types += ",client"
			}
			query := manifest.FetchQuery{Realm: "demo", Resources: types, FullRepresentation: true}
			replayBetween(t, source, a, target, b, query, nil)
		})
	}
}
