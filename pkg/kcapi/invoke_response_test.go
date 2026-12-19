package kcapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Keycloak sends answers that the spec does not describe to the letter. The
// response check accepts them: it must not hide the data from the caller.
func TestInvoke_AcceptsRealKeycloakAnswers(t *testing.T) {
	for name, tc := range map[string]struct{ path, body string }{
		"a list where the spec declares one object": {
			path: "/admin/realms/{realm}/workflows",
			body: `[{"id":"w1","name":"one"},{"id":"w2","name":"two"}]`,
		},
		"a null value in a map": {
			path: "/admin/realms/{realm}/clients",
			body: `[{"clientId":"c1","attributes":{"x":null}}]`,
		},
		"a null value of a declared property": {
			path: "/admin/realms/{realm}/clients",
			body: `[{"clientId":"c1","name":null,"redirectUris":null}]`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := newInvokeServer(t, realSpecBytes(t), http.StatusOK, tc.body)
			out, err := c.Invoke(context.Background(), Call{Path: tc.path, Verb: Get, Realm: "master"})
			require.NoError(t, err)
			assert.JSONEq(t, tc.body, string(out), "the body is returned as the server sent it")
		})
	}
}

// A list is accepted for a declared object only when each item is such an object.
func TestInvoke_ListOfWrongItemsIsStillAMismatch(t *testing.T) {
	c, _ := newInvokeServer(t, realSpecBytes(t), http.StatusOK, `[{"id":"w1"},{"id":5}]`)
	_, err := c.Invoke(context.Background(), Call{Path: "/admin/realms/{realm}/workflows", Verb: Get, Realm: "master"})
	require.ErrorIs(t, err, ErrValidation)
}

// On a mismatch the caller gets the body together with the validation error.
func TestInvoke_MismatchReturnsBodyAndError(t *testing.T) {
	c, _, _ := newConformanceServer(t, "application/json", `{"name":5}`)
	get := Call{Path: "/things/{id}", Verb: Get, Params: P{"id": "t1"}}

	out, err := c.Invoke(context.Background(), get)
	require.ErrorIs(t, err, ErrValidation)
	assert.JSONEq(t, `{"name":5}`, string(out))
}

func TestListAll_MismatchReturnsItemsAndError(t *testing.T) {
	c, _ := newInvokeServer(t, realSpecBytes(t), http.StatusOK, `[{"clientId":5},{"clientId":"ok"}]`)

	items, err := c.ListAll(context.Background(), Call{Path: "/admin/realms/{realm}/clients", Verb: Get, Realm: "master"})
	require.ErrorIs(t, err, ErrValidation)
	assert.Len(t, items, 2)
}
