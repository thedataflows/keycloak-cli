package kcapi

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type audit0058Response struct {
	status int
	body   io.Reader
}

func (r *audit0058Response) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: r.status,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(r.body),
	}, nil
}

func TestAudit0058APIResponses(t *testing.T) {
	// The list has no response schema: the reader must still reject null.
	const spec = `{
	  "openapi":"3.0.3", "info":{"title":"Responses","version":"1"},
	  "paths":{
	    "/realms":{"get":{"responses":{"200":{"description":"OK"}}}},
	    "/realms/{realm}":{"get":{
	      "parameters":[{"name":"realm","in":"path","required":true,"schema":{"type":"string"}}],
	      "responses":{"200":{"description":"OK","content":{"application/json":{
	        "schema":{"$ref":"#/components/schemas/RealmRepresentation"}
	      }}}}
	    }}
	  },
	  "components":{"schemas":{"RealmRepresentation":{"type":"object","properties":{"realm":{"type":"string"}}}}}
	}`
	reply := &audit0058Response{status: http.StatusOK}
	cfg := Config{
		BaseURL: "https://example.invalid",
		Spec:    SpecSource{Raw: []byte(spec)},
		Auth:    staticTokenProvider("test-token"),
		HTTP:    &http.Client{Transport: reply},
	}
	c, err := New(cfg)
	require.NoError(t, err)
	runtime, err := NewRuntimeClient(RuntimeConfig{BaseURL: cfg.BaseURL, Spec: c.Spec(), HTTP: cfg.HTTP}, cfg.Auth)
	require.NoError(t, err)
	realm := c.Spec().RootResource("demo")
	list := Call{Path: "/realms", Verb: Get}

	const item = `{"realm":"demo"}`
	const page = `[` + item + `]`
	const limit = 10 << 20
	// Stream trailing whitespace so even a complete JSON prefix tests the byte limit.
	chunk := strings.Repeat(" ", 64<<10)
	body := func(value string, size int) io.Reader {
		parts := []io.Reader{strings.NewReader(value)}
		for left := size - len(value); left > 0; left -= len(chunk) {
			parts = append(parts, strings.NewReader(chunk[:min(left, len(chunk))]))
		}
		return io.MultiReader(parts...)
	}

	for _, tc := range []struct {
		name, object, array string
		size                int
		valid               bool
	}{
		{"valid", item, page, 0, true},
		{"null", `null`, `null`, 0, false},
		{"trailing_text", item + ` incomplete`, page + ` incomplete`, 0, false},
		{"second_value", item + ` {}`, `[] {"error":"incomplete"}`, 0, false},
		{"at_limit", item, page, limit, true},
		{"over_limit", item, page, limit + 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reply.body = body(tc.object, tc.size)
			got, found, itemErr := runtime.FetchResource(t.Context(), realm)
			reply.body = body(tc.array, tc.size)
			rows, pageErr := runtime.FetchPathCollection(t.Context(), list.Path, nil)
			if tc.valid {
				require.NoError(t, itemErr)
				require.True(t, found)
				assert.Equal(t, "demo", got.Data["realm"])
				require.NoError(t, pageErr)
				require.Len(t, rows, 1)
				assert.Equal(t, "demo", rows[0]["realm"])
			} else {
				assert.Error(t, itemErr, "FetchResource")
				assert.False(t, found)
				assert.Empty(t, got.Data)
				assert.Error(t, pageErr, "FetchPathCollection")
				assert.Empty(t, rows)
				if tc.size > limit {
					assert.ErrorContains(t, itemErr, "exceeds")
					assert.ErrorContains(t, pageErr, "exceeds")
				}
			}
			if tc.size == 0 {
				reply.body = strings.NewReader(tc.array)
				items, err := c.ListAll(t.Context(), list)
				if tc.valid {
					require.NoError(t, err)
					require.Len(t, items, 1)
					assert.JSONEq(t, item, string(items[0]))
				} else {
					assert.Error(t, err, "ListAll")
					assert.Empty(t, items)
				}
			}
		})
	}

	t.Run("object_route", func(t *testing.T) {
		reply.body = strings.NewReader(item)
		rows, err := runtime.FetchPathCollection(t.Context(), "/realms/{realm}", P{"realm": "demo"})
		require.NoError(t, err)
		require.Len(t, rows, 1)
		assert.Equal(t, "demo", rows[0]["realm"])
	})
	t.Run("empty_item", func(t *testing.T) {
		reply.body = http.NoBody
		_, found, err := runtime.FetchResource(t.Context(), realm)
		require.Error(t, err)
		assert.False(t, found)
	})
	t.Run("empty_collection", func(t *testing.T) {
		reply.body = http.NoBody
		for _, status := range []int{http.StatusOK, http.StatusNoContent} {
			reply.status = status
			rows, err := runtime.FetchPathCollection(t.Context(), list.Path, nil)
			require.NoError(t, err)
			assert.Empty(t, rows)
			items, err := c.ListAll(t.Context(), list)
			require.NoError(t, err)
			assert.Empty(t, items)
		}
	})
	t.Run("missing_item", func(t *testing.T) {
		reply.status = http.StatusNotFound
		reply.body = strings.NewReader(`null`)
		_, found, err := runtime.FetchResource(t.Context(), realm)
		require.NoError(t, err)
		assert.False(t, found)
	})
	t.Run("bounded_server_error", func(t *testing.T) {
		const excerpt = 4 << 10
		data := strings.NewReader(strings.Repeat("x", 2*excerpt))
		reply.status = http.StatusInternalServerError
		reply.body = data
		_, err := c.InvokeResponse(t.Context(), list)
		var failure *Error
		require.ErrorAs(t, err, &failure)
		assert.Equal(t, http.StatusInternalServerError, failure.Status)
		assert.Equal(t, KindServer, failure.Kind)
		assert.NotEmpty(t, failure.Body)
		assert.LessOrEqual(t, len(failure.Body), excerpt, "excerpt bytes")
		assert.LessOrEqual(t, 2*excerpt-data.Len(), excerpt, "bytes read")
	})
}

// audit0058Reply answers every request with one canned 200 reply.
type audit0058Reply struct{ contentType, body string }

func (r audit0058Reply) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {r.contentType}},
		Body:       io.NopCloser(strings.NewReader(r.body)),
	}, nil
}

// A body labelled JSON must be JSON, also when the operation declares no
// response schema. Both calls keep the bytes the server sent and report the
// malformed JSON, like they do when a schema is declared.
func TestAudit0058RawJSONResponses(t *testing.T) {
	const spec = `{
	  "openapi":"3.0.3", "info":{"title":"Raw","version":"1"},
	  "paths":{
	    "/raw":{"get":{"responses":{"200":{"description":"OK"}}}},
	    "/declared":{"get":{"responses":{"200":{"description":"OK","content":{"application/json":{
	      "schema":{"type":"object","properties":{"realm":{"type":"string"}}}
	    }}}}}},
	    "/text":{"get":{"responses":{"200":{"description":"OK","content":{"text/plain":{"schema":{"type":"string"}}}}}}}
	  }
	}`
	const (
		ok        = "ok"        // both calls accept the body
		malformed = "malformed" // both calls report malformed JSON
		text      = "text"      // InvokeResponse accepts; Invoke refuses a non-JSON body
	)
	const (
		jsonType = "application/json"
		textType = "text/plain"
	)

	for _, tc := range []struct {
		name, path, contentType, body, want string
	}{
		// Bug: JSON-labelled, no declared schema.
		{"truncated_object", "/raw", jsonType, `{"realm":"demo"`, malformed},
		{"trailing_text", "/raw", jsonType, `{"realm":"demo"} incomplete`, malformed},
		{"second_value", "/raw", jsonType, `{"realm":"demo"} {"error":"incomplete"}`, malformed},
		{"suffix_json_with_charset", "/raw", "application/problem+json; charset=utf-8", `{"title":`, malformed},
		{"upper_case_media_type", "/raw", "APPLICATION/JSON", `[1,`, malformed},
		// Positive controls: valid JSON and empty bodies stay valid.
		{"valid_object", "/raw", jsonType, `{"realm":"demo"}`, ok},
		{"valid_array", "/raw", jsonType, `[{"realm":"demo"},{"realm":"other"}]`, ok},
		{"valid_with_padding", "/raw", jsonType, " \n{\"realm\":\"demo\"}\n", ok},
		{"empty_body", "/raw", jsonType, "", ok},
		{"valid_json_with_text_label", "/raw", textType, `{"realm":"demo"}`, ok},
		// Already correct: a declared schema checks the body.
		{"declared_valid", "/declared", jsonType, `{"realm":"demo"}`, ok},
		{"declared_malformed", "/declared", jsonType, `{"realm":"demo"} incomplete`, malformed},
		// Explicit text stays text: only InvokeResponse returns it.
		{"text_plain", "/text", textType, "plain text", text},
		{"text_label_with_broken_json_bytes", "/raw", textType, `{"realm":"demo"`, text},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := New(Config{
				BaseURL: "https://example.invalid",
				Spec:    SpecSource{Raw: []byte(spec)},
				Auth:    staticTokenProvider("test-token"),
				HTTP:    &http.Client{Transport: audit0058Reply{contentType: tc.contentType, body: tc.body}},
			})
			require.NoError(t, err)
			call := Call{Path: tc.path, Verb: Get}

			// A malformed JSON report is a server fault that names the cause.
			malformedJSON := func(t *testing.T, err error) {
				t.Helper()
				if !assert.Error(t, err, "malformed JSON must be reported") {
					return
				}
				var failure *Error
				if assert.ErrorAs(t, err, &failure) {
					assert.Equal(t, KindServer, failure.Kind)
				}
				assert.ErrorContains(t, err, "not valid JSON")
			}

			t.Run("InvokeResponse", func(t *testing.T) {
				got, err := c.InvokeResponse(t.Context(), call)
				assert.Equal(t, http.StatusOK, got.Status)
				assert.Equal(t, tc.contentType, got.ContentType)
				assert.Equal(t, tc.body, string(got.Body), "bytes as the server sent them")
				if tc.want == malformed {
					malformedJSON(t, err)
					return
				}
				assert.NoError(t, err)
			})
			t.Run("Invoke", func(t *testing.T) {
				out, err := c.Invoke(t.Context(), call)
				switch tc.want {
				case malformed:
					assert.Equal(t, tc.body, string(out), "bytes as the server sent them")
					malformedJSON(t, err)
				case text:
					assert.Empty(t, out)
					assert.ErrorIs(t, err, ErrValidation)
				default:
					assert.NoError(t, err)
					assert.Equal(t, tc.body, string(out))
				}
			})
		})
	}
}
