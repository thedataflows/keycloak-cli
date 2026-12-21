package kcapi

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// audit0079Counter counts the requests that reach the transport and answers
// each with an empty JSON object.
type audit0079Counter struct{ requests atomic.Int32 }

func (c *audit0079Counter) RoundTrip(*http.Request) (*http.Response, error) {
	c.requests.Add(1)
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader("{}")),
	}, nil
}

// ValidateCall is the offline check of Invoke: for the same call it must agree
// with the real invocation, and it must not send a request.
func TestAudit0079PreflightMatchesInvocation(t *testing.T) {
	const spec = `{
	  "openapi":"3.0.3", "info":{"title":"Preflight","version":"1"},
	  "paths":{
	    "/things/{id}":{"get":{
	      "parameters":[{"name":"id","in":"path","required":true,"schema":{"type":"string"}}],
	      "responses":{"200":{"description":"OK"}}
	    }},
	    "/forms/{id}":{"post":{
	      "parameters":[{"name":"id","in":"path","required":true,"schema":{"type":"string"}}],
	      "requestBody":{"content":{"application/x-www-form-urlencoded":{}}},
	      "responses":{"200":{"description":"OK"}}
	    }},
	    "/notes/{id}":{"post":{
	      "parameters":[{"name":"id","in":"path","required":true,"schema":{"type":"string"}}],
	      "requestBody":{"content":{"text/plain":{}}},
	      "responses":{"200":{"description":"OK"}}
	    }}
	  }
	}`

	for _, tc := range []struct {
		name   string
		path   string
		method string
		call   func() Call // fresh on each use, so a changed caller value shows
		want   string      // text both paths must report; empty means a valid call
	}{
		{"get_body_rejected", "/things/{id}", http.MethodGet, func() Call {
			return Call{Path: "/things/{id}", Verb: Get, Params: P{"id": "a"}, Body: map[string]any{"x": "y"}}
		}, "does not accept a request body"},
		{"dot_segment_rejected", "/things/{id}", http.MethodGet, func() Call {
			return Call{Path: "/things/{id}", Verb: Get, Params: P{"id": "."}}
		}, "path value"},
		{"dot_dot_segment_rejected", "/things/{id}", http.MethodGet, func() Call {
			return Call{Path: "/things/{id}", Verb: Get, Params: P{"id": ".."}}
		}, "path value"},
		{"form_string_rejected", "/forms/{id}", http.MethodPost, func() Call {
			return Call{Path: "/forms/{id}", Verb: Post, Params: P{"id": "a"}, Body: "a=b"}
		}, "takes a form"},
		{"form_list_rejected", "/forms/{id}", http.MethodPost, func() Call {
			return Call{Path: "/forms/{id}", Verb: Post, Params: P{"id": "a"}, Body: []any{"a=b"}}
		}, "takes a form"},
		{"text_object_rejected", "/notes/{id}", http.MethodPost, func() Call {
			return Call{Path: "/notes/{id}", Verb: Post, Params: P{"id": "a"}, Body: map[string]any{"x": "y"}}
		}, "must be a string"},
		{"text_number_rejected", "/notes/{id}", http.MethodPost, func() Call {
			return Call{Path: "/notes/{id}", Verb: Post, Params: P{"id": "a"}, Body: 42}
		}, "must be a string"},

		// Positive controls: the same call passes both paths and stays intact.
		{"get_without_body_valid", "/things/{id}", http.MethodGet, func() Call {
			return Call{Path: "/things/{id}", Verb: Get, Params: P{"id": "a.b"}}
		}, ""},
		{"form_object_valid", "/forms/{id}", http.MethodPost, func() Call {
			return Call{Path: "/forms/{id}", Verb: Post, Params: P{"id": "a"}, Body: map[string]any{"k": "v"}}
		}, ""},
		{"text_string_valid", "/notes/{id}", http.MethodPost, func() Call {
			return Call{Path: "/notes/{id}", Verb: Post, Params: P{"id": "a"}, Body: "hello"}
		}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transport := &audit0079Counter{}
			c, err := New(Config{
				BaseURL: "https://example.invalid",
				Spec:    SpecSource{Raw: []byte(spec)},
				Auth:    staticTokenProvider("test-token"),
				HTTP:    &http.Client{Transport: transport},
			})
			require.NoError(t, err)

			call := tc.call()
			preflight := ValidateCall(c.Spec(), tc.path, tc.method, call)
			assert.Zero(t, transport.requests.Load(), "preflight must not send a request")

			_, invoked := c.InvokeResponse(context.Background(), call)
			assert.Equal(t, tc.call(), call, "the caller data must not change")

			if tc.want == "" {
				assert.NoError(t, preflight, "preflight rejects a call that invocation accepts")
				assert.NoError(t, invoked)
				assert.EqualValues(t, 1, transport.requests.Load(), "a valid call sends one request")
				return
			}
			require.ErrorIs(t, invoked, ErrValidation, "invocation rejects the call")
			assert.Contains(t, invoked.Error(), tc.want)
			assert.EqualValues(t, 0, transport.requests.Load(), "a rejected call sends no request")
			require.Error(t, preflight, "preflight approves a call that fails before dispatch")
			assert.Contains(t, preflight.Error(), tc.want)
		})
	}
}
