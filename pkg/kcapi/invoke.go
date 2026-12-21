package kcapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/pb33f/libopenapi/datamodel/high/base"
	v3 "github.com/pb33f/libopenapi/datamodel/high/v3"
	"github.com/pb33f/libopenapi/orderedmap"
)

// maxInvokeResponseBytes is the largest response body Invoke accepts; a
// longer body is an error.
const maxInvokeResponseBytes = 10 << 20

// P carries an Invoke call's parameters: path placeholders plus query params.
// A key that names a placeholder of the resolved operation's path template is
// substituted into the path; every other key must be a query parameter the
// operation declares. For a query parameter with an array schema, the value
// is a comma-separated list.
type P map[string]string

// Call is one generic Invoke request. Exactly one resolution mode must be
// set: Op alone, Path+Verb together, or Resource+Verb together. Path+Verb is
// the only mode that can address every operation of a spec: Operations
// reports the template to use. Realm is a convenience that fills the {realm}
// path placeholder when the template has one and Params does not.
type Call struct {
	Op       string      // operationId; only for specs that define operationIds
	Path     string      // exact spec path template, e.g. "/admin/realms/{realm}/groups/count"; resolved with Verb, no resource guess
	Resource string      // path resource, e.g. "users"; resolved with Verb to the most specific matching path
	Verb     Verb        // HTTP method for Path+Verb and Resource+Verb mode
	Realm    string      // fills {realm} when present in the template and not in Params
	Params   P           // path + query params
	Body     interface{} // JSON-serializable; a string for text media types; rejected on operations without a request body
	// ContentType selects the request media type when the operation declares
	// more than one (JSON and YAML). It must be one that the operation
	// declares. Empty: JSON when declared, the first declared one if not.
	ContentType string
}

// resolvedOp is the outcome of resolving a Call against the spec: the
// operation's method, its raw path template, and its contract for validation.
type resolvedOp struct {
	verb     Verb
	path     string
	contract OperationContract
}

// Response is the result of one operation as the server sent it.
type Response struct {
	Status      int
	ContentType string // value of the Content-Type response header
	Body        []byte // unchanged response body; empty for a 204-style response
}

// IsJSON reports whether the Content-Type of the response is a JSON media
// type.
func (r Response) IsJSON() bool { return isJSONMedia(r.ContentType) }

// Invoke resolves call against the loaded spec, validates it, and performs
// the request, returning the raw JSON response body. An empty (204-style)
// response body is a valid nil result. Failures surface as *Error: validation
// failures before anything is sent, taxonomy-classified errors afterwards.
//
// Invoke returns JSON only. A response body that is not JSON (text, YAML, a
// binary download) is an error here: use InvokeResponse for an operation that
// returns such a body.
//
// When the JSON body does not agree with the response schema of the spec,
// Invoke returns the body together with a validation error (ErrValidation):
// the caller can still read what the server sent.
func (c *Client) Invoke(ctx context.Context, call Call) (json.RawMessage, error) {
	resp, err := c.InvokeResponse(ctx, call)
	if len(bytes.TrimSpace(resp.Body)) == 0 {
		return nil, err // 204-style empty bodies are a valid result
	}
	// A server that sends JSON with a different Content-Type still gets through.
	if !resp.IsJSON() && !json.Valid(resp.Body) {
		return nil, &Error{Kind: KindValidation, Op: callLabel(call), Err: fmt.Errorf("response is %q, not JSON: use InvokeResponse", resp.ContentType)}
	}
	return json.RawMessage(resp.Body), err
}

// InvokeResponse does what Invoke does and returns the response as the server
// sent it: the body bytes with their content type, JSON or not.
//
// The request follows the spec: a Params key that is not a path placeholder
// or a declared query parameter of the operation is rejected, a query
// parameter with an array schema takes a comma-separated value and is sent
// as repeated keys, the body is sent with the request media type the
// operation declares (JSON when declared; a string for text media types; a
// JSON object encoded as a form for application/x-www-form-urlencoded), and
// the Accept header lists the response media types the operation declares.
//
// A JSON response is checked against the JSON schema the operation declares
// for the response status. On a mismatch InvokeResponse returns the response
// together with a validation error (ErrValidation), so the caller can
// still read what the server sent.
func (c *Client) InvokeResponse(ctx context.Context, call Call) (Response, error) {
	spec, runtime := c.snapshot() // capture the pair once: in-flight calls keep it across Reload
	invalid := func(err error) (Response, error) {
		return Response{}, &Error{Kind: KindValidation, Op: callLabel(call), Err: err}
	}
	op, path, err := resolveCall(spec, call)
	if err != nil {
		return invalid(err)
	}
	operation, contentType, body, err := prepareCall(spec, op, call)
	if err != nil {
		return invalid(err)
	}

	fullURL := runtime.BaseURL() + path
	if query := callQuery(op, call); len(query) > 0 {
		fullURL += "?" + query.Encode()
	}

	req, err := http.NewRequestWithContext(ctx, string(op.verb), fullURL, bodyReader(body))
	if err != nil {
		return Response{}, &Error{Kind: KindNetwork, Op: callLabel(call), Err: err}
	}
	req.Header.Set("Accept", acceptHeader(operation))
	if body != nil {
		req.Header.Set("Content-Type", contentType)
	}
	if err := runtime.Authorize(ctx, req); err != nil {
		return Response{}, classifyError(err, 0, callLabel(call))
	}

	resp, err := runtime.do(req)
	if err != nil {
		return Response{}, &Error{Kind: KindNetwork, Op: callLabel(call), Err: err}
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return Response{}, classifyError(runtime.readErrorBody(resp), 0, callLabel(call))
	}
	raw, err := readResponseBody(resp, callLabel(call))
	if err != nil {
		return Response{}, err
	}

	out := Response{Status: resp.StatusCode, ContentType: resp.Header.Get("Content-Type"), Body: raw}
	if !out.IsJSON() || len(bytes.TrimSpace(raw)) == 0 {
		return out, nil
	}
	// A body labelled JSON must be JSON, whether or not the spec declares a schema.
	var decoded interface{}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return out, &Error{Kind: KindServer, Op: callLabel(call), Err: fmt.Errorf("response is not valid JSON: %w", err)}
	}
	if schema := jsonResponseSchema(operation, resp.StatusCode); schema != nil {
		if err := validateResponseSchema(op.path, string(op.verb), schema, decoded); err != nil {
			return out, &Error{Kind: KindValidation, Op: callLabel(call), Err: err}
		}
	}
	return out, nil
}

// prepareCall checks the call against the resolved operation and encodes its
// body, without sending anything. Invoke and ValidateCall share it, so the
// offline check rejects every call that Invoke rejects before dispatch. It
// returns the operation, the request media type and the encoded body.
func prepareCall(spec *Spec, op resolvedOp, call Call) (*v3.Operation, string, []byte, error) {
	operation, _, err := spec.Operation(op.path, string(op.verb))
	if err != nil {
		return nil, "", nil, err
	}
	contentType, media, err := requestMedia(operation, op, call)
	if err != nil {
		return nil, "", nil, err
	}
	payload, err := decodeBody(op, call.Body)
	if err != nil {
		return nil, "", nil, err
	}
	if err := validateInvoke(spec, op, contentType, media, call, payload); err != nil {
		return nil, "", nil, err
	}
	body, err := encodeBody(op, contentType, call.Body, payload)
	if err != nil {
		return nil, "", nil, err
	}
	return operation, contentType, body, nil
}

// isJSONMedia reports whether a media type (parameters allowed) is JSON.
func isJSONMedia(contentType string) bool {
	mediaType, _, _ := strings.Cut(contentType, ";")
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	return strings.HasSuffix(mediaType, "/json") || strings.HasSuffix(mediaType, "+json")
}

// preferredMedia picks the media type to use from a content map of the spec:
// a JSON one when the spec declares one, the first declared one if not.
func preferredMedia(content *orderedmap.Map[string, *v3.MediaType]) (string, *v3.MediaType) {
	if content == nil {
		return "", nil
	}
	for pair := content.First(); pair != nil; pair = pair.Next() {
		if isJSONMedia(pair.Key()) {
			return pair.Key(), pair.Value()
		}
	}
	if first := content.First(); first != nil {
		return first.Key(), first.Value()
	}
	return "", nil
}

// requestMedia returns the request media type of the call: the one that
// call.ContentType names, which the operation must declare, or else the
// preferred one.
func requestMedia(operation *v3.Operation, op resolvedOp, call Call) (string, *v3.MediaType, error) {
	var content *orderedmap.Map[string, *v3.MediaType]
	if operation.RequestBody != nil {
		content = operation.RequestBody.Content
	}
	if call.ContentType == "" {
		contentType, media := preferredMedia(content)
		return contentType, media, nil
	}
	var declared []string
	if content != nil {
		for pair := content.First(); pair != nil; pair = pair.Next() {
			if strings.EqualFold(pair.Key(), call.ContentType) {
				return pair.Key(), pair.Value(), nil
			}
			declared = append(declared, pair.Key())
		}
	}
	return "", nil, fmt.Errorf("%s %s does not declare request content type %q (declared: %s)", op.verb, op.path, call.ContentType, strings.Join(declared, ", "))
}

// acceptHeader lists the response media types the operation declares. JSON
// is the only one sent when the operation declares it.
func acceptHeader(operation *v3.Operation) string {
	var declared []string
	if operation.Responses != nil && operation.Responses.Codes != nil {
		for response := operation.Responses.Codes.First(); response != nil; response = response.Next() {
			if response.Value() == nil || response.Value().Content == nil {
				continue
			}
			for media := response.Value().Content.First(); media != nil; media = media.Next() {
				if isJSONMedia(media.Key()) {
					return media.Key()
				}
				if !slices.Contains(declared, media.Key()) {
					declared = append(declared, media.Key())
				}
			}
		}
	}
	if len(declared) == 0 {
		return "*/*"
	}
	return strings.Join(declared, ", ")
}

// An exact status takes precedence over its class and the default response.
func jsonResponseSchema(operation *v3.Operation, status int) *base.SchemaProxy {
	responses := operation.Responses
	if responses == nil {
		return nil
	}
	response := responses.Default
	if responses.Codes != nil {
		if exact := responses.Codes.GetOrZero(strconv.Itoa(status)); exact != nil {
			response = exact
		} else if group := responses.Codes.GetOrZero(strconv.Itoa(status/100) + "XX"); group != nil {
			response = group
		}
	}
	if response == nil {
		return nil
	}
	contentType, media := preferredMedia(response.Content)
	if media == nil || !isJSONMedia(contentType) {
		return nil
	}
	return media.Schema
}

// schemaHasType reports whether the schema declares one of the types.
func schemaHasType(proxy *base.SchemaProxy, types ...string) bool {
	if proxy == nil {
		return false
	}
	schema, err := proxy.BuildSchema()
	if err != nil {
		return false
	}
	return slices.ContainsFunc(types, func(t string) bool { return slices.Contains(schema.Type, t) })
}

// validateInvoke checks the call against the operation before the request:
// path placeholders, declared parameters and their schemas, and the body
// against the schema of the request media type in use.
func validateInvoke(spec *Spec, op resolvedOp, contentType string, media *v3.MediaType, call Call, payload interface{}) error {
	values := callValues(spec, call)
	placeholders := pathPlaceholderNames(op.path)
	for _, name := range placeholders {
		if value, ok := values[name]; !ok || value == "" {
			return fmt.Errorf("missing required path parameter %s", name)
		}
	}

	contract := op.contract
	contract.RequestBodySchema = nil
	if media != nil {
		contract.RequestBodySchema = media.Schema
	}
	// A text body (YAML, XML) is sent as it is and not decoded: the schema of
	// its media type applies only when that schema is a string.
	if _, text := payload.(string); text && !isJSONMedia(contentType) && !schemaHasType(contract.RequestBodySchema, "string") {
		contract.RequestBodySchema = nil
	}
	contract.Parameters = slices.Clone(op.contract.Parameters)
	declaredQuery := make(map[string]bool)
	for i, parameter := range contract.Parameters {
		switch {
		case parameter.In == "path" && schemaHasType(parameter.Schema, "object", "array"):
			// A path value is always one string; such a schema cannot apply to it.
			contract.Parameters[i].Schema = nil
		case parameter.In == "query":
			declaredQuery[parameter.Name] = true
			if !schemaHasType(parameter.Schema, "array") {
				continue
			}
			contract.Parameters[i].Schema = nil // validated here as a list, not as one string
			value, supplied := call.Params[parameter.Name]
			if !supplied {
				continue
			}
			var itemSchema *base.SchemaProxy
			if schema, err := parameter.Schema.BuildSchema(); err == nil && schema.Items != nil && schema.Items.IsA() {
				itemSchema = schema.Items.A
			}
			var items []interface{}
			for _, item := range strings.Split(value, ",") {
				items = append(items, coerceParameterValue(item, itemSchema))
			}
			if err := validateSchemaProxy(parameter.Schema, items, "query parameter "+parameter.Name); err != nil {
				return err
			}
		}
	}
	for key := range call.Params {
		if !slices.Contains(placeholders, key) && !declaredQuery[key] {
			return fmt.Errorf("%s %s does not declare parameter %q", op.verb, op.path, key)
		}
	}

	// validateOperationInput reads a nil body as omitted. A body that decodes
	// to JSON null was supplied, so the schema decides whether null is allowed.
	// and meets a required request body.
	if call.Body != nil && payload == nil {
		if contract.RequestBodySchema != nil {
			if err := validateSchemaProxy(contract.RequestBodySchema, nil, op.path+" request body"); err != nil {
				return err
			}
		}
		contract.RequestBodyRequired = false
	}

	return validateOperationInput(contract, RequestValidation{
		PathParams:  values,
		QueryParams: callQueryParams(op.path, call),
		Body:        payload,
	})
}

// callQuery builds the query string values of the call. A parameter with an
// array schema takes a comma-separated value and becomes repeated keys.
func callQuery(op resolvedOp, call Call) url.Values {
	query := url.Values{}
	for key, value := range callQueryParams(op.path, call) {
		query[key] = []string{value}
	}
	for _, parameter := range op.contract.Parameters {
		if value, ok := query[parameter.Name]; ok && parameter.In == "query" && schemaHasType(parameter.Schema, "array") {
			query[parameter.Name] = strings.Split(value[0], ",")
		}
	}
	return query
}

// resolveCall finds the operation by ID or Resource+Verb and instantiates the
// path placeholders from Params (+Realm). Op mode requires exactly one
// operation to carry the operationId; Resource+Verb mode considers only
// operations whose every placeholder is fillable from Params+Realm and picks
// the most specific (most placeholders), shortest path on ties. It resolves
// against the spec captured by the caller's snapshot, never the live client
// field.
func resolveCall(spec *Spec, call Call) (resolvedOp, string, error) {
	if spec == nil {
		return resolvedOp{}, "", fmt.Errorf("client is not initialized")
	}

	modes := 0
	for _, mode := range []string{call.Op, call.Path, call.Resource} {
		if mode != "" {
			modes++
		}
	}
	switch {
	case modes > 1:
		return resolvedOp{}, "", fmt.Errorf("call must set only one of Op, Path+Verb or Resource+Verb, not both")
	case call.Op != "":
		return resolveCallByOp(spec, call)
	case call.Path != "":
		return resolveCallByPath(spec, call)
	case call.Resource != "":
		return resolveCallByResourceAndVerb(spec, call)
	default:
		return resolvedOp{}, "", fmt.Errorf("call requires Op, Path+Verb or Resource+Verb")
	}
}

// resolveCallByPath takes the operation at the exact path template and verb.
func resolveCallByPath(spec *Spec, call Call) (resolvedOp, string, error) {
	if call.Verb == "" {
		return resolvedOp{}, "", fmt.Errorf("path %q requires a Verb", call.Path)
	}
	contract, err := spec.OperationContract(call.Path, string(call.Verb))
	if err != nil {
		return resolvedOp{}, "", err
	}
	op := resolvedOp{verb: Verb(contract.Method), path: call.Path, contract: contract}
	path, err := instantiatePath(call.Path, callValues(spec, call))
	if err != nil {
		return resolvedOp{}, "", err
	}
	return op, path, nil
}

func resolveCallByOp(spec *Spec, call Call) (resolvedOp, string, error) {
	type opMatch struct {
		path   string
		method string
	}
	var matches []opMatch
	spec.ForEachOperation(func(path, method string, operation *v3.Operation, item *v3.PathItem) {
		if operation != nil && operation.OperationId == call.Op {
			matches = append(matches, opMatch{path: path, method: strings.ToUpper(method)})
		}
	})
	if len(matches) == 0 {
		return resolvedOp{}, "", fmt.Errorf("unknown operation %q", call.Op)
	}
	distinct := make(map[string]struct{}, len(matches))
	for _, match := range matches {
		distinct[match.method+" "+match.path] = struct{}{}
	}
	if len(distinct) > 1 {
		return resolvedOp{}, "", fmt.Errorf("operationId %q is ambiguous: %d operations carry it", call.Op, len(distinct))
	}

	match := matches[0]
	contract, err := spec.OperationContract(match.path, match.method)
	if err != nil {
		return resolvedOp{}, "", err
	}
	op := resolvedOp{verb: Verb(match.method), path: match.path, contract: contract}
	path, err := instantiatePath(match.path, callValues(spec, call))
	if err != nil {
		return resolvedOp{}, "", err
	}
	return op, path, nil
}

func resolveCallByResourceAndVerb(spec *Spec, call Call) (resolvedOp, string, error) {
	if call.Verb == "" {
		return resolvedOp{}, "", fmt.Errorf("resource %q requires a Verb", call.Resource)
	}
	resource := strings.ToLower(strings.TrimSpace(call.Resource))
	values := callValues(spec, call)

	type candidate struct {
		path         string
		method       string
		placeholders int
	}
	var candidates []candidate
	spec.ForEachOperation(func(path, method string, operation *v3.Operation, item *v3.PathItem) {
		if !strings.EqualFold(method, string(call.Verb)) {
			return
		}
		if operationResource(path) != resource {
			return
		}
		placeholders := pathPlaceholderNames(path)
		for _, name := range placeholders {
			if _, ok := values[name]; !ok {
				return // not fillable from Params+Realm
			}
		}
		candidates = append(candidates, candidate{path: path, method: strings.ToUpper(method), placeholders: len(placeholders)})
	})
	if len(candidates) == 0 {
		return resolvedOp{}, "", fmt.Errorf("no %s operation on resource %q has all path placeholders fillable from the given params", strings.ToUpper(string(call.Verb)), call.Resource)
	}
	// Most specific (most placeholders) wins; ties break to the shortest
	// path, then lexicographically, so the choice is deterministic.
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].placeholders != candidates[j].placeholders {
			return candidates[i].placeholders > candidates[j].placeholders
		}
		if len(candidates[i].path) != len(candidates[j].path) {
			return len(candidates[i].path) < len(candidates[j].path)
		}
		return candidates[i].path < candidates[j].path
	})
	picked := candidates[0]

	contract, err := spec.OperationContract(picked.path, picked.method)
	if err != nil {
		return resolvedOp{}, "", err
	}
	op := resolvedOp{verb: Verb(picked.method), path: picked.path, contract: contract}
	path, err := instantiatePath(picked.path, values)
	if err != nil {
		return resolvedOp{}, "", err
	}
	return op, path, nil
}

// callValues merges the call's parameters with the Realm convenience: Realm
// fills the realm placeholder, under the name the spec gives it, only when
// the params do not already carry it.
func callValues(spec *Spec, call Call) map[string]string {
	values := make(map[string]string, len(call.Params)+1)
	maps.Copy(values, call.Params)
	if call.Realm != "" {
		name := spec.RealmParam()
		if _, exists := values[name]; !exists {
			values[name] = call.Realm
		}
	}
	return values
}

// callQueryParams returns the params that are not path placeholders of the
// template; Invoke sends them as the query string.
func callQueryParams(template string, call Call) map[string]string {
	placeholders := pathPlaceholderNames(template)
	query := make(map[string]string, len(call.Params))
	for key, value := range call.Params {
		if isPathPlaceholder(placeholders, key) {
			continue
		}
		query[key] = value
	}
	if len(query) == 0 {
		return nil
	}
	return query
}

func isPathPlaceholder(placeholders []string, name string) bool {
	for _, placeholder := range placeholders {
		if placeholder == name {
			return true
		}
	}
	return false
}

// callLabel names the call in errors: "invoke getUser" or "invoke GET users".
func callLabel(call Call) string {
	switch {
	case call.Op != "":
		return "invoke " + call.Op
	case call.Path != "":
		return "invoke " + strings.ToUpper(string(call.Verb)) + " " + call.Path
	case call.Resource != "":
		return "invoke " + strings.ToUpper(string(call.Verb)) + " " + call.Resource
	default:
		return "invoke"
	}
}

// decodeBody returns the JSON value a json.RawMessage body carries, so that
// validation and the encodings that are not JSON see the value and not the
// bytes (cmd/invoke.go and the MCP server hand RawMessage bodies in). All
// other bodies are returned as they are.
func decodeBody(op resolvedOp, body interface{}) (interface{}, error) {
	raw, ok := body.(json.RawMessage)
	if !ok {
		return body, nil
	}
	var decoded interface{}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, fmt.Errorf("%s request body: invalid JSON: %w", op.path, err)
	}
	return decoded, nil
}

// encodeBody serializes the body for the request media type the operation
// declares, refusing a body when the operation declares none (it would be
// silently dropped). payload is body after decodeBody.
func encodeBody(op resolvedOp, contentType string, body, payload interface{}) ([]byte, error) {
	if body == nil {
		return nil, nil
	}
	switch {
	case contentType == "":
		return nil, fmt.Errorf("%s %s does not accept a request body", op.verb, op.path)
	case isJSONMedia(contentType):
		return json.Marshal(body)
	case contentType == "application/x-www-form-urlencoded":
		fields, ok := normalizeObject(payload)
		if !ok {
			return nil, fmt.Errorf("%s %s takes a form: the body must be a JSON object", op.verb, op.path)
		}
		form := url.Values{}
		for key, value := range fields {
			form.Set(key, fmt.Sprint(value))
		}
		return []byte(form.Encode()), nil
	default:
		text, ok := payload.(string)
		if !ok {
			return nil, fmt.Errorf("%s %s takes %s: the body must be a string", op.verb, op.path, contentType)
		}
		return []byte(text), nil
	}
}

// bodyReader wraps the marshaled body for the request: no bytes means an
// explicit empty body rather than a nil one.
func bodyReader(b []byte) io.Reader {
	if len(b) == 0 {
		return http.NoBody
	}
	return bytes.NewReader(b)
}
