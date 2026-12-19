package kcapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ADR 0001: an operation that declares JSON and one more request media type
// (the workflow create takes JSON and YAML) can be sent with each of them.
func TestInvoke_ContentTypeSelectsDeclaredRequestMedia(t *testing.T) {
	create := Call{Path: "/admin/realms/{realm}/workflows", Verb: Post, Realm: "master"}

	t.Run("JSON is the default", func(t *testing.T) {
		c, captured := newInvokeServer(t, realSpecBytes(t), http.StatusCreated, "")
		call := create
		call.Body = map[string]any{"name": "w"}
		_, err := c.Invoke(context.Background(), call)
		require.NoError(t, err)
		assert.Equal(t, "application/json", captured.ContentType)
	})
	t.Run("a declared media type that is not JSON sends the text as it is", func(t *testing.T) {
		c, captured := newInvokeServer(t, realSpecBytes(t), http.StatusCreated, "")
		call := create
		call.ContentType = "application/yaml"
		call.Body = "name: w\n"
		_, err := c.Invoke(context.Background(), call)
		require.NoError(t, err)
		assert.Equal(t, "application/yaml", captured.ContentType)
		assert.Equal(t, "name: w\n", string(captured.Body))
	})
	t.Run("a media type that the operation does not declare is rejected before the request", func(t *testing.T) {
		c, captured := newInvokeServer(t, realSpecBytes(t), http.StatusCreated, "")
		call := create
		call.ContentType = "text/csv"
		call.Body = "a,b"
		_, err := c.Invoke(context.Background(), call)
		require.ErrorIs(t, err, ErrValidation)
		assert.Contains(t, err.Error(), "text/csv")
		assert.Empty(t, captured.Method, "nothing is sent")
	})
}
