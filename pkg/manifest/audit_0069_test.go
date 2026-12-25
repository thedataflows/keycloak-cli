package manifest_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestAudit0069CompareDeclaredScope(t *testing.T) {
	const realm = "/admin/realms/demo"
	for _, tc := range []struct {
		kind, field, name string
	}{
		{"user", "username", "alice"},
		{"group", "name", "devs"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			fk := newFakeKeycloak(t)
			gapRealm(t, fk)
			attributes := map[string]any{"department": []any{"engineering"}}
			status, _ := fk.Seed(http.MethodPost, realm+"/"+tc.kind+"s", map[string]any{tc.field: tc.name, "attributes": attributes})
			require.Equal(t, http.StatusCreated, status)
			service := newServiceForTest(t, fk.URL())
			fetched, err := service.Fetch(t.Context(), manifest.FetchQuery{Realm: "demo", Resources: tc.kind, FullRepresentation: true})
			require.NoError(t, err)
			require.Empty(t, fetched.Failures)
			resources, _ := manifest.NormalizeExport(fetched)
			require.Len(t, resources, 1)
			require.Equal(t, attributes, resources[0].Data["attributes"])

			report, err := service.Compare(t.Context(), "demo", resources, nil)
			require.NoError(t, err)
			assert.True(t, report.Match, "unchanged export: %+v", report)

			resources[0].Data["attributes"] = map[string]any{"department": []any{"sales"}}
			report, err = service.Compare(t.Context(), "demo", resources, nil)
			require.NoError(t, err)
			assert.False(t, report.Match)
			require.Len(t, report.MismatchedResources, 1)
			assert.Equal(t, attributes, report.MismatchedResources[0].Actual.Data["attributes"])
		})
	}

	fk := newFakeKeycloak(t)
	gapRealm(t, fk)
	seed := func(path string, data map[string]any) string {
		t.Helper()
		status, id := fk.Seed(http.MethodPost, realm+path, data)
		require.Equal(t, http.StatusCreated, status, "seed %s", path)
		return id
	}
	app := seed("/clients", map[string]any{"clientId": "app"})
	other := seed("/clients", map[string]any{"clientId": "other"})
	service := newServiceForTest(t, fk.URL())

	t.Run("depth_one", func(t *testing.T) {
		fetched, err := service.Fetch(t.Context(), manifest.FetchQuery{Realm: "demo", Resources: "realm", Depth: 1})
		require.NoError(t, err)
		require.Empty(t, fetched.Failures)
		resources, _ := manifest.NormalizeExport(fetched)
		var clients []any
		for _, resource := range resources {
			if resource.Type == "client" {
				clients = append(clients, resource.Data["clientId"])
			}
		}
		require.ElementsMatch(t, []string{"app", "other"}, clients)
		report, err := service.Compare(t.Context(), "demo", resources, nil)
		require.NoError(t, err)
		assert.True(t, report.Match, "unchanged realm export: %+v", report)
	})

	seed("/clients/"+app+"/roles", map[string]any{"name": "reader"})
	seed("/clients/"+other+"/roles", map[string]any{"name": "reader"})
	seed("/clients/"+other+"/roles", map[string]any{"name": "other-only"})
	seed("/roles", map[string]any{"name": "realm-only"})
	for _, tc := range []struct {
		role string
		want bool
	}{
		{"reader", true},
		{"other-only", false},
		{"realm-only", false},
	} {
		t.Run(tc.role, func(t *testing.T) {
			roles := []manifest.Resource{{
				Type: "role", Realm: "demo", ParentType: "client",
				Data: map[string]any{"name": tc.role, "clientUuid": "app"},
			}}
			report, err := service.Compare(t.Context(), "demo", roles, nil)
			require.NoError(t, err)
			assert.Equal(t, tc.want, report.Match, "%+v", report)
			if !tc.want {
				require.Len(t, report.MissingResources, 1)
				assert.Equal(t, "app", report.MissingResources[0].Data["clientUuid"])
			}
		})
	}
}
