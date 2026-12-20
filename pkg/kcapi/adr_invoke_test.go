package kcapi

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Exercise the standard OpenAPI methods that the bundled documents do not use.
func TestADR0001DeclaredVerbs(t *testing.T) {
	assertEveryOperationReachable(t, []byte(`{
 "openapi":"3.0.3", "info":{"title":"Method probe","version":"1"},
 "paths":{"/probe":{
  "head":{"responses":{"204":{"description":"ok"}}},
  "options":{"responses":{"204":{"description":"ok"}}},
  "trace":{"responses":{"204":{"description":"ok"}}},
  "patch":{"responses":{"204":{"description":"ok"}}}
 }}}`))
}

// A new path, inherited filter, and body must work together. Neither the
// Keycloak version in info nor a previous path selects the request shape.
func TestADR0001NewOperation(t *testing.T) {
	const doc = `{
 "openapi":"3.0.3", "info":{"title":"Extension","version":"VERSION"},
 "paths":{"/vault/{slot}/rotations":{
  "parameters":[{"in":"path","name":"slot","required":true,"schema":{"type":"string"}},
   {"in":"query","name":"strategy","required":true,"schema":{"type":"string"}}],
  "patch":{"requestBody":{"required":true,"content":{"application/json":{"schema":{
   "type":"object","required":["delta"],"properties":{"delta":{"type":"integer"}}}}}},
   "responses":{
    "200":{"description":"count","content":{"application/json":{"schema":{"type":"integer"}}}},
    "201":{"description":"record","content":{"application/json":{"schema":{"type":"object","required":["ref"],"properties":{"ref":{"type":"string"}}}}}}
   }}
 }}}`
	const path = "/vault/{slot}/rotations"
	call := Call{Path: path, Verb: Patch, Params: P{"slot": "north", "strategy": "one + two"}, Body: json.RawMessage(`{"delta":3}`)}
	for _, version := range []string{"26.6.2", "99.0.0"} {
		t.Run(version, func(t *testing.T) {
			spec := []byte(strings.Replace(doc, "VERSION", version, 1))
			c, got := newInvokeServer(t, spec, http.StatusOK, "3")
			out, err := c.Invoke(t.Context(), call)
			require.NoError(t, err)
			assert.JSONEq(t, "3", string(out))
			assert.Equal(t, http.MethodPatch, got.Method)
			assert.Equal(t, "/vault/north/rotations", got.Path)
			assert.Equal(t, url.Values{"strategy": {"one + two"}}.Encode(), got.RawQuery)
			assert.Equal(t, "application/json", got.ContentType)
			assert.JSONEq(t, `{"delta":3}`, string(got.Body))
		})
	}
	t.Run("response schema follows status", func(t *testing.T) {
		const record = `{"ref":"r1"}`
		c, _ := newInvokeServer(t, []byte(doc), http.StatusCreated, record)
		out, err := c.Invoke(t.Context(), call)
		assert.NoError(t, err)
		assert.JSONEq(t, record, string(out))
		c, _ = newInvokeServer(t, []byte(doc), http.StatusCreated, "3")
		out, err = c.Invoke(t.Context(), call)
		assert.ErrorIs(t, err, ErrValidation, "200 schema does not apply to a 201 response")
		assert.JSONEq(t, "3", string(out))
	})
	t.Run("integer response rejects arrays", func(t *testing.T) {
		for _, body := range []string{"[]", "[3]"} {
			c, _ := newInvokeServer(t, []byte(doc), http.StatusOK, body)
			out, err := c.Invoke(t.Context(), call)
			assert.ErrorIs(t, err, ErrValidation, "expected an integer, got %s", body)
			assert.Equal(t, body, string(out))
		}
	})
	t.Run("undeclared or invalid input never reaches server", func(t *testing.T) {
		c, got := newInvokeServer(t, []byte(doc), http.StatusOK, "3")
		for _, invalid := range []Call{
			{Path: "/unknown", Verb: Patch},
			{Path: path, Verb: Delete, Params: call.Params},
			{Path: path, Verb: Patch, Params: P{"slot": "north"}, Body: call.Body},
			{Path: path, Verb: Patch, Params: call.Params, Body: json.RawMessage(`{"delta":"x"}`)},
		} {
			_, err := c.Invoke(t.Context(), invalid)
			assert.ErrorIs(t, err, ErrValidation)
			require.Empty(t, got.Method, "forbidden request: %s %s", got.Method, got.Path)
		}
	})
}
