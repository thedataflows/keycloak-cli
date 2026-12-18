package kcapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A role name with a URL-reserved character must reach the server as one
// escaped path segment: escaped once when the path is built, not again when
// the request is sent.
func TestExecuteRelationshipEscapesPathValues(t *testing.T) {
	var gotURIs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURIs = append(gotURIs, r.RequestURI)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	rel, err := NewRelationshipOperation("{realm}/roles/{role-name}/composites", http.MethodPost,
		map[string]string{"realm": "demo", "role-name": "ops#1"},
		[]map[string]interface{}{{"name": "child"}})
	require.NoError(t, err)

	_, err = newFetchClient(t, srv.URL).ExecuteRelationship(context.Background(), rel)
	require.NoError(t, err)
	assert.Equal(t, []string{"/admin/realms/demo/roles/ops%231/composites"}, gotURIs)
}

func TestRenderPathEscapesValues(t *testing.T) {
	got := RenderPath("/admin/realms/{realm}/roles/{role-name}/composites",
		map[string]string{"realm": "demo", "role-name": "ops#1"})
	assert.Equal(t, "/admin/realms/demo/roles/ops%231/composites", got)
}

func TestInstantiatePathRejectsUnsafeValues(t *testing.T) {
	for _, value := range []string{"", ".", ".."} {
		t.Run("value "+value, func(t *testing.T) {
			_, err := instantiatePath("/admin/realms/{realm}/users/{user-id}",
				map[string]string{"realm": "demo", "user-id": value})
			require.Error(t, err)
		})
	}
}

// A ".." identifier must stop the call before any request is sent: the
// server would resolve it to the parent collection.
func TestDeleteResourceRejectsUnsafeIdentifier(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	_, err := newFetchClient(t, srv.URL).DeleteResource(context.Background(),
		Resource{Type: "user", Realm: "demo", Data: map[string]interface{}{"id": ".."}})
	require.Error(t, err)
	assert.Zero(t, requests)
}
