package kcapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/internal/testutil"
)

// These tests are the evidence for ADR 0001 (spec-driven dynamic API access).

var conformancePlaceholder = regexp.MustCompile("\\{([^}]+)\\}")

// conformanceSample builds a value the raw JSON schema accepts: required
// object properties only, the first enum value, a fixed value per type.
func conformanceSample(doc map[string]any, schema map[string]any) any {
	if ref, ok := schema["$ref"].(string); ok {
		node := any(doc)
		for _, part := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
			node = node.(map[string]any)[part]
		}
		return conformanceSample(doc, node.(map[string]any))
	}
	if enum, ok := schema["enum"].([]any); ok && len(enum) > 0 {
		return enum[0]
	}
	switch schema["type"] {
	case "array":
		return []any{}
	case "string":
		return "x"
	case "integer", "number":
		return 7
	case "boolean":
		return true
	}
	out := map[string]any{}
	properties, _ := schema["properties"].(map[string]any)
	required, _ := schema["required"].([]any)
	for _, name := range required {
		if property, ok := properties[name.(string)].(map[string]any); ok {
			out[name.(string)] = conformanceSample(doc, property)
		}
	}
	return out
}

// conformancePathValue is the placeholder value for one path parameter of an
// operation: a number when the spec declares a number, a name-specific string
// in all other cases.
func conformancePathValue(name string, item, operation map[string]any) string {
	for _, owner := range []map[string]any{operation, item} {
		params, _ := owner["parameters"].([]any)
		for _, raw := range params {
			param := raw.(map[string]any)
			if param["in"] != "path" || param["name"] != name {
				continue
			}
			schema, _ := param["schema"].(map[string]any)
			if schema["type"] == "integer" || schema["type"] == "number" {
				return "7"
			}
		}
	}
	return "v-" + name
}

// assertEveryOperationReachable calls Invoke with the exact path template for
// every (path, method) pair of the spec and checks what the server received.
func assertEveryOperationReachable(t *testing.T, specBytes []byte) {
	t.Helper()
	var doc map[string]any
	require.NoError(t, json.Unmarshal(specBytes, &doc))

	var mu sync.Mutex
	var gotMethod, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotMethod, gotPath = r.Method, r.URL.EscapedPath()
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	c := newInvokeClient(t, srv.URL, specBytes)

	methods := map[string]bool{"get": true, "put": true, "post": true, "delete": true, "patch": true, "head": true, "options": true, "trace": true}
	total, reached := 0, 0
	for template, rawItem := range doc["paths"].(map[string]any) {
		item := rawItem.(map[string]any)
		for method, rawOperation := range item {
			if !methods[method] {
				continue
			}
			total++
			operation := rawOperation.(map[string]any)
			call := Call{Path: template, Verb: Verb(strings.ToUpper(method)), Params: P{}}
			want := template
			for _, match := range conformancePlaceholder.FindAllStringSubmatch(template, -1) {
				value := conformancePathValue(match[1], item, operation)
				call.Params[match[1]] = value
				want = strings.ReplaceAll(want, match[0], value)
			}
			if requestBody, ok := operation["requestBody"].(map[string]any); ok && requestBody["required"] == true {
				for _, media := range requestBody["content"].(map[string]any) {
					schema, _ := media.(map[string]any)["schema"].(map[string]any)
					call.Body = conformanceSample(doc, schema)
					break
				}
			}

			mu.Lock()
			gotMethod, gotPath = "", ""
			mu.Unlock()
			_, err := c.Invoke(context.Background(), call)
			if !assert.NoError(t, err, "%s %s", method, template) {
				continue
			}
			if assert.Equal(t, strings.ToUpper(method), gotMethod, "method of %s %s", method, template) &&
				assert.Equal(t, want, gotPath, "path of %s %s", method, template) {
				reached++
			}
		}
	}

	ops, err := c.Operations(OpFilter{})
	require.NoError(t, err)
	require.NotZero(t, total)
	assert.Equal(t, total, len(ops), "Operations() must list every (path, method) pair of the spec")
	assert.Equal(t, total, reached, "every (path, method) pair of the spec must be reachable through Invoke")
	t.Logf("reached %d of %d operations", reached, total)
}

// renamePathParameters returns a copy of the spec where every path parameter
// has a new name, in the path templates and in the parameter declarations.
func renamePathParameters(t *testing.T, specBytes []byte) []byte {
	t.Helper()
	var doc map[string]any
	require.NoError(t, json.Unmarshal(specBytes, &doc))
	rename := func(owner map[string]any) {
		params, _ := owner["parameters"].([]any)
		for _, raw := range params {
			if param := raw.(map[string]any); param["in"] == "path" {
				param["name"] = param["name"].(string) + "_r"
			}
		}
	}
	renamed := map[string]any{}
	for template, rawItem := range doc["paths"].(map[string]any) {
		item := rawItem.(map[string]any)
		rename(item)
		for _, rawOperation := range item {
			if operation, ok := rawOperation.(map[string]any); ok {
				rename(operation)
			}
		}
		renamed[conformancePlaceholder.ReplaceAllString(template, "{${1}_r}")] = item
	}
	doc["paths"] = renamed
	out, err := json.Marshal(doc)
	require.NoError(t, err)
	return out
}

func TestConformance_EveryOperationIsReachable(t *testing.T) {
	specBytes, err := os.ReadFile(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)

	t.Run("bundled spec", func(t *testing.T) {
		assertEveryOperationReachable(t, specBytes)
	})
	t.Run("every path parameter renamed", func(t *testing.T) {
		assertEveryOperationReachable(t, renamePathParameters(t, specBytes))
	})
}

// conformanceSpec has shapes the resource guess and the JSON-only request path
// cannot serve: two paths with the same last segment and verb, an array query
// parameter, an object-typed path parameter, bodies that are not JSON and a
// response that is not JSON.
const conformanceSpec = `{
  "openapi": "3.0.3",
  "info": {"title": "kcapi conformance", "version": "0.0.0"},
  "paths": {
    "/things/count": {
      "get": {"responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "integer"}}}}}}
    },
    "/boxes/{box}/things/count": {
      "get": {
        "parameters": [{"name": "box", "in": "path", "required": true, "schema": {"type": "string"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "integer"}}}}}
      }
    },
    "/things/{id}": {
      "get": {
        "parameters": [
          {"name": "id", "in": "path", "required": true, "schema": {"type": "string"}},
          {"name": "tags", "in": "query", "schema": {"type": "array", "items": {"type": "string"}}},
          {"name": "max", "in": "query", "schema": {"type": "integer"}}
        ],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {
          "type": "object", "required": ["name"], "properties": {"name": {"type": "string"}}
        }}}}}
      }
    },
    "/things/{id}/activate/{kind}": {
      "post": {
        "parameters": [
          {"name": "id", "in": "path", "required": true, "schema": {"type": "string"}},
          {"name": "kind", "in": "path", "required": true, "schema": {"type": "object"}}
        ],
        "responses": {"204": {"description": "No Content"}}
      }
    },
    "/things/{id}/label": {
      "put": {
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string"}}],
        "requestBody": {"content": {"text/plain": {"schema": {"type": "string"}}}},
        "responses": {"200": {"description": "OK", "content": {"text/plain": {"schema": {"type": "string"}}}}}
      }
    },
    "/things/invite": {
      "post": {
        "requestBody": {"content": {"application/x-www-form-urlencoded": {"schema": {
          "type": "object", "properties": {"email": {"type": "string"}}
        }}}},
        "responses": {"204": {"description": "No Content"}}
      }
    }
  }
}`

// newConformanceServer serves one response with the given content type and
// records the request.
func newConformanceServer(t *testing.T, contentType, responseBody string) (*Client, *capturedRequest, *int) {
	t.Helper()
	captured := &capturedRequest{}
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		body, _ := io.ReadAll(r.Body)
		*captured = capturedRequest{
			Method:      r.Method,
			Path:        r.URL.Path,
			RawQuery:    r.URL.RawQuery,
			Accept:      r.Header.Get("Accept"),
			ContentType: r.Header.Get("Content-Type"),
			Body:        body,
		}
		if responseBody == "" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write([]byte(responseBody))
	}))
	t.Cleanup(srv.Close)
	return newInvokeClient(t, srv.URL, []byte(conformanceSpec)), captured, &hits
}

func TestConformance_PathAddressesExactOperation(t *testing.T) {
	c, captured, _ := newConformanceServer(t, "application/json", "3")

	// The resource guess takes the other path with the same last segment.
	_, err := c.Invoke(context.Background(), Call{Path: "/boxes/{box}/things/count", Verb: Get, Params: P{"box": "b1"}})
	require.NoError(t, err)
	assert.Equal(t, "/boxes/b1/things/count", captured.Path)

	_, err = c.Invoke(context.Background(), Call{Path: "/things/count", Verb: Get})
	require.NoError(t, err)
	assert.Equal(t, "/things/count", captured.Path)

	_, err = c.Invoke(context.Background(), Call{Path: "/things/count", Verb: Delete})
	require.ErrorIs(t, err, ErrValidation, "a verb the spec does not define for the path is rejected")

	ops, err := c.Operations(OpFilter{Search: "boxes"})
	require.NoError(t, err)
	require.Len(t, ops, 1)
	assert.Equal(t, "/boxes/{box}/things/count", ops[0].Path, "Operations reports the template that Call.Path accepts")
}

func TestConformance_ObjectTypedPathParameterIsAccepted(t *testing.T) {
	c, captured, _ := newConformanceServer(t, "", "")

	_, err := c.Invoke(context.Background(), Call{Path: "/things/{id}/activate/{kind}", Verb: Post, Params: P{"id": "t1", "kind": "user"}})
	require.NoError(t, err)
	assert.Equal(t, "/things/t1/activate/user", captured.Path)
}

func TestConformance_ArrayQueryParameterSendsRepeatedKeys(t *testing.T) {
	c, captured, _ := newConformanceServer(t, "application/json", `{"name":"n"}`)

	_, err := c.Invoke(context.Background(), Call{Path: "/things/{id}", Verb: Get, Params: P{"id": "t1", "tags": "a,b", "max": "5"}})
	require.NoError(t, err)
	query, err := url.ParseQuery(captured.RawQuery)
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b"}, query["tags"])
	assert.Equal(t, []string{"5"}, query["max"])
}

func TestConformance_UndeclaredParamIsRejectedBeforeTheRequest(t *testing.T) {
	c, _, hits := newConformanceServer(t, "application/json", `{"name":"n"}`)

	_, err := c.Invoke(context.Background(), Call{Path: "/things/{id}", Verb: Get, Params: P{"id": "t1", "bogus": "x"}})
	require.ErrorIs(t, err, ErrValidation)
	assert.Contains(t, err.Error(), "bogus")
	assert.Zero(t, *hits, "nothing is sent")
}

func TestConformance_BodyUsesDeclaredContentType(t *testing.T) {
	t.Run("text/plain sends the raw string", func(t *testing.T) {
		c, captured, _ := newConformanceServer(t, "", "")
		_, err := c.Invoke(context.Background(), Call{Path: "/things/{id}/label", Verb: Put, Params: P{"id": "t1"}, Body: "my label"})
		require.NoError(t, err)
		assert.Equal(t, "text/plain", captured.ContentType)
		assert.Equal(t, "my label", string(captured.Body))
		assert.Equal(t, "text/plain", captured.Accept, "Accept comes from the declared response media types")
	})
	t.Run("text/plain accepts a JSON string from the CLI and MCP", func(t *testing.T) {
		c, captured, _ := newConformanceServer(t, "", "")
		_, err := c.Invoke(context.Background(), Call{Path: "/things/{id}/label", Verb: Put, Params: P{"id": "t1"}, Body: json.RawMessage(`"my label"`)})
		require.NoError(t, err)
		assert.Equal(t, "my label", string(captured.Body))
	})
	t.Run("form-urlencoded encodes a JSON object", func(t *testing.T) {
		c, captured, _ := newConformanceServer(t, "", "")
		_, err := c.Invoke(context.Background(), Call{Path: "/things/invite", Verb: Post, Body: map[string]any{"email": "a@b.c"}})
		require.NoError(t, err)
		assert.Equal(t, "application/x-www-form-urlencoded", captured.ContentType)
		assert.Equal(t, "email=a%40b.c", string(captured.Body))
	})
	t.Run("a body of the wrong shape is rejected before the request", func(t *testing.T) {
		c, _, hits := newConformanceServer(t, "", "")
		_, err := c.Invoke(context.Background(), Call{Path: "/things/invite", Verb: Post, Body: "not an object"})
		require.ErrorIs(t, err, ErrValidation)
		assert.Zero(t, *hits)
	})
}

func TestConformance_ResponseIsCheckedAgainstTheSpec(t *testing.T) {
	get := Call{Path: "/things/{id}", Verb: Get, Params: P{"id": "t1"}}

	t.Run("a JSON response that matches the schema is returned", func(t *testing.T) {
		c, captured, _ := newConformanceServer(t, "application/json", `{"name":"n"}`)
		out, err := c.Invoke(context.Background(), get)
		require.NoError(t, err)
		assert.JSONEq(t, `{"name":"n"}`, string(out))
		assert.Equal(t, "application/json", captured.Accept)
	})
	t.Run("a JSON response that does not match the schema is a validation error", func(t *testing.T) {
		c, _, _ := newConformanceServer(t, "application/json", `{"name":5}`)
		_, err := c.Invoke(context.Background(), get)
		require.ErrorIs(t, err, ErrValidation)
		assert.Contains(t, err.Error(), "response")
	})
	t.Run("a response that is not JSON is returned as raw bytes by InvokeResponse", func(t *testing.T) {
		c, _, _ := newConformanceServer(t, "text/plain", "plain text")
		call := Call{Path: "/things/{id}/label", Verb: Put, Params: P{"id": "t1"}, Body: "x"}

		resp, err := c.InvokeResponse(context.Background(), call)
		require.NoError(t, err)
		assert.Equal(t, "plain text", string(resp.Body))
		assert.Equal(t, "text/plain", resp.ContentType)
		assert.False(t, resp.IsJSON())

		_, err = c.Invoke(context.Background(), call)
		require.Error(t, err, "Invoke does not return bytes that are not JSON as json.RawMessage")
	})
}

// Call.Realm fills the realm placeholder under the name the spec gives it.
func TestConformance_RealmFillsRenamedRealmPlaceholder(t *testing.T) {
	specBytes, err := os.ReadFile(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	c := newInvokeClient(t, srv.URL, renamePathParameters(t, specBytes))

	_, err = c.Invoke(context.Background(), Call{Path: "/admin/realms/{realm_r}/groups/count", Verb: Get, Realm: "demo"})
	require.NoError(t, err)
	assert.Equal(t, "/admin/realms/demo/groups/count", gotPath)
}
