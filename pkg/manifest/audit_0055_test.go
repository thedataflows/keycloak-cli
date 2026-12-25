package manifest_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// TestAudit0055DeferredRealmSettingsAndAmbiguousLinksFailBeforePreview is the
// acceptance test of ISSUE 0055. A realm setting that Apply holds for the last
// realm update (browserFlow, defaultRole) must have the type of the update
// contract before any request, in preview and in upload. A name that two groups
// share must fail the relationship in both modes, and the old membership must
// not be planned or sent for removal.
func TestAudit0055DeferredRealmSettingsAndAmbiguousLinksFailBeforePreview(t *testing.T) {
	const realm = "/admin/realms/demo"
	modes := []struct {
		name   string
		dryRun bool
	}{{"preview", true}, {"upload", false}}

	t.Run("deferred realm settings", func(t *testing.T) {
		// The manifest has two objects that the realm update needs, so that an
		// upload that fails late has written before it fails.
		manifestWith := func(deferred map[string]any) []manifest.Resource {
			data := map[string]any{"realm": "demo"}
			maps.Copy(data, deferred)
			return []manifest.Resource{
				{Type: "authenticationflow", Realm: "demo", Data: map[string]any{"alias": "my-browser", "providerId": "basic-flow", "topLevel": true}},
				{Type: "role", Realm: "demo", Data: map[string]any{"name": "staff"}},
				{Type: "realm", Realm: "demo", Data: data},
			}
		}
		newServer := func(t *testing.T) (*fakeKeycloak, manifest.Service) {
			fk := newFakeKeycloak(t)
			gapRealm(t, fk)
			service := newServiceForTest(t, fk.URL())
			fk.ResetRequests()
			return fk, service
		}

		// The update contract has a string for browserFlow and a role object for defaultRole.
		for _, tt := range []struct {
			name  string
			field string
			value any
		}{
			{name: "number for browserFlow", field: "browserFlow", value: float64(7)},
			{name: "scalar for defaultRole", field: "defaultRole", value: "staff"},
		} {
			for _, mode := range modes {
				t.Run(tt.name+"/"+mode.name, func(t *testing.T) {
					fk, service := newServer(t)
					report, err := service.Apply(t.Context(), manifestWith(map[string]any{tt.field: tt.value}), nil, manifest.ApplyOptions{DryRun: mode.dryRun, ContinueOnError: true})
					require.Error(t, err, "the wrong type is a validation error, not a late failure")
					assert.ErrorContains(t, err, tt.field)
					assert.Empty(t, report.Results)
					assert.Empty(t, fk.Requests(), "validation sends no request, not even a read")
				})
			}
		}

		// Positive control: the types of the contract still apply, after the
		// flow and the role that they name. A preview writes nothing.
		valid := map[string]any{"browserFlow": "my-browser", "defaultRole": map[string]any{"name": "staff"}}
		t.Run("control valid settings/preview", func(t *testing.T) {
			fk, service := newServer(t)
			before := fk.Snapshot()
			report, err := service.Apply(t.Context(), manifestWith(valid), nil, manifest.ApplyOptions{DryRun: true, ContinueOnError: true})
			require.NoError(t, err)
			assert.Empty(t, conformanceFailures(report))
			assert.Empty(t, fk.Writes())
			assert.Equal(t, before, fk.Snapshot())
		})
		t.Run("control valid settings/upload", func(t *testing.T) {
			fk, service := newServer(t)
			report, err := service.Apply(t.Context(), manifestWith(valid), nil, manifest.ApplyOptions{ContinueOnError: true})
			require.NoError(t, err)
			assert.Empty(t, conformanceFailures(report))
			requests := fk.Requests()
			flowAt := slices.IndexFunc(requests, func(r fakeRequest) bool {
				return r.Method == http.MethodPost && r.Path == realm+"/authentication/flows"
			})
			roleAt := slices.IndexFunc(requests, func(r fakeRequest) bool {
				return r.Method == http.MethodPost && r.Path == realm+"/roles"
			})
			updateAt := -1 // the last realm update carries the deferred settings
			for i, r := range requests {
				if r.Method == http.MethodPut && r.Path == realm {
					updateAt = i
				}
			}
			require.GreaterOrEqual(t, flowAt, 0, "the flow is created")
			require.GreaterOrEqual(t, roleAt, 0, "the role is created")
			require.GreaterOrEqual(t, updateAt, 0, "the realm is updated")
			assert.Less(t, flowAt, updateAt, "the realm update comes after the flow")
			assert.Less(t, roleAt, updateAt, "the realm update comes after the role")
			var body map[string]any
			require.NoError(t, json.Unmarshal([]byte(requests[updateAt].Body), &body))
			assert.Equal(t, "my-browser", body["browserFlow"])
			role, _ := body["defaultRole"].(map[string]any)
			assert.Equal(t, "staff", role["name"])
		})
	})

	t.Run("ambiguous group replacement", func(t *testing.T) {
		for _, tt := range []struct {
			name      string
			child     string // the name of the child group of "ops"
			ambiguous bool
		}{
			// Positive control: the name is unique, so the replacement runs.
			{name: "control unique names", child: "qa"},
			{name: "two groups named devs", child: "devs", ambiguous: true},
		} {
			for _, mode := range modes {
				t.Run(tt.name+"/"+mode.name, func(t *testing.T) {
					fk := newFakeKeycloak(t)
					gapRealm(t, fk)
					status, aliceID := fk.Seed("POST", realm+"/users", map[string]any{"username": "alice"})
					require.Equal(t, http.StatusCreated, status)
					status, oldID := fk.Seed("POST", realm+"/groups", map[string]any{"name": "old"})
					require.Equal(t, http.StatusCreated, status)
					status, _ = fk.Seed("PUT", realm+"/users/"+aliceID+"/groups/"+oldID, nil)
					require.Equal(t, http.StatusNoContent, status)
					before := fk.Snapshot()
					service := newServiceForTest(t, fk.URL())
					resources := []manifest.Resource{
						{Type: "group", Realm: "demo", Data: map[string]any{"name": "devs"}},
						{Type: "group", Realm: "demo", Data: map[string]any{"name": "ops"}},
						{Type: "group", Realm: "demo", ParentType: "group", Data: map[string]any{"name": tt.child, "groupId": "ops"}},
					}
					// Alice has "old". The manifest replaces it with "devs".
					links := []manifest.RelationshipOperation{{Kind: "user-group-membership", Path: "demo/users/alice/groups/devs"}}
					report, err := service.Apply(t.Context(), resources, links, manifest.ApplyOptions{DryRun: mode.dryRun, Reconcile: true, ContinueOnError: true})
					require.NoError(t, err)

					var removals []string
					for _, result := range report.Results {
						if strings.HasPrefix(result.Name, "DELETE ") {
							removals = append(removals, result.Name)
						}
					}
					var memberWrites []string
					for _, write := range fk.Writes() {
						if strings.HasPrefix(write, "PUT ") || strings.HasPrefix(write, "DELETE ") {
							memberWrites = append(memberWrites, write)
						}
					}
					failures := conformanceFailures(report)
					if tt.ambiguous {
						require.Len(t, failures, 1, "%v", report.Results)
						assert.Contains(t, failures[0], "ambiguous")
						assert.Contains(t, failures[0], "devs")
						assert.Equal(t, 1, report.Failed)
						assert.Empty(t, removals, "the old membership is not planned or sent for removal")
						assert.Empty(t, memberWrites, "no membership write")
					} else {
						assert.Empty(t, failures)
						require.Len(t, removals, 1, "%v", report.Results)
						assert.True(t, strings.HasSuffix(removals[0], "/groups/"+oldID), "the removal names the old group: %s", removals[0])
						if !mode.dryRun {
							assert.Contains(t, memberWrites, "DELETE "+realm+"/users/"+aliceID+"/groups/"+oldID)
							assert.Len(t, memberWrites, 2, "one add and one removal: %v", memberWrites)
						}
					}
					if mode.dryRun {
						assert.Empty(t, fk.Writes(), "a preview never writes")
						assert.Equal(t, before, fk.Snapshot())
					}
				})
			}
		}
	})
}
