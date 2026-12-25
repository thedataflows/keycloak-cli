package manifest_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// A lookup that fails with anything but 404 says nothing about existence, so
// Apply must not delete-as-absent or create on top of it.
func TestApplyReportsFailureWhenExistenceLookupFails(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		options manifest.ApplyOptions
	}{
		{name: "delete on 500", status: http.StatusInternalServerError, options: manifest.ApplyOptions{Delete: true, ContinueOnError: true}},
		{name: "upsert on 500", status: http.StatusInternalServerError, options: manifest.ApplyOptions{ContinueOnError: true}},
		{name: "upsert on 403", status: http.StatusForbidden, options: manifest.ApplyOptions{ContinueOnError: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var writes []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet && r.URL.Path == "/admin/realms/demo/users/alice" {
					http.Error(w, "boom", tt.status)
					return
				}
				writes = append(writes, r.Method+" "+r.URL.Path)
				w.WriteHeader(http.StatusNoContent)
			}))
			defer server.Close()

			service := newServiceForTest(t, server.URL)
			report, err := service.Apply(context.Background(), []manifest.Resource{{
				Type:  "user",
				Realm: "demo",
				Data:  map[string]interface{}{"username": "alice"},
			}}, nil, tt.options)
			require.NoError(t, err)
			require.Len(t, report.Results, 1)
			assert.Equal(t, "failed", report.Results[0].Action)
			assert.Equal(t, tt.status, report.Results[0].Status)
			assert.NotEmpty(t, report.Results[0].Error)
			assert.Equal(t, 1, report.Failed)
			assert.Empty(t, writes, "no write may follow a failed lookup")
		})
	}
}

func TestApplyReportsFailureWhenExistenceLookupCannotConnect(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	service := newServiceForTest(t, server.URL)
	server.Close()

	report, err := service.Apply(context.Background(), []manifest.Resource{{
		Type:  "user",
		Realm: "demo",
		Data:  map[string]interface{}{"username": "alice"},
	}}, nil, manifest.ApplyOptions{Delete: true, ContinueOnError: true})
	require.NoError(t, err)
	require.Len(t, report.Results, 1)
	assert.Equal(t, "failed", report.Results[0].Action)
	assert.GreaterOrEqual(t, report.Results[0].Status, 400)
	assert.Equal(t, 1, report.Failed)
}

func TestApplyRealmDeferredConfigIsSentInFinalPass(t *testing.T) {
	created := false
	var postBody, putBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/admin/realms/demo":
			if !created {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
			writeJSON(t, w, map[string]interface{}{"realm": "demo"})
		case r.Method == http.MethodPost && r.URL.Path == "/admin/realms":
			body, _ := io.ReadAll(r.Body)
			require.NoError(t, json.Unmarshal(body, &postBody))
			created = true
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodPut && r.URL.Path == "/admin/realms/demo":
			body, _ := io.ReadAll(r.Body)
			require.NoError(t, json.Unmarshal(body, &putBody))
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.RequestURI())
		}
	}))
	defer server.Close()

	service := newServiceForTest(t, server.URL)
	report, err := service.Apply(context.Background(), []manifest.Resource{{
		Type:  "realm",
		Realm: "demo",
		Data:  map[string]interface{}{"realm": "demo", "browserFlow": "my-browser"},
	}}, nil, manifest.ApplyOptions{})
	require.NoError(t, err)
	assert.Zero(t, report.Failed)

	// The flow does not exist yet when the realm is created, so the first write omits it.
	assert.NotContains(t, postBody, "browserFlow")
	require.NotNil(t, putBody, "expected a second realm PUT")
	assert.Equal(t, "my-browser", putBody["browserFlow"])
}
