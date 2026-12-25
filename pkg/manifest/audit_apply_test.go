package manifest_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

const (
	auditAlice  = "11111111-1111-4111-8111-111111111111"
	auditOld    = "22222222-2222-4222-8222-222222222222"
	auditNew    = "33333333-3333-4333-8333-333333333333"
	auditGroups = "demo/users/" + auditAlice + "/groups/"
)

// Alice belongs to old, and optionally to new. The server records every write.
func auditMemberships(t *testing.T, both bool, putStatus int) (manifest.Service, func() []string) {
	t.Helper()
	groups := []map[string]string{{"id": auditOld, "name": "old"}, {"id": auditNew, "name": "new"}}
	memberships := groups[:1]
	if both {
		memberships = groups
	}
	var writes []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/admin/realms/")
		if r.Method != http.MethodGet {
			writes = append(writes, r.Method+" "+path)
			if r.Method == http.MethodPut {
				w.WriteHeader(putStatus)
			} else {
				w.WriteHeader(http.StatusNoContent)
			}
			return
		}
		switch path {
		case "demo/users":
			writeJSON(t, w, []map[string]string{{"id": auditAlice, "username": "alice"}})
		case "demo/groups":
			writeJSON(t, w, groups)
		case "demo/users/" + auditAlice + "/groups":
			writeJSON(t, w, memberships)
		default:
			writeJSON(t, w, []any{})
		}
	}))
	t.Cleanup(server.Close)
	return newServiceForTest(t, server.URL), func() []string { return writes }
}

func TestAuditReconcileFailedAddition(t *testing.T) {
	for _, tc := range []struct {
		name      string
		status    int
		keepGoing bool
	}{
		{"stop", 403, false}, {"continue", 403, true}, {"conflict without membership", 409, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service, writes := auditMemberships(t, false, tc.status)
			report, err := service.Apply(t.Context(), nil, []manifest.RelationshipOperation{{Path: auditGroups + auditNew}}, manifest.ApplyOptions{Reconcile: true, ContinueOnError: tc.keepGoing})
			assert.Equal(t, []string{"PUT " + auditGroups + auditNew}, writes())
			assert.Equal(t, 1, report.Failed)
			if tc.keepGoing {
				assert.NoError(t, err)
			} else {
				assert.Error(t, err)
			}
		})
	}
}

func TestAuditReconcileExplicitDelete(t *testing.T) {
	for _, name := range []string{"delete only", "keep new"} {
		t.Run(name, func(t *testing.T) {
			service, writes := auditMemberships(t, true, http.StatusNoContent)
			ops := []manifest.RelationshipOperation{{Path: auditGroups + auditOld, Delete: true}}
			if name == "keep new" {
				ops = append(ops, manifest.RelationshipOperation{Path: auditGroups + auditNew})
			}
			report, err := service.Apply(t.Context(), nil, ops, manifest.ApplyOptions{Reconcile: true})
			require.NoError(t, err)
			assert.Zero(t, report.Failed)
			assert.Equal(t, []string{"DELETE " + auditGroups + auditOld}, writes())
		})
	}
}

func TestAuditReconcilePreviewByName(t *testing.T) {
	service, writes := auditMemberships(t, false, http.StatusNoContent)
	ops := []manifest.RelationshipOperation{{Path: "demo/users/alice/groups/new"}}
	preview, err := service.Apply(t.Context(), nil, ops, manifest.ApplyOptions{Reconcile: true, DryRun: true})
	require.NoError(t, err)
	require.Empty(t, writes())
	var targets []string
	for _, result := range preview.Results {
		if result.Action == "dry-run" {
			targets = append(targets, result.Name)
		}
	}
	report, err := service.Apply(t.Context(), nil, ops, manifest.ApplyOptions{Reconcile: true})
	require.NoError(t, err)
	require.Zero(t, report.Failed)
	require.Equal(t, []string{"PUT " + auditGroups + auditNew, "DELETE " + auditGroups + auditOld}, writes())
	assert.Equal(t, writes(), targets)
}

func TestAuditCollectionLookup(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		deleting, empty, malformed bool
	}{
		{name: "upsert"},
		{name: "delete", deleting: true},
		{name: "upsert malformed collection", malformed: true},
		{name: "delete malformed collection", deleting: true, malformed: true},
		{name: "empty collection", empty: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var writes []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "GET /admin/realms/demo/users/alice":
					http.NotFound(w, r)
				case "GET /admin/realms/demo/users":
					if tc.empty {
						writeJSON(t, w, []any{})
					} else if tc.malformed {
						w.Header().Set("Content-Type", "application/json")
						w.WriteHeader(http.StatusOK)
						_, _ = w.Write([]byte("["))
					} else {
						http.Error(w, "collection unavailable", http.StatusInternalServerError)
					}
				default:
					writes = append(writes, r.Method+" "+r.URL.Path)
					w.WriteHeader(http.StatusCreated)
				}
			}))
			defer server.Close()
			user := manifest.Resource{Type: "user", Realm: "demo", Data: map[string]any{"username": "alice"}}
			report, err := newServiceForTest(t, server.URL).Apply(t.Context(), []manifest.Resource{user}, nil, manifest.ApplyOptions{Delete: tc.deleting, ContinueOnError: true})
			require.NoError(t, err)
			require.Len(t, report.Results, 1)
			if tc.empty {
				assert.Equal(t, []string{"POST /admin/realms/demo/users"}, writes)
				assert.Equal(t, "created", report.Results[0].Action)
				return
			}
			assert.Empty(t, writes)
			assert.Equal(t, 1, report.Failed)
			assert.Equal(t, "failed", report.Results[0].Action)
			if !tc.malformed {
				assert.Equal(t, http.StatusInternalServerError, report.Results[0].Status)
			}
		})
	}
}

func TestAuditDryRunPreservesInput(t *testing.T) {
	var updates []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /admin/realms/demo":
			writeJSON(t, w, map[string]string{"realm": "demo"})
		case "GET /admin/realms/demo/users/" + auditAlice + "/groups":
			writeJSON(t, w, []map[string]string{{"id": auditOld, "name": "old"}})
		case "PUT /admin/realms/demo":
			var body map[string]any
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			updates = append(updates, body)
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	service := newServiceForTest(t, server.URL)
	realms := []manifest.Resource{{Type: "realm", Realm: "demo", Data: map[string]any{"realm": "demo", "browserFlow": "my-browser"}}}
	links := []manifest.RelationshipOperation{{Path: auditGroups + auditOld}}
	before, err := json.Marshal([]any{realms, links})
	require.NoError(t, err)
	_, err = service.Apply(t.Context(), realms, links, manifest.ApplyOptions{DryRun: true})
	require.NoError(t, err)
	require.Empty(t, updates)
	after, err := json.Marshal([]any{realms, links})
	require.NoError(t, err)
	assert.Equal(t, string(before), string(after))
	report, err := service.Apply(t.Context(), realms, links, manifest.ApplyOptions{})
	require.NoError(t, err)
	require.Zero(t, report.Failed)
	require.NotEmpty(t, updates)
	assert.Equal(t, "my-browser", updates[len(updates)-1]["browserFlow"])
}
