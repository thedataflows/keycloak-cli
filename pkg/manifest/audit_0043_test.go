package manifest_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestAudit0043StopBatchWritesAtFirstFailure(t *testing.T) {
	const bob = "44444444-4444-4444-8444-444444444444"
	const bobGroups = "demo/users/" + bob + "/groups/"
	type outcome struct {
		name, action string
		status       int
	}
	for _, batch := range []struct {
		name, first, second, success string
		options                      manifest.ApplyOptions
	}{
		{"upload", auditGroups + auditNew, bobGroups + auditNew, "applied", manifest.ApplyOptions{}},
		{"reconcile", auditGroups + auditNew, bobGroups + auditNew, "applied", manifest.ApplyOptions{Reconcile: true}},
		{"delete", auditGroups + auditOld, bobGroups + auditOld, "deleted", manifest.ApplyOptions{Delete: true}},
		{"realms", "east", "west", "updated", manifest.ApplyOptions{}},
	} {
		for _, mode := range []struct {
			name                   string
			keepGoing              bool
			secondStatus, failures int
		}{
			{"stop", false, 204, 1},
			{"continue_success", true, 204, 1},
			{"continue_failure", true, 403, 2},
		} {
			t.Run(batch.name+"/"+mode.name, func(t *testing.T) {
				var writes []string
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					path := strings.TrimPrefix(r.URL.Path, "/admin/realms/")
					if r.Method != http.MethodGet {
						writes = append(writes, r.Method+" "+path)
						if batch.name == "realms" {
							var body map[string]any
							assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
							assert.Equal(t, "login", body["browserFlow"])
						}
						if path == batch.first {
							w.WriteHeader(http.StatusInternalServerError)
						} else {
							w.WriteHeader(mode.secondStatus)
						}
						return
					}
					switch path {
					case "east", "west":
						writeJSON(t, w, map[string]string{"realm": path})
					case "demo/users":
						writeJSON(t, w, []map[string]string{{"id": auditAlice, "username": "alice"}, {"id": bob, "username": "bob"}})
					case "demo/groups":
						writeJSON(t, w, []map[string]string{{"id": auditOld, "name": "old"}, {"id": auditNew, "name": "new"}})
					case "demo/users/" + auditAlice + "/groups", "demo/users/" + bob + "/groups":
						writeJSON(t, w, []map[string]string{{"id": auditOld, "name": "old"}})
					default:
						writeJSON(t, w, []any{})
					}
				}))
				defer server.Close()

				options := batch.options
				options.ContinueOnError = mode.keepGoing
				method := "PUT "
				if options.Delete {
					method = "DELETE "
				}
				wantWrites := []string{method + batch.first, method + batch.second}
				first, second := wantWrites[0], wantWrites[1]
				var resources []manifest.Resource
				var links []manifest.RelationshipOperation
				var want []outcome
				if batch.name == "realms" {
					first, second = batch.first, batch.second
					for _, realm := range []string{first, second} {
						resources = append(resources, manifest.Resource{Type: "realm", Realm: realm, Data: map[string]any{"realm": realm, "browserFlow": "login"}})
						want = append(want, outcome{realm, "unchanged", 200})
					}
				} else {
					links = []manifest.RelationshipOperation{{Path: batch.first}, {Path: batch.second}}
				}

				report, err := newServiceForTest(t, server.URL).Apply(t.Context(), resources, links, options)
				want = append(want, outcome{first, "failed", 500})
				if mode.keepGoing {
					assert.NoError(t, err)
					action := batch.success
					if mode.secondStatus == 403 {
						action = "failed"
					}
					want = append(want, outcome{second, action, mode.secondStatus})
					// Only Bob can lose the old membership, and only after a successful replacement.
					if options.Reconcile && mode.secondStatus == 204 {
						const remove = "DELETE " + bobGroups + auditOld
						wantWrites = append(wantWrites, remove)
						want = append(want, outcome{remove, "deleted", 204})
					}
				} else {
					assert.Error(t, err)
					wantWrites = wantWrites[:1]
				}
				assert.Equal(t, wantWrites, writes)
				assert.Equal(t, mode.failures, report.Failed)
				var got []outcome
				for _, result := range report.Results {
					name := result.Name
					if result.Resource == "realm" {
						name = result.Realm
					}
					got = append(got, outcome{name, result.Action, result.Status})
					assert.Equal(t, result.Action == "failed", result.Error != "", result.Name)
				}
				assert.Equal(t, want, got)
			})
		}
	}
}
