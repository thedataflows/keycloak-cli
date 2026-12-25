package manifest_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestAudit0059FetchParentLookup(t *testing.T) {
	const clients = "/admin/realms/demo/clients"
	const rawMappers = clients + "/app/protocol-mappers/models"
	for _, query := range []struct {
		name, resource, parent string
	}{
		{"filtered", "protocolmapper", "app"},
		{"unfiltered", "protocolmapper", ""},
		// Only service-account expansion needs clients for this user child.
		{"owned", "federatedidentity", ""},
	} {
		for _, response := range []struct {
			name   string
			status int
		}{
			{"403", http.StatusForbidden},
			{"500", http.StatusInternalServerError},
			{"malformed", http.StatusOK},
		} {
			t.Run(query.name+"/"+response.name, func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch r.URL.Path {
					case clients:
						if response.status == http.StatusOK {
							_, _ = w.Write([]byte("["))
							return
						}
						http.Error(w, "client listing failed", response.status)
					case rawMappers:
						t.Errorf("retried unresolved parent as an ID: %s", r.URL.Path)
						http.NotFound(w, r)
					default:
						writeJSON(t, w, []any{})
					}
				}))
				defer server.Close()

				report, err := newServiceForTest(t, server.URL).Fetch(t.Context(), manifest.FetchQuery{
					Realm: "demo", Resources: query.resource, Parent: query.parent,
				})
				require.NoError(t, err)
				assert.True(t, slices.ContainsFunc(report.Failures, func(f manifest.FetchFailure) bool {
					if f.NotFound {
						return false
					}
					if response.status == http.StatusOK {
						var syntax *json.SyntaxError
						return errors.As(f.Err, &syntax)
					}
					var apiErr *kcapi.Error
					return errors.As(f.Err, &apiErr) && apiErr.Status == response.status
				}), "missing client listing failure: %v", report.Failures)
			})
		}
	}

	t.Run("noListing", func(t *testing.T) {
		raw, err := os.ReadFile(testutil.KeycloakSpecPath(t))
		require.NoError(t, err)
		var doc map[string]any
		require.NoError(t, json.Unmarshal(raw, &doc))
		paths := doc["paths"].(map[string]any)
		delete(paths["/admin/realms/{realm}/clients"].(map[string]any), "get")
		raw, err = json.Marshal(doc)
		require.NoError(t, err)

		server, requests := routedServer(t, map[string]any{
			rawMappers: []map[string]string{{"id": "m1", "name": "mapper"}},
		})
		t.Setenv("KEYCLOAK_ACCESS_TOKEN", validAccessToken())
		client, err := kcapi.New(kcapi.Config{BaseURL: server.URL, Spec: kcapi.SpecSource{Raw: raw}})
		require.NoError(t, err)
		service, err := manifest.NewService(manifest.Config{BaseURL: server.URL, Spec: client.Spec()})
		require.NoError(t, err)

		report, err := service.Fetch(t.Context(), manifest.FetchQuery{Realm: "demo", Resources: "protocolmapper", Parent: "app"})
		require.NoError(t, err)
		assert.Empty(t, report.Failures)
		assert.NotContains(t, requests(), clients)
		assert.Contains(t, requests(), rawMappers)
		require.Len(t, report.Resources, 1)
		assert.Equal(t, "m1", report.Resources[0].Data["id"])
	})

	t.Run("missingAccount", func(t *testing.T) {
		var requested atomic.Bool
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case clients:
				writeJSON(t, w, []map[string]any{{"id": "c1", "clientId": "bot", "serviceAccountsEnabled": true}})
			case clients + "/c1/service-account-user":
				requested.Store(true)
				http.NotFound(w, r)
			default:
				writeJSON(t, w, []any{})
			}
		}))
		defer server.Close()

		report, err := newServiceForTest(t, server.URL).Fetch(t.Context(), manifest.FetchQuery{Realm: "demo", Resources: "federatedidentity"})
		require.NoError(t, err)
		assert.True(t, requested.Load(), "service account was not checked")
		for _, failure := range report.Failures {
			assert.True(t, failure.NotFound, "missing account must be optional: %v", failure)
		}
	})
}
