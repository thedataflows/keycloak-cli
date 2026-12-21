package cmd

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Issue 0070: compare must select the realm of its input.
//
//   - With --realm A, input of A and B compares only A: no object of B is read
//     from A, and no relationship of B is sent to A.
//   - With no --realm and input of two realms, the command asks for one.
//   - A relationship path holds the realm escaped once (team%20one is the realm
//     "team one"; a%2520b is the realm "a%20b"). The inferred realm and the
//     selection decode it once, never twice.
//   - A realm that is not in the input cannot give a match, even when that realm
//     is empty on the server (gamma).
//
// The server holds a few realms. The test reads the realms that the command
// requests (the request path, decoded once by the server), so a wrong or a
// double-decoded realm shows as a wrong request, not only as a mismatch.
// The red_* cases fail on the current source. The control_* cases pass today and
// must keep passing after the fix (a fix that drops inputs, decodes twice or
// matches an empty selection turns them red).
func TestAudit0070SelectRealmForComparisonInput(t *testing.T) {
	user := func(realm, name string) string { return audit0070User(realm, name, true) }
	group := audit0070Group

	cases := []struct {
		name      string
		flag      string   // --realm
		resources []string // resources of the input
		links     []string // relationship paths of the input
		wantRealm string   // a match, and every request goes to this realm
		wantErr   string   // an error with this text, and no match in the report
		forbid    []string // realms with no request
		quiet     bool     // no request at all
	}{
		// Decoded and encoded names.
		{name: "control_decoded_resource_realm_alone_is_inferred",
			resources: []string{user("team one", "alice")}, wantRealm: "team one"},
		{name: "control_decoded_relationship_path_alone_is_inferred",
			links: []string{"team one/users/alice/groups/devs"}, wantRealm: "team one"},
		{name: "red_encoded_relationship_path_alone_is_decoded_once",
			links: []string{"team%20one/users/alice/groups/devs"}, wantRealm: "team one"},
		{name: "red_encoded_relationship_and_decoded_resource_are_one_realm",
			resources: []string{user("team one", "alice"), group("team one", "devs")},
			links:     []string{"team%20one/users/alice/groups/devs"}, wantRealm: "team one"},
		{name: "red_literal_percent_realm_is_not_decoded_twice_with_resource",
			resources: []string{user("a%20b", "alice"), group("a%20b", "devs")},
			links:     []string{"a%2520b/users/alice/groups/devs"}, wantRealm: "a%20b"},
		{name: "red_literal_percent_realm_is_not_decoded_twice_alone",
			links: []string{"a%2520b/users/alice/groups/devs"}, wantRealm: "a%20b"},
		{name: "control_decoded_selection_matches_encoded_relationship_path", flag: "team one",
			links: []string{"team%20one/users/alice/groups/devs"}, wantRealm: "team one"},
		{name: "control_literal_percent_selection_matches_once_encoded_path", flag: "a%20b",
			links: []string{"a%2520b/users/alice/groups/devs"}, wantRealm: "a%20b"},

		// Mixed resources.
		{name: "red_mixed_resources_select_alpha", flag: "alpha",
			resources: []string{user("alpha", "alice"), user("beta", "bob")},
			wantRealm: "alpha"},
		{name: "red_mixed_resources_select_beta", flag: "beta",
			resources: []string{user("alpha", "alice"), user("beta", "bob")},
			wantRealm: "beta"},
		{name: "control_mixed_selection_still_reports_a_difference", flag: "alpha",
			resources: []string{audit0070User("alpha", "alice", false), user("beta", "bob")},
			wantErr:   "comparison failed", forbid: []string{"beta"}},
		{name: "control_mixed_resources_without_selection_ask_for_a_realm",
			resources: []string{user("alpha", "alice"), user("beta", "bob")},
			wantErr:   "--realm", quiet: true},

		// Mixed resources and relationships.
		{name: "red_mixed_resources_and_links_select_alpha", flag: "alpha",
			resources: []string{user("alpha", "alice"), group("alpha", "devs"), user("beta", "bob"), group("beta", "ops")},
			links:     []string{"alpha/users/alice/groups/devs", "beta/users/bob/groups/ops"},
			wantRealm: "alpha"},
		{name: "red_mixed_resources_and_links_select_beta", flag: "beta",
			resources: []string{user("alpha", "alice"), group("alpha", "devs"), user("beta", "bob"), group("beta", "ops")},
			links:     []string{"alpha/users/alice/groups/devs", "beta/users/bob/groups/ops"},
			wantRealm: "beta"},
		{name: "control_resource_and_link_of_two_realms_without_selection_ask_for_a_realm",
			resources: []string{user("alpha", "alice")},
			links:     []string{"beta/users/bob/groups/ops"},
			wantErr:   "--realm", quiet: true},

		// Relationships alone.
		{name: "control_relationship_alone_infers_its_realm",
			links: []string{"alpha/users/alice/groups/devs"}, wantRealm: "alpha"},
		{name: "red_mixed_relationships_select_alpha", flag: "alpha",
			links:     []string{"alpha/users/alice/groups/devs", "beta/users/bob/groups/ops"},
			wantRealm: "alpha"},
		{name: "control_mixed_relationships_without_selection_ask_for_a_realm",
			links:   []string{"alpha/users/alice/groups/devs", "beta/users/bob/groups/ops"},
			wantErr: "--realm", quiet: true},

		// Absent realm: no selection and no match.
		{name: "red_object_with_no_realm_does_not_name_a_realm",
			resources: []string{user("", "alice")},
			wantErr:   "realm", quiet: true},
		{name: "control_selected_realm_absent_from_resources_is_no_match", flag: "gamma",
			resources: []string{user("alpha", "alice"), user("beta", "bob")},
			wantErr:   "", forbid: []string{"alpha", "beta"}},
		{name: "control_selected_realm_absent_from_relationships_is_no_match", flag: "gamma",
			links:   []string{"alpha/users/alice/groups/devs"},
			wantErr: "", forbid: []string{"alpha"}},
		{name: "control_encoded_spelling_is_not_the_realm_of_the_decoded_path", flag: "team%20one",
			links:   []string{"team%20one/users/alice/groups/devs"},
			wantErr: "", forbid: []string{"team one"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server, requests := audit0070Server(t)
			input := writeTestFile(t, "input.json", audit0070Input(tc.resources, tc.links))
			reportPath := filepath.Join(t.TempDir(), "report.json")
			cmd := &CompareCmd{InputFiles: []string{input}, Realm: tc.flag, Format: "json", Output: reportPath}

			err := cmd.Run(nil, testCLI(t, server.URL))

			seen := requests()
			realms := audit0070RequestedRealms(seen)
			report, readErr := os.ReadFile(reportPath)
			if tc.wantRealm != "" {
				assert.Equal(t, []string{tc.wantRealm}, realms, "realms requested: %v", seen)
				require.NoError(t, err)
				require.NoError(t, readErr)
				assert.Contains(t, string(report), `"match": true`)
				return
			}
			require.Error(t, err, "realms requested: %v", seen)
			assert.ErrorContains(t, err, tc.wantErr)
			if readErr == nil {
				assert.NotContains(t, string(report), `"match": true`)
			}
			if tc.quiet {
				assert.Empty(t, seen, "the command asks for a realm before any request")
			}
			for _, realm := range tc.forbid {
				assert.NotContains(t, realms, realm, "requests: %v", seen)
			}
		})
	}
}

// audit0070Held is what the server holds for each realm: one user that is a
// member of one group. gamma exists and is empty, so an empty selection that
// compares nothing would be a false match.
var audit0070Held = map[string]struct{ user, group string }{
	"alpha":    {"alice", "devs"},
	"beta":     {"bob", "ops"},
	"team one": {"alice", "devs"},
	"a%20b":    {"alice", "devs"},
	"gamma":    {},
}

// audit0070Server answers the reads of a comparison from audit0070Held and
// records each request. A realm that it does not hold answers 404. It fails the
// test on a write.
func audit0070Server(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, r.Method+" "+r.URL.Path)
		mu.Unlock()
		rest, underRealms := strings.CutPrefix(r.URL.Path, "/admin/realms/")
		realm, tail, _ := strings.Cut(rest, "/")
		held, known := audit0070Held[realm]
		switch {
		case r.Method != http.MethodGet:
			t.Errorf("a comparison must not write: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusMethodNotAllowed)
		case !underRealms || !known:
			http.NotFound(w, r)
		case tail == "users":
			users := []map[string]any{}
			if held.user != "" {
				users = append(users, map[string]any{"id": "id-" + held.user, "username": held.user, "enabled": true})
			}
			writeCompareJSON(t, w, users)
		case tail == "groups":
			groups := []map[string]any{}
			if held.group != "" {
				groups = append(groups, map[string]any{"id": "id-" + held.group, "name": held.group})
			}
			writeCompareJSON(t, w, groups)
		case held.user != "" && tail == "users/id-"+held.user+"/groups":
			writeCompareJSON(t, w, []map[string]any{{"id": "id-" + held.group, "name": held.group}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(requests)
	}
}

// audit0070RequestedRealms returns the sorted realms of the requests. The path
// is decoded once by the server: a realm sent as team%20one shows as "team one".
func audit0070RequestedRealms(requests []string) []string {
	var realms []string
	for _, request := range requests {
		_, path, _ := strings.Cut(request, " ")
		rest, underRealms := strings.CutPrefix(path, "/admin/realms/")
		realm, _, _ := strings.Cut(rest, "/")
		if !underRealms {
			realm = "(not a realm path) " + path
		}
		if !slices.Contains(realms, realm) {
			realms = append(realms, realm)
		}
	}
	slices.Sort(realms)
	return realms
}

func audit0070User(realm, name string, enabled bool) string {
	return fmt.Sprintf(`{"type":"user","realm":%q,"data":{"username":%q,"enabled":%t}}`, realm, name, enabled)
}

func audit0070Group(realm, name string) string {
	return fmt.Sprintf(`{"type":"group","realm":%q,"data":{"name":%q}}`, realm, name)
}

func audit0070Membership(path string) string {
	return fmt.Sprintf(`{"kind":"user-group-membership","path":%q}`, path)
}

func audit0070Input(resources, links []string) string {
	members := make([]string, 0, len(links))
	for _, path := range links {
		members = append(members, audit0070Membership(path))
	}
	return fmt.Sprintf(`{"resources":[%s],"relationships":[%s]}`, strings.Join(resources, ","), strings.Join(members, ","))
}
