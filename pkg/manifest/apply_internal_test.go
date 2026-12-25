package manifest

import (
	"context"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"github.com/thedataflows/keycloak-cli/v2/pkg/auth"
)

// testService returns a service on the bundled spec for tests of its methods.
func testService(t *testing.T) *service {
	t.Helper()
	created, err := NewService(Config{BaseURL: "http://localhost", SpecPath: testutil.KeycloakSpecPath(t)})
	require.NoError(t, err)
	return created.(*service)
}

func TestSanitizeResourceDataStripsNilAndEmptyMaps(t *testing.T) {
	tests := []struct {
		name string
		data map[string]interface{}
		want map[string]interface{}
	}{
		{
			name: "nil map returns nil",
			data: nil,
			want: nil,
		},
		{
			name: "top-level null removed",
			data: map[string]interface{}{"enabled": true, "displayName": nil},
			want: map[string]interface{}{"enabled": true},
		},
		{
			name: "nested null removed",
			data: map[string]interface{}{
				"clientId": "my-app",
				"authenticationFlowBindingOverrides": map[string]interface{}{
					"browser": nil,
				},
			},
			want: map[string]interface{}{"clientId": "my-app"},
		},
		{
			name: "explicit empty map preserved (ISSUE 0011 clear intent)",
			data: map[string]interface{}{
				"clientId":   "my-app",
				"attributes": map[string]interface{}{},
			},
			want: map[string]interface{}{
				"clientId":   "my-app",
				"attributes": map[string]interface{}{},
			},
		},
		{
			name: "map collapsed to empty by nil-stripping removed",
			data: map[string]interface{}{
				"clientId":   "my-app",
				"attributes": map[string]interface{}{"stale": nil},
			},
			want: map[string]interface{}{"clientId": "my-app"},
		},
		{
			name: "arrays and primitives preserved",
			data: map[string]interface{}{
				"clientId":     "my-app",
				"redirectUris": []interface{}{},
				"protocolMappers": []interface{}{
					map[string]interface{}{
						"name":   "mapper",
						"config": nil,
					},
				},
			},
			want: map[string]interface{}{
				"clientId":     "my-app",
				"redirectUris": []interface{}{},
				"protocolMappers": []interface{}{
					map[string]interface{}{"name": "mapper"},
				},
			},
		},
		{
			name: "nil array items removed",
			data: map[string]interface{}{
				"items": []interface{}{"a", nil, "b"},
			},
			want: map[string]interface{}{
				"items": []interface{}{"a", "b"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, testService(t).sanitizeResourceData("client", tt.data))
		})
	}
}

func TestSanitizeResourceDataStripsClientTimeoutAttributes(t *testing.T) {
	data := map[string]interface{}{
		"clientId": "demo-sa",
		"attributes": map[string]interface{}{
			"client.session.idle.timeout": "86400",
			"client.session.max.lifespan": "2592000",
			"other.attr":                  "keep",
		},
	}
	want := map[string]interface{}{
		"clientId": "demo-sa",
		"attributes": map[string]interface{}{
			"other.attr": "keep",
		},
	}
	assert.Equal(t, want, testService(t).sanitizeResourceData("client", data))
	// Other resource types should leave attributes untouched.
	assert.Equal(t, data, testService(t).sanitizeResourceData("user", data))
}

type operationAuth struct{ auth.Service }

func (operationAuth) AccessToken(context.Context, string, string, string) (string, error) {
	// Token acquisition must not consume the request timeout.
	synctest.Sleep(time.Second)
	return "token", nil
}

type operationTransport func(*http.Request) (*http.Response, error)

func (f operationTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestOperationContextIgnoresParentDeadline(t *testing.T) {
	spec := testService(t).Spec()
	synctest.Test(t, func(t *testing.T) {
		const timeout = 30 * time.Second
		type ctxKey struct{}
		ctx := context.WithValue(t.Context(), ctxKey{}, "preserved")
		parent, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
		defer cancel()
		require.ErrorIs(t, parent.Err(), context.DeadlineExceeded)

		requested := false
		transport := operationTransport(func(req *http.Request) (*http.Response, error) {
			requested = true
			child := req.Context()
			assert.NoError(t, child.Err())
			assert.Equal(t, "preserved", child.Value(ctxKey{}))
			deadline, ok := child.Deadline()
			assert.True(t, ok, "request should have a deadline")
			assert.Equal(t, timeout, time.Until(deadline))
			return &http.Response{StatusCode: http.StatusNoContent, Body: http.NoBody}, nil
		})
		svc, err := NewService(Config{
			BaseURL: "http://keycloak.invalid", Spec: spec, Timeout: timeout,
			Auth: operationAuth{}, HTTP: &http.Client{Transport: transport},
		})
		require.NoError(t, err)

		report, err := svc.Fetch(parent, FetchQuery{Realm: "demo", Resources: "user"})
		require.NoError(t, err)
		assert.Empty(t, report.Failures)
		assert.True(t, requested, "expected a request despite the expired parent")
	})
}

func TestSanitizeResourceDataStripsRealmForNonRealmResources(t *testing.T) {
	assert.Equal(t, map[string]interface{}{"alias": "browser"}, testService(t).sanitizeResourceData("authenticationflow", map[string]interface{}{"alias": "browser", "realm": "demo"}))
	assert.Equal(t, map[string]interface{}{"alias": "browser", "realm": "demo"}, testService(t).sanitizeResourceData("realm", map[string]interface{}{"alias": "browser", "realm": "demo"}))
}

func TestPriorityMapWithInlineReferencesOrdersReferencerAfterReferenced(t *testing.T) {
	resources := []Resource{
		{
			Type:  "client",
			Realm: "demo",
			Data: map[string]interface{}{
				"clientId": "fcc",
				"authenticationFlowBindingOverrides": map[string]interface{}{
					"browser": "f4509057-d632-42d8-9ce8-4a2f832a8620",
				},
			},
		},
		{
			Type:  "authenticationflow",
			Realm: "demo",
			Data: map[string]interface{}{
				"id":    "f4509057-d632-42d8-9ce8-4a2f832a8620",
				"alias": "X509 Browser",
			},
		},
	}

	specGraph := map[string][]string{
		"realm":              {},
		"client":             {"realm"},
		"authenticationflow": {"realm"},
	}

	priorityMap, err := priorityMapWithInlineReferences(resources, specGraph)
	require.NoError(t, err)
	assert.Less(t, priorityMap["authenticationflow"], priorityMap["client"], "authenticationflow must be applied before client")
}

func TestPriorityMapWithInlineReferencesDetectsCycle(t *testing.T) {
	resources := []Resource{
		{
			Type: "client",
			Data: map[string]interface{}{
				"id":       "eb51dd4e-d7bd-40ec-90dc-430df5275c0a",
				"clientId": "a",
				"authenticationFlowBindingOverrides": map[string]interface{}{
					"browser": "f4509057-d632-42d8-9ce8-4a2f832a8620",
				},
			},
		},
		{
			Type: "authenticationflow",
			Data: map[string]interface{}{
				"id":    "f4509057-d632-42d8-9ce8-4a2f832a8620",
				"alias": "browser",
				"config": map[string]interface{}{
					"clientId": "eb51dd4e-d7bd-40ec-90dc-430df5275c0a",
				},
			},
		},
	}

	specGraph := map[string][]string{
		"client":             {},
		"authenticationflow": {},
	}

	_, err := priorityMapWithInlineReferences(resources, specGraph)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cycle")
}
