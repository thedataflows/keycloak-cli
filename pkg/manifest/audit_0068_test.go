package manifest_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestADR0068RelationshipOnlyCompare(t *testing.T) {
	const groups = "/admin/realms/demo/groups"
	const defaults = "/admin/realms/demo/default-groups"
	fk := newFakeKeycloak(t)
	status, _ := fk.Seed("POST", "/admin/realms", map[string]any{"realm": "demo"})
	require.Equal(t, http.StatusCreated, status)
	status, id := fk.Seed("POST", groups, map[string]any{"name": "devs"})
	require.Equal(t, http.StatusCreated, status)
	service := newServiceForTest(t, fk.URL())
	group := []manifest.Resource{{Type: "group", Realm: "demo", Data: map[string]any{"name": "devs"}}}
	link := []manifest.RelationshipOperation{{Kind: "default-group-membership", Method: "PUT", Path: "demo/default-groups/devs"}}

	t.Run("missing link", func(t *testing.T) {
		report, err := service.Compare(t.Context(), "demo", nil, link)
		require.NoError(t, err)
		assert.False(t, report.Match)
		require.Len(t, report.MissingRelationships, 1)
		assert.Equal(t, link[0].Path, report.MissingRelationships[0].Path)
	})

	status, _ = fk.Seed("PUT", defaults+"/"+id, nil)
	require.Equal(t, http.StatusNoContent, status)
	for _, tc := range []struct {
		name      string
		resources []manifest.Resource
	}{
		{"group and link", group},
		{"link only", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, err := service.Compare(t.Context(), "demo", tc.resources, link)
			require.NoError(t, err)
			assert.Empty(t, report.MissingRelationships)
			assert.Empty(t, report.UnexpectedRelationships)
			assert.Empty(t, report.UnexpectedResources)
			assert.True(t, report.Match)
		})
	}

	t.Run("extra copy of requested group", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet && r.URL.Path == groups {
				objects := fk.Objects(groups)
				fakeWrite(w, http.StatusOK, append(objects, objects...))
				return
			}
			fk.serve(w, r)
		}))
		t.Cleanup(server.Close)
		report, err := newServiceForTest(t, server.URL).Compare(t.Context(), "demo", group, link)
		require.NoError(t, err)
		assert.False(t, report.Match)
		require.Len(t, report.UnexpectedResources, 1)
		assert.Equal(t, "group", report.UnexpectedResources[0].Type)
		assert.Equal(t, "devs", report.UnexpectedResources[0].Data["name"])
	})

	t.Run("required read denied", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet && r.URL.Path == defaults {
				http.Error(w, "default groups denied", http.StatusForbidden)
				return
			}
			fk.serve(w, r)
		}))
		t.Cleanup(server.Close)
		report, err := newServiceForTest(t, server.URL).Compare(t.Context(), "demo", nil, link)
		require.Error(t, err)
		assert.False(t, report.Match)
	})
}
