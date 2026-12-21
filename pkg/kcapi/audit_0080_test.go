package kcapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// audit0080Recorder answers every request with an empty JSON object and keeps
// what reached the transport: how many requests, and the last query and body.
type audit0080Recorder struct {
	mu       sync.Mutex
	requests int
	query    string
	body     string
}

func (r *audit0080Recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	var sent []byte
	if req.Body != nil {
		sent, _ = io.ReadAll(req.Body)
	}
	r.mu.Lock()
	r.requests++
	r.query = req.URL.RawQuery
	r.body = string(sent)
	r.mu.Unlock()
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader("{}")),
	}, nil
}

// Values the caller supplies must meet the constraints the spec declares for
// them. Each case is one call; a rejected call must fail with ErrValidation
// and send nothing, an accepted call must send exactly one request with the
// supplied query and body.
func TestAudit0080DeclaredConstraintsOnSuppliedValues(t *testing.T) {
	const spec = `{
    "openapi":"3.0.3", "info":{"title":"Constraints","version":"1"},
    "paths":{
      "/realms/{realm}/users":{"post":{
        "parameters":[{"name":"realm","in":"path","required":true,"schema":{"type":"string"}}],
        "requestBody":{"content":{"application/json":{"schema":{
          "type":"object","properties":{"username":{"type":"string"}}
        }}}},
        "responses":{"200":{"description":"OK"}}
      }},
      "/realms/{realm}/profiles":{"post":{
        "parameters":[{"name":"realm","in":"path","required":true,"schema":{"type":"string"}}],
        "requestBody":{"content":{"application/json":{"schema":{
          "type":"object","nullable":true,"properties":{"username":{"type":"string"}}
        }}}},
        "responses":{"200":{"description":"OK"}}
      },"put":{
        "parameters":[{"name":"realm","in":"path","required":true,"schema":{"type":"string"}}],
        "requestBody":{"required":true,"content":{"application/json":{"schema":{
          "type":"object","nullable":true,"properties":{"username":{"type":"string"}}
        }}}},
        "responses":{"200":{"description":"OK"}}
      }},
      "/realms/{realm}/settings":{"put":{
        "parameters":[{"name":"realm","in":"path","required":true,"schema":{"type":"string"}}],
        "requestBody":{"content":{"application/json":{"schema":{
          "type":"object","properties":{
            "displayName":{"type":"string"},
            "supportedLocales":{"type":"array","uniqueItems":true,"items":{"type":"string"}},
            "nullableLocales":{"type":"array","nullable":true,"uniqueItems":true,"items":{"type":"string"}},
            "aliases":{"type":"array","items":{"type":"string"}},
            "members":{"type":"array","uniqueItems":true,"items":{"type":"object"}}
          }
        }}}},
        "responses":{"200":{"description":"OK"}}
      }},
      "/realms/{realm}/events":{"get":{
        "parameters":[
          {"name":"realm","in":"path","required":true,"schema":{"type":"string"}},
          {"name":"max","in":"query","schema":{"type":"integer"}},
          {"name":"ids","in":"query","schema":{"type":"array","minItems":1,"items":{"type":"integer"}}},
          {"name":"briefRepresentation","in":"query","schema":{"type":"boolean"}},
          {"name":"search","in":"query","schema":{"type":"string"}}
        ],
        "responses":{"200":{"description":"OK"}}
      }}
    }
  }`

	raw := func(text string) json.RawMessage { return json.RawMessage(text) }
	create := func(body any) Call {
		return Call{Path: "/realms/{realm}/users", Verb: Post, Params: P{"realm": "r"}, Body: body}
	}
	profile := func(verb Verb, body any) Call {
		return Call{Path: "/realms/{realm}/profiles", Verb: verb, Params: P{"realm": "r"}, Body: body}
	}
	settings := func(text string) Call {
		return Call{Path: "/realms/{realm}/settings", Verb: Put, Params: P{"realm": "r"}, Body: raw(text)}
	}
	events := func(params P) Call {
		params["realm"] = "r"
		return Call{Path: "/realms/{realm}/events", Verb: Get, Params: params}
	}

	for _, tc := range []struct {
		name      string
		call      Call
		invalid   bool   // the call must fail validation and send nothing
		mention   string // text the validation error must contain
		wantQuery string // sent query of an accepted call
		wantBody  string // sent body of an accepted call; empty means none
	}{
		// An explicit null is a supplied value: it needs a schema that allows it.
		{name: "null_body_for_non_nullable_object_rejected", call: create(raw("null")), invalid: true},
		{name: "omitted_optional_body_valid", call: create(nil)},
		{name: "null_body_for_nullable_object_valid", call: profile(Post, raw("null")), wantBody: "null"},
		{name: "required_nullable_body_null_valid", call: profile(Put, raw("null")), wantBody: "null"},
		{name: "required_nullable_body_omitted_rejected", call: profile(Put, nil), invalid: true, mention: "request body"},
		{name: "object_body_valid", call: create(raw(`{"username":"a"}`)), wantBody: `{"username":"a"}`},
		{name: "null_property_for_non_nullable_string_rejected", call: settings(`{"displayName":null}`), invalid: true, mention: "displayName"},
		{name: "null_property_for_nullable_array_valid", call: settings(`{"nullableLocales":null}`), wantBody: `{"nullableLocales":null}`},

		// A supplied empty value is not an omitted parameter.
		{name: "empty_integer_parameter_rejected", call: events(P{"max": ""}), invalid: true, mention: "max"},
		{name: "empty_integer_array_rejected", call: events(P{"ids": ""}), invalid: true, mention: "ids"},
		{name: "integer_array_valid", call: events(P{"ids": "7"}), wantQuery: "ids=7"},
		{name: "empty_boolean_parameter_rejected", call: events(P{"briefRepresentation": ""}), invalid: true, mention: "briefRepresentation"},
		{name: "empty_string_parameter_valid", call: events(P{"search": ""}), wantQuery: "search="},
		{name: "omitted_parameters_valid", call: events(P{})},
		{name: "integer_parameter_valid", call: events(P{"max": "5"}), wantQuery: "max=5"},
		{name: "non_numeric_integer_parameter_rejected", call: events(P{"max": "abc"}), invalid: true, mention: "max"},
		{name: "boolean_parameter_valid", call: events(P{"briefRepresentation": "true"}), wantQuery: "briefRepresentation=true"},

		// uniqueItems binds only the arrays that declare it.
		{name: "duplicate_locales_rejected", call: settings(`{"supportedLocales":["en","de","en"]}`), invalid: true, mention: "supportedLocales"},
		{name: "distinct_locales_valid", call: settings(`{"supportedLocales":["en","de"]}`), wantBody: `{"supportedLocales":["en","de"]}`},
		{name: "duplicates_valid_without_unique_items", call: settings(`{"aliases":["a","a"]}`), wantBody: `{"aliases":["a","a"]}`},
		{name: "duplicates_in_nullable_unique_array_rejected", call: settings(`{"nullableLocales":["en","en"]}`), invalid: true, mention: "nullableLocales"},
		{name: "distinct_nullable_unique_array_valid", call: settings(`{"nullableLocales":["en","de"]}`), wantBody: `{"nullableLocales":["en","de"]}`},
		{name: "objects_with_reordered_keys_rejected", call: settings(`{"members":[{"a":1,"b":2},{"b":2,"a":1}]}`), invalid: true, mention: "members"},
		{name: "objects_with_different_values_valid", call: settings(`{"members":[{"a":1,"b":2},{"a":1,"b":3}]}`), wantBody: `{"members":[{"a":1,"b":2},{"a":1,"b":3}]}`},
		{name: "objects_with_reordered_nested_arrays_valid", call: settings(`{"members":[{"a":[1,2]},{"a":[2,1]}]}`), wantBody: `{"members":[{"a":[1,2]},{"a":[2,1]}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transport := &audit0080Recorder{}
			c, err := New(Config{
				BaseURL: "https://example.invalid",
				Spec:    SpecSource{Raw: []byte(spec)},
				Auth:    staticTokenProvider("test-token"),
				HTTP:    &http.Client{Transport: transport},
			})
			require.NoError(t, err)

			_, invoked := c.InvokeResponse(context.Background(), tc.call)

			if tc.invalid {
				require.ErrorIs(t, invoked, ErrValidation, "the call breaks a declared constraint")
				assert.Contains(t, invoked.Error(), tc.mention)
				assert.Zero(t, transport.requests, "a rejected call must not reach the server")
				return
			}
			require.NoError(t, invoked)
			assert.Equal(t, 1, transport.requests, "a valid call sends one request")
			assert.Equal(t, tc.wantQuery, transport.query)
			if tc.wantBody == "" {
				assert.Empty(t, transport.body)
			} else {
				assert.JSONEq(t, tc.wantBody, transport.body)
			}
		})
	}
}
