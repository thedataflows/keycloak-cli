package manifest_test

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestAudit0041FailedObjectLookups(t *testing.T) {
	const users = "/admin/realms/demo/users"
	const clients = "/admin/realms/demo/clients"

	// Fail only the first matching GET. A later successful read must not hide it.
	failRead := func(t *testing.T, fk *fakeKeycloak, path string, status int) manifest.Service {
		t.Helper()
		var hit atomic.Bool
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet && r.URL.Path == path && !hit.Swap(true) {
				if status == http.StatusOK {
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte("{"))
				} else {
					http.Error(w, "item read denied", status)
				}
				return
			}
			fk.serve(w, r)
		}))
		t.Cleanup(func() {
			server.Close()
			assert.True(t, hit.Load(), "expected GET %s", path)
		})
		return newServiceForTest(t, server.URL)
	}

	for _, mode := range []struct {
		name      string
		keepGoing bool
	}{{"stop", false}, {"continue", true}} {
		for _, tc := range []struct {
			name     string
			status   int
			deleting bool
		}{
			{"malformed first read", http.StatusOK, false},
			{"malformed delete read", http.StatusOK, true},
			{"full read forbidden", http.StatusForbidden, false},
			{"full read server error", http.StatusInternalServerError, false},
		} {
			t.Run(mode.name+"/"+tc.name, func(t *testing.T) {
				fk := newFakeKeycloak(t)
				gapRealm(t, fk)
				alice := manifest.Resource{Type: "user", Realm: "demo", Delete: tc.deleting, Data: map[string]any{"username": "alice", "enabled": true}}
				path := users + "/alice"
				if tc.deleting {
					alice.Data["id"] = auditAlice
					path = users + "/" + auditAlice
				} else if tc.status != http.StatusOK {
					status, id := fk.Seed(http.MethodPost, users, map[string]any{"username": "alice"})
					require.Equal(t, http.StatusCreated, status)
					path = users + "/" + id
				}
				status, bobID := fk.Seed(http.MethodPost, users, map[string]any{"username": "bob"})
				require.Equal(t, http.StatusCreated, status)
				bob := manifest.Resource{Type: "user", Realm: "demo", Data: map[string]any{"id": bobID, "username": "bob", "enabled": true}}
				svc := failRead(t, fk, path, tc.status)
				report, err := svc.Apply(t.Context(), []manifest.Resource{alice, bob}, nil, manifest.ApplyOptions{ContinueOnError: mode.keepGoing})
				if mode.keepGoing {
					assert.NoError(t, err)
					assert.Equal(t, []string{"PUT " + users + "/" + bobID}, fk.Writes())
				} else {
					assert.Error(t, err)
					assert.Empty(t, fk.Writes())
				}
				assert.Equal(t, 1, report.Failed)
				require.NotEmpty(t, report.Results)
				result := report.Results[0]
				assert.Equal(t, "alice", result.Name)
				assert.Equal(t, "failed", result.Action)
				assert.Contains(t, result.Error, "lookup")
				if tc.status != http.StatusOK {
					assert.Equal(t, tc.status, result.Status)
					assert.Contains(t, result.Error, "item read denied")
				}
			})
		}

		t.Run(mode.name+"/parent delete preflight", func(t *testing.T) {
			fk := newFakeKeycloak(t)
			gapRealm(t, fk)
			status, id := fk.Seed(http.MethodPost, clients, map[string]any{"clientId": "app"})
			require.Equal(t, http.StatusCreated, status)
			path := clients + "/" + id
			status, _ = fk.Seed(http.MethodPost, path+"/roles", map[string]any{"name": "r1"})
			require.Equal(t, http.StatusCreated, status)
			client := manifest.Resource{Type: "client", Realm: "demo", Data: map[string]any{"id": id, "clientId": "app"}}
			role := clientRoleResource(false)
			role.Data["clientUuid"] = id
			svc := failRead(t, fk, path, http.StatusForbidden)
			report, err := svc.Apply(t.Context(), []manifest.Resource{client, role}, nil, manifest.ApplyOptions{Delete: true, ContinueOnError: mode.keepGoing})
			assert.Empty(t, fk.Writes(), "neither the client nor its role may be deleted")
			if mode.keepGoing {
				assert.NoError(t, err)
			} else {
				assert.ErrorContains(t, err, "item read denied")
			}
			assert.Positive(t, report.Failed)
			i := slices.IndexFunc(report.Results, func(r manifest.ApplyResult) bool {
				return r.Resource == "client" && r.Action == "failed"
			})
			require.NotEqual(t, -1, i, "%+v", report.Results)
			assert.Equal(t, http.StatusForbidden, report.Results[i].Status)
			assert.Contains(t, report.Results[i].Error, "item read denied")
		})

		for _, tc := range []struct {
			name     string
			clientID string
			status   int
		}{
			{"role only parent forbidden", demoClientUUID, http.StatusForbidden},
			{"role only parent 404", demoClientUUID, http.StatusNotFound},
			{"role only named parent forbidden", "app", http.StatusForbidden},
			{"role only named parent server error", "app", http.StatusInternalServerError},
		} {
			t.Run(mode.name+"/"+tc.name, func(t *testing.T) {
				fk := newFakeKeycloak(t)
				gapRealm(t, fk)
				// A UUID-shaped clientId makes the 404 case resolve the real ID from the list.
				status, id := fk.Seed(http.MethodPost, clients, map[string]any{"clientId": tc.clientID})
				require.Equal(t, http.StatusCreated, status)
				roles := clients + "/" + id + "/roles"
				status, _ = fk.Seed(http.MethodPost, roles, map[string]any{"name": "r1"})
				require.Equal(t, http.StatusCreated, status)

				parent, path := tc.clientID, clients
				if tc.clientID == demoClientUUID {
					if tc.status != http.StatusNotFound {
						parent = id
					}
					path += "/" + parent
				}
				role := clientRoleResource(false)
				role.Data["clientUuid"] = parent
				svc := failRead(t, fk, path, tc.status)
				report, err := svc.Apply(t.Context(), []manifest.Resource{role}, nil, manifest.ApplyOptions{Delete: true, ContinueOnError: mode.keepGoing})
				if tc.status == http.StatusNotFound {
					require.NoError(t, err)
					assert.Zero(t, report.Failed)
					assert.Equal(t, map[string]int{"deleted": 1}, conformanceActions(report))
					assert.Equal(t, []string{"DELETE " + roles + "/r1"}, fk.Writes())
					return
				}

				assert.Empty(t, fk.Writes())
				if mode.keepGoing {
					assert.NoError(t, err)
				} else {
					assert.ErrorContains(t, err, "item read denied")
				}
				assert.Equal(t, 1, report.Failed)
				require.Len(t, report.Results, 1)
				result := report.Results[0]
				assert.Equal(t, "role", result.Resource)
				assert.Equal(t, "failed", result.Action)
				assert.Equal(t, tc.status, result.Status)
				assert.Contains(t, result.Error, "item read denied")
			})
		}
	}

	t.Run("404 finds user by name", func(t *testing.T) {
		fk := newFakeKeycloak(t)
		gapRealm(t, fk)
		status, id := fk.Seed(http.MethodPost, users, map[string]any{"username": "alice"})
		require.Equal(t, http.StatusCreated, status)
		alice := manifest.Resource{Type: "user", Realm: "demo", Data: map[string]any{"username": "alice", "enabled": true}}
		report, err := newServiceForTest(t, fk.URL()).Apply(t.Context(), []manifest.Resource{alice}, nil, manifest.ApplyOptions{})
		require.NoError(t, err)
		assert.Equal(t, map[string]int{"updated": 1}, conformanceActions(report))
		assert.Equal(t, []string{"PUT " + users + "/" + id}, fk.Writes())
	})

	t.Run("collection without item GET", func(t *testing.T) {
		svc, writes := executionConfigServer(t, "aaaaaaaa", "", "check-cert")
		fetched, err := svc.Fetch(t.Context(), manifest.FetchQuery{Realm: "demo", Resources: "authenticationexecutioninfo"})
		require.NoError(t, err)
		require.Empty(t, fetched.Failures)
		resources, _ := manifest.NormalizeExport(fetched)
		require.Len(t, resources, 1)
		report, err := svc.Apply(t.Context(), resources, nil, manifest.ApplyOptions{})
		require.NoError(t, err)
		assert.Equal(t, map[string]int{"unchanged": 1}, conformanceActions(report))
		assert.Empty(t, writes())
	})
}
