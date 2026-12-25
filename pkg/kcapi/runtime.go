// runtime.go drives Keycloak through the supplied OpenAPI spec: it resolves
// resource operations from the spec, injects auth, and validates requests and
// responses against the spec. It is the HTTP transport layer of the kcapi
// library.
package kcapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/thedataflows/keycloak-cli/v2/pkg/auth"
	"golang.org/x/oauth2"
)

type RuntimeConfig struct {
	BaseURL  string
	SpecPath string
	Timeout  time.Duration
	// Spec optionally supplies a pre-loaded spec, overriding SpecPath. Side-car
	// overrides (relationship/field/built-in YAML files) are only loaded from
	// SpecPath, so they are skipped when a pre-built spec is injected.
	Spec *Spec
	// HTTP optionally overrides the HTTP client used for Keycloak requests.
	HTTP *http.Client
}

type TokenProvider interface {
	AccessToken(ctx context.Context, baseURL, accessToken, refreshToken string) (string, error)
}

type requestEditor func(ctx context.Context, req *http.Request) error

type RuntimeClient struct {
	baseURL    string
	httpClient *http.Client
	authEditor requestEditor
	spec       *Spec
}

// Each Do starts its own timeout. Keep a shorter client timeout and never
// change a client supplied by the caller.
func withRequestTimeout(client *http.Client, timeout time.Duration) *http.Client {
	if client == nil {
		return &http.Client{Timeout: timeout}
	}
	if timeout <= 0 || (client.Timeout > 0 && client.Timeout <= timeout) {
		return client
	}
	bounded := *client
	bounded.Timeout = timeout
	return &bounded
}

func NewRuntimeClient(config RuntimeConfig, tokens TokenProvider) (*RuntimeClient, error) {
	baseURL := strings.TrimSpace(config.BaseURL)
	if baseURL == "" {
		return nil, fmt.Errorf("base URL is required")
	}

	spec := config.Spec
	if spec == nil {
		var err error
		spec, err = NewSpec(config.SpecPath)
		if err != nil {
			return nil, fmt.Errorf("load spec: %w", err)
		}
	}

	httpClient := withRequestTimeout(config.HTTP, config.Timeout)

	client := &RuntimeClient{
		baseURL:    strings.TrimSuffix(baseURL, "/"),
		httpClient: httpClient,
		spec:       spec,
	}

	client.authEditor = func(ctx context.Context, req *http.Request) error {
		// A client timeout gives refresh and password fallback separate budgets.
		tokenClient, _ := ctx.Value(oauth2.HTTPClient).(*http.Client)
		if tokenClient == nil {
			tokenClient = httpClient
		} else {
			tokenClient = withRequestTimeout(tokenClient, config.Timeout)
		}
		ctx = context.WithValue(ctx, oauth2.HTTPClient, tokenClient)
		accessToken, err := tokens.AccessToken(ctx, baseURL, os.Getenv(auth.AccessTokenEnvVar), os.Getenv(auth.RefreshTokenEnvVar))
		if err != nil {
			return fmt.Errorf("get access token: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+accessToken)
		return nil
	}

	return client, nil
}

func (r *RuntimeClient) Spec() *Spec {
	if r == nil {
		return nil
	}
	return r.spec
}

// declaredQueryParams drops parameters the operation does not declare as
// query parameters. The manifest fetchers emit briefRepresentation=false and
// friends for every collection; operations that don't declare a parameter
// would otherwise receive noise the server can only ignore.
func declaredQueryParams(contract OperationContract, params map[string]string) map[string]string {
	if len(params) == 0 {
		return nil
	}
	declared := make(map[string]struct{}, len(contract.Parameters))
	for _, p := range contract.Parameters {
		if p.In == "query" {
			declared[p.Name] = struct{}{}
		}
	}
	kept := make(map[string]string, len(params))
	for k, v := range params {
		if _, ok := declared[k]; ok {
			kept[k] = v
		}
	}
	if len(kept) == 0 {
		return nil
	}
	return kept
}

func (r *RuntimeClient) FetchResources(ctx context.Context, resourceType string, scope map[string]string, params ...map[string]string) ([]Resource, error) {
	contract, err := r.spec.Resolver().ResolveResourceOperation(resourceType, "", http.MethodGet, OperationCollection)
	if err != nil {
		return nil, err
	}

	queryParams := declaredQueryParams(contract, mergeQueryParams(params...))
	requestPath, err := r.buildPathWithOperation(contract.Path, scope)
	if err != nil {
		return nil, err
	}
	if err := r.spec.ValidateOperationRequest(contract.Path, http.MethodGet, RequestValidation{
		PathParams:  scope,
		QueryParams: queryParams,
	}); err != nil {
		return nil, err
	}

	rawResources, err := r.fetchCollection(ctx, contract, requestPath, queryParams)
	if err != nil {
		return nil, err
	}

	resources := make([]Resource, len(rawResources))
	keyed := r.spec.Resolver().keyedItem(resourceType, contract) != ""
	for i, raw := range rawResources {
		if keyed {
			key, _ := raw["value"].(string)
			if key == "" {
				return nil, fmt.Errorf("%s: expected a non-empty key", contract.Path)
			}
			item, found, err := r.FetchResource(ctx, Resource{Type: resourceType, Realm: scope[r.spec.RealmParam()], Key: key})
			if err != nil {
				return nil, err
			}
			if !found {
				return nil, fmt.Errorf("%s: missing item %q", contract.Path, key)
			}
			resources[i] = item
			continue
		}
		resources[i] = Resource{
			Type:  resourceType,
			Realm: extractRealm(raw, r.spec.rootNameField(), scope[r.spec.RealmParam()]),
			Data:  raw,
		}
	}

	return resources, nil
}

// FetchResourcesWithParent fetches a resource collection scoped by the resource's
// parent type, so nested resources resolve to the correct endpoint.
func (r *RuntimeClient) FetchResourcesWithParent(ctx context.Context, resource Resource, params ...map[string]string) ([]Resource, error) {
	contract, err := r.spec.Resolver().routeOperation(resource, http.MethodGet, OperationCollection)
	if err != nil {
		return nil, err
	}

	paramsMap, err := r.spec.Resolver().PathParams(resource, contract)
	if err != nil {
		return nil, err
	}

	queryParams := declaredQueryParams(contract, mergeQueryParams(params...))
	requestPath, err := r.buildPathWithOperation(contract.Path, paramsMap)
	if err != nil {
		return nil, err
	}
	if err := r.spec.ValidateOperationRequest(contract.Path, http.MethodGet, RequestValidation{
		PathParams:  paramsMap,
		QueryParams: queryParams,
	}); err != nil {
		return nil, err
	}

	rawResources, err := r.fetchCollection(ctx, contract, requestPath, queryParams)
	if err != nil {
		return nil, err
	}

	resources := make([]Resource, len(rawResources))
	var parentFields []string
	if resource.Collection != "" {
		parentFields = r.spec.Resolver().ParentReferenceFieldNames(resource.Type, contract)
	}
	for i, raw := range rawResources {
		for _, field := range parentFields {
			if value, ok := resource.Data[field]; ok {
				raw[field] = value
			}
		}
		resources[i] = Resource{
			Type:       resource.Type,
			Collection: resource.Collection,
			Realm:      extractRealm(raw, r.spec.rootNameField(), paramsMap[r.spec.RealmParam()]),
			Data:       raw,
		}
	}

	return resources, nil
}

// fetchCollection GETs the items of a collection operation. When the caller
// set neither first nor max and the operation declares both, it requests
// first/max pages of DefaultPageSize until a short page and returns all
// items. A full page that starts with the same item as the page before it is
// an error: the server ignores first and the walk would not end. In all other cases it sends one request with queryParams as given.
func (r *RuntimeClient) fetchCollection(ctx context.Context, contract OperationContract, requestPath string, queryParams map[string]string) ([]map[string]interface{}, error) {
	offsetParam, sizeParam := r.spec.QueryParamName(QueryParamPageOffset), r.spec.QueryParamName(QueryParamPageSize)
	_, hasFirst := queryParams[offsetParam]
	_, hasMax := queryParams[sizeParam]
	paged := !hasFirst && !hasMax && declaresPaging(contract, offsetParam, sizeParam)

	var all []map[string]interface{}
	var prevFirst map[string]interface{}
	for first := 0; ; first += DefaultPageSize {
		values := url.Values{}
		for key, value := range queryParams {
			values.Add(key, value)
		}
		if paged {
			values.Set(offsetParam, strconv.Itoa(first))
			values.Set(sizeParam, strconv.Itoa(DefaultPageSize))
		}
		fullPath := r.baseURL + requestPath
		if len(values) > 0 {
			fullPath += "?" + values.Encode()
		}

		page, err := r.fetchCollectionPage(ctx, contract.Path, fullPath)
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		if !paged || len(page) < DefaultPageSize {
			return all, nil
		}
		if prevFirst != nil && reflect.DeepEqual(page[0], prevFirst) {
			return nil, fmt.Errorf("%s: server returned the same page two times; it ignores the first parameter", requestPath)
		}
		prevFirst = page[0]
	}
}

// fetchCollectionPage sends one collection GET and validates the response
// against the operation at contractPath.
func (r *RuntimeClient) fetchCollectionPage(ctx context.Context, contractPath, fullPath string) ([]map[string]interface{}, error) {
	log.Logger.Debug().Str("pkg", "admin").Str("url", fullPath).Str("method", http.MethodGet).Msg("Fetching resources")
	req, err := r.newAuthRequest(ctx, http.MethodGet, fullPath, nil)
	if err != nil {
		return nil, err
	}

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, r.readErrorBody(resp)
	}

	return r.decodeCollection(resp, contractPath)
}

// decodeCollection reads the JSON answer of a collection GET, validates it
// against the operation at contractPath, and returns it as a list of objects.
// The spec also has collection paths that return one object (for example a
// configuration) or a list of scalars: one object becomes a list with that
// object, and a scalar becomes {"value": scalar}. An answer with no body
// (204 No Content) is an empty result.
func (r *RuntimeClient) decodeCollection(resp *http.Response, contractPath string) ([]map[string]interface{}, error) {
	body, err := readResponseBody(resp, contractPath)
	if err != nil {
		return nil, err
	}
	if len(bytes.Trim(body, " \t\r\n")) == 0 {
		return nil, nil
	}
	var payload interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, &Error{Kind: KindServer, Op: contractPath, Status: resp.StatusCode, Err: fmt.Errorf("decode collection response: %w", err)}
	}
	if payload == nil {
		return nil, &Error{Kind: KindServer, Op: contractPath, Status: resp.StatusCode, Err: errors.New("unexpected null collection response")}
	}
	items, isList := payload.([]interface{})
	if err := r.spec.ValidateOperationResponse(contractPath, http.MethodGet, payload); err != nil {
		failure := &Error{Kind: KindValidation, Op: contractPath, Status: resp.StatusCode, Err: err}
		// The spec declares one object for some list operations (the workflow
		// list), and the server answers with a list of such objects. A list is
		// accepted when each item agrees with the declared schema.
		if !isList {
			return nil, failure
		}
		for _, item := range items {
			if r.spec.ValidateOperationResponse(contractPath, http.MethodGet, item) != nil {
				return nil, failure
			}
		}
	}
	if !isList {
		items = []interface{}{payload}
	}
	resources := make([]map[string]interface{}, 0, len(items))
	for _, item := range items {
		object, isObject := item.(map[string]interface{})
		if !isObject {
			object = map[string]interface{}{"value": item}
		}
		resources = append(resources, object)
	}
	return resources, nil
}

// FetchPathCollection GETs the collection at a spec path. It pages as
// fetchCollection does: with first and max when the operation declares both
// and params has neither.
func (r *RuntimeClient) FetchPathCollection(ctx context.Context, path string, scope map[string]string, params ...map[string]string) ([]map[string]interface{}, error) {
	queryParams := mergeQueryParams(params...)
	// Gate only when the spec knows the path; an unknown path keeps its
	// parameters, since nothing is known about what it accepts.
	contract, err := r.spec.OperationContract(path, http.MethodGet)
	if err == nil {
		queryParams = declaredQueryParams(contract, queryParams)
	}
	contract.Path = path
	resolvedPath, err := r.buildPathWithOperation(path, scope)
	if err != nil {
		return nil, err
	}
	if err := r.spec.ValidateOperationRequest(path, http.MethodGet, RequestValidation{
		PathParams:  scope,
		QueryParams: queryParams,
	}); err != nil {
		return nil, err
	}

	return r.fetchCollection(ctx, contract, resolvedPath, queryParams)
}

// FetchResource resolves a single GET operation for the resource, substitutes
// the resource's identifier into the path, and returns the fetched resource.
// The second return value is false when the server responds with 404.
func (r *RuntimeClient) FetchResource(ctx context.Context, resource Resource) (Resource, bool, error) {
	contract, err := r.resolveResourceContract(resource, http.MethodGet)
	if err != nil {
		return Resource{}, false, err
	}

	params, err := r.spec.Resolver().PathParams(resource, contract)
	if err != nil {
		return Resource{}, false, err
	}

	requestPath, err := r.buildPathWithOperation(contract.Path, params)
	if err != nil {
		return Resource{}, false, err
	}
	if err := r.spec.ValidateOperationRequest(contract.Path, http.MethodGet, RequestValidation{PathParams: params}); err != nil {
		return Resource{}, false, err
	}

	fullPath := r.baseURL + requestPath
	log.Logger.Debug().Str("pkg", "admin").Str("url", fullPath).Str("method", http.MethodGet).Msg("Fetching resource")
	req, err := r.newAuthRequest(ctx, http.MethodGet, fullPath, nil)
	if err != nil {
		return Resource{}, false, err
	}

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return Resource{}, false, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return Resource{}, false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return Resource{}, false, r.readErrorBody(resp)
	}

	body, err := readResponseBody(resp, contract.Path)
	if err != nil {
		return Resource{}, false, err
	}
	var raw map[string]interface{}
	if err := json.Unmarshal(body, &raw); err != nil {
		return Resource{}, false, &Error{Kind: KindServer, Op: contract.Path, Status: resp.StatusCode, Err: fmt.Errorf("decode resource response: %w", err)}
	}
	if raw == nil {
		return Resource{}, false, &Error{Kind: KindServer, Op: contract.Path, Status: resp.StatusCode, Err: errors.New("unexpected null resource response")}
	}
	if err := r.spec.ValidateOperationResponse(contract.Path, http.MethodGet, raw); err != nil {
		return Resource{}, false, &Error{Kind: KindValidation, Op: contract.Path, Status: resp.StatusCode, Err: err}
	}

	realm := params[r.spec.RealmParam()]
	if resource.Key == "" {
		realm = extractRealm(raw, r.spec.rootNameField(), realm)
	}
	return Resource{
		Type:  resource.Type,
		Key:   resource.Key,
		Realm: realm,
		Data:  raw,
	}, true, nil
}

// A redirect can turn a PUT into a GET. Keep the original status for writes
// without changing the configured client or its redirect policy for reads.
func (r *RuntimeClient) do(req *http.Request) (*http.Response, error) {
	if req.Method == http.MethodGet || req.Method == http.MethodHead {
		return r.httpClient.Do(req)
	}
	client := *r.httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client.Do(req)
}

func (r *RuntimeClient) CreateResource(ctx context.Context, resource Resource) (int, string, error) {
	contract, err := r.resolveResourceContract(resource, http.MethodPost)
	if err != nil {
		return 0, "", err
	}

	params, err := r.spec.Resolver().PathParams(resource, contract)
	if err != nil {
		return 0, "", err
	}

	requestPath, err := r.buildPathWithOperation(contract.Path, params)
	if err != nil {
		return 0, "", err
	}
	payload, err := r.spec.Resolver().requestBody(resource, contract)
	if err != nil {
		return 0, "", err
	}
	if err := r.spec.ValidateOperationRequest(contract.Path, http.MethodPost, RequestValidation{PathParams: params, Body: payload}); err != nil {
		return 0, "", err
	}

	fullURL := r.baseURL + requestPath
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, "", err
	}
	req, err := r.newAuthRequest(ctx, http.MethodPost, fullURL, bytes.NewReader(body))
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := r.do(req)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices {
		return resp.StatusCode, extractCreatedID(resp), nil
	}
	return resp.StatusCode, "", r.readErrorBody(resp)
}

func extractCreatedID(resp *http.Response) string {
	var respBody map[string]interface{}
	if decodeErr := json.NewDecoder(resp.Body).Decode(&respBody); decodeErr == nil {
		if id, ok := respBody["id"].(string); ok && id != "" {
			return id
		}
	}
	if loc := resp.Header.Get("Location"); loc != "" {
		parts := strings.Split(strings.TrimRight(loc, "/"), "/")
		if len(parts) > 0 {
			return parts[len(parts)-1]
		}
	}
	return ""
}

func (r *RuntimeClient) UpdateResource(ctx context.Context, resource Resource) (int, error) {
	return r.resourceOperation(ctx, resource, http.MethodPut)
}

func (r *RuntimeClient) DeleteResource(ctx context.Context, resource Resource) (int, error) {
	contract, err := r.resolveResourceContract(resource, http.MethodDelete)
	if err != nil {
		return 0, err
	}

	params, err := r.spec.Resolver().PathParams(resource, contract)
	if err != nil {
		return 0, err
	}

	requestPath, err := r.buildPathWithOperation(contract.Path, params)
	if err != nil {
		return 0, err
	}
	if err := r.spec.ValidateOperationRequest(contract.Path, http.MethodDelete, RequestValidation{PathParams: params}); err != nil {
		return 0, err
	}

	fullURL := r.baseURL + requestPath
	req, err := r.newAuthRequest(ctx, http.MethodDelete, fullURL, nil)
	if err != nil {
		return 0, err
	}

	resp, err := r.do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices {
		return resp.StatusCode, nil
	}
	return resp.StatusCode, r.readErrorBody(resp)
}

func (r *RuntimeClient) ExecuteRelationship(ctx context.Context, rel RelationshipOperation) (int, error) {
	if r.spec == nil {
		return 0, fmt.Errorf("spec not initialized")
	}

	method := strings.ToUpper(strings.TrimSpace(rel.Method))
	if method == "" {
		return 0, fmt.Errorf("relationship method is required")
	}
	templatePath := strings.TrimSpace(rel.Template)
	if templatePath == "" {
		return 0, fmt.Errorf("relationship template is required")
	}
	prefix := r.spec.RealmCollectionPath() + "/"
	if _, _, err := r.spec.Operation(prefix+templatePath, method); err != nil {
		return 0, err
	}

	actualPath := strings.TrimSpace(rel.Path)
	if actualPath == "" {
		return 0, fmt.Errorf("relationship path is required")
	}

	var body io.Reader
	var requestBody interface{}
	if len(rel.Data) > 0 {
		body = bytes.NewReader(rel.Data)
		if err := json.Unmarshal(rel.Data, &requestBody); err != nil {
			return 0, err
		}
	}
	if err := r.spec.ValidateOperationRequest(prefix+templatePath, method, RequestValidation{
		PathParams: rel.PathParams,
		Body:       requestBody,
	}); err != nil {
		return 0, err
	}

	fullURL := r.baseURL + prefix + actualPath
	req, err := r.newAuthRequest(ctx, method, fullURL, body)
	if err != nil {
		return 0, err
	}
	if len(rel.Data) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := r.do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices {
		return resp.StatusCode, nil
	}
	return resp.StatusCode, r.readErrorBody(resp)
}

func (r *RuntimeClient) resourceOperation(ctx context.Context, resource Resource, method string) (int, error) {
	contract, err := r.resolveResourceContract(resource, method)
	if err != nil {
		return 0, err
	}

	params, err := r.spec.Resolver().PathParams(resource, contract)
	if err != nil {
		return 0, err
	}

	requestPath, err := r.buildPathWithOperation(contract.Path, params)
	if err != nil {
		return 0, err
	}
	r.sanitizeResourcePayload(&resource, method, contract)
	if err := r.spec.ValidateOperationRequest(contract.Path, method, RequestValidation{PathParams: params, Body: resource.Data}); err != nil {
		return 0, err
	}
	fullURL := r.baseURL + requestPath
	body, err := json.Marshal(resource.Data)
	if err != nil {
		return 0, err
	}

	req, err := r.newAuthRequest(ctx, method, fullURL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := r.do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices {
		return resp.StatusCode, nil
	}
	return resp.StatusCode, r.readErrorBody(resp)
}

// resolveResourceContract resolves the operation contract for a resource and method.
// It handles the realm special case and uses OperationCollection for create
// operations to avoid picking nested single-resource endpoints.
func (r *RuntimeClient) resolveResourceContract(resource Resource, method string) (OperationContract, error) {
	if resource.Key != "" || resource.Collection != "" {
		return r.spec.Resolver().routeOperation(resource, method, OperationAny)
	}
	if resource.Type == r.spec.RootType() {
		switch method {
		case http.MethodGet, http.MethodPut, http.MethodPatch, http.MethodDelete:
			return OperationContract{Path: r.spec.RealmPath(), Method: method}, nil
		default:
			return OperationContract{Path: r.spec.RealmCollectionPath(), Method: method}, nil
		}
	}

	shape := OperationSingle
	if method == http.MethodPost {
		// Creation is always a collection endpoint. Use OperationCollection to avoid
		// picking nested single-resource endpoints (e.g. client scope mappings).
		shape = OperationCollection
	}

	return r.spec.Resolver().ResolveResourceOperation(resource.Type, resource.ParentType, method, shape)
}

func mergeQueryParams(params ...map[string]string) map[string]string {
	merged := make(map[string]string)
	for _, paramSet := range params {
		for key, value := range paramSet {
			merged[key] = value
		}
	}
	if len(merged) == 0 {
		return nil
	}
	return merged
}

func (r *RuntimeClient) buildPathWithOperation(path string, scope map[string]string) (string, error) {
	if strings.Contains(path, r.spec.RealmCollectionPath()) && !strings.Contains(path, "{"+r.spec.RealmParam()+"}") {
		return path, nil
	}

	// Lenient for unfilled placeholders by contract: manifest flows validate
	// the request right after building the path, so those are surfaced there
	// instead of here. The partial result is kept for that error message.
	// An unsafe value is not lenient: no request must be sent with it.
	result, err := instantiatePath(path, scope)
	if errors.Is(err, errUnsafePathValue) {
		return "", err
	}
	return result, nil
}

// pathPlaceholderNames returns the distinct {name} placeholders of a path
// template in order of first appearance.
func pathPlaceholderNames(template string) []string {
	var names []string
	seen := make(map[string]struct{})
	for {
		open := strings.Index(template, "{")
		if open < 0 {
			return names
		}
		rest := template[open+1:]
		close := strings.Index(rest, "}")
		if close < 0 {
			return names
		}
		name := rest[:close]
		template = rest[close+1:]
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
}

// errUnsafePathValue marks a path value that is empty, "." or "..".
var errUnsafePathValue = errors.New("path value is empty, \".\" or \"..\" for placeholder(s)")

// instantiatePath replaces every {name} placeholder of the template with the
// URL-path-escaped value from values. It is the single substitution
// implementation shared by the manifest runtime flows (via
// buildPathWithOperation) and Invoke. A placeholder with no entry in values
// is left in place and reported; the returned string still carries every
// substitution made so far. A value that is empty, "." or ".." is not a safe
// path segment (the request would address a different resource): its
// placeholder is left in place and errUnsafePathValue is reported.
func instantiatePath(template string, values map[string]string) (string, error) {
	var missing, unsafe []string
	result := template
	for _, name := range pathPlaceholderNames(template) {
		value, exists := values[name]
		if !exists {
			missing = append(missing, name)
			continue
		}
		if value == "" || value == "." || value == ".." {
			unsafe = append(unsafe, name)
			continue
		}
		result = strings.ReplaceAll(result, "{"+name+"}", url.PathEscape(value))
	}
	if len(unsafe) > 0 {
		return result, fmt.Errorf("%w: %s", errUnsafePathValue, strings.Join(unsafe, ", "))
	}
	if len(missing) > 0 {
		return result, fmt.Errorf("unfilled path placeholder(s): %s", strings.Join(missing, ", "))
	}
	return result, nil
}

// BaseURL returns the trimmed base URL every request path is joined against.
func (r *RuntimeClient) BaseURL() string {
	return r.baseURL
}

// Authorize stamps the request with the current access token from the
// configured token provider. It is the auth half of newAuthRequest, exposed
// for callers that build requests themselves.
func (r *RuntimeClient) Authorize(ctx context.Context, req *http.Request) error {
	if r == nil || r.authEditor == nil {
		return nil
	}
	return r.authEditor(ctx, req)
}

func (r *RuntimeClient) sanitizeResourcePayload(resource *Resource, method string, contract OperationContract) {
	r.spec.Resolver().sanitizeResourcePayload(resource, method, contract)
}

func (r *Resolver) sanitizeResourcePayload(resource *Resource, method string, contract OperationContract) {
	if resource == nil {
		return
	}
	switch method {
	case http.MethodPost, http.MethodPut:
		// Clone the data map so sanitization does not mutate the caller's
		// copy. Go maps are reference types; without cloning, deleting id or
		// parent-reference fields here would leak back to apply logic that
		// still needs those fields for path resolution and conflict handling.
		if resource.Data != nil {
			resource.Data = maps.Clone(resource.Data)
		}

		// Keycloak rejects a client-provided id in the create body of some
		// types: the registry names them (role omit-on-create), and a type
		// whose schema has no id cannot send one. The idMap is populated from
		// the server response instead. For updates, the id is usually needed
		// in the body so Keycloak can identify the entity (e.g. protocol mappers).
		if method == http.MethodPost {
			for _, field := range r.spec.OmitOnCreateFields(resource.Type) {
				delete(resource.Data, field)
			}
			if source := r.contracts[resource.Type]; source.Schema != nil && !schemaPropertyExists(source.Schema.Schema(), "id") {
				delete(resource.Data, "id")
			}
		}
		// The field with the name of the root in the representation of an
		// other type is not part of the request schema.
		if resource.Type != r.spec.RootType() {
			delete(resource.Data, r.spec.rootNameField())
		}
		// Parent-reference fields are needed to route to the correct nested endpoint
		// but are not part of the child's request schema.
		for _, field := range r.ParentReferenceFieldNames(resource.Type, contract) {
			delete(resource.Data, field)
		}
		// A same-type parent binding (a group nested under a group) is invisible to
		// the single-resource contract above: its {group-id} placeholder is the
		// self id, so the parent field (groupId) is never listed there and would
		// leak into an update body — Keycloak rejects "Unrecognized field groupId".
		// The binding is a property of the nested-create endpoint, so strip the
		// create contract's parent-reference fields on every write when a parent
		// type is set (ISSUE 0005).
		if resource.ParentType != "" {
			if createContract, err := r.ResolveResourceOperation(resource.Type, resource.ParentType, http.MethodPost, OperationCollection); err == nil {
				for _, field := range r.ParentReferenceFieldNames(resource.Type, createContract) {
					delete(resource.Data, field)
				}
			}
		}
	}
}

// extractRealm returns the realm of a representation: its field, or the
// realm of the request.
func extractRealm(data map[string]interface{}, field, requested string) string {
	if realm, ok := data[field].(string); ok {
		return realm
	}
	return requested
}

func (r *RuntimeClient) newAuthRequest(ctx context.Context, method, rawURL string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return nil, err
	}
	// The runtime reads JSON only. Some operations of the spec can also answer
	// in an other format (YAML), and the server then selects that format when
	// the request has no Accept header.
	if method == http.MethodGet {
		req.Header.Set("Accept", "application/json")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := r.Authorize(ctx, req); err != nil {
		return nil, err
	}
	return req, ctx.Err()
}

// Read one byte past the limit so a valid JSON prefix cannot hide truncation.
func readResponseBody(resp *http.Response, op string) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxInvokeResponseBytes+1))
	if err != nil {
		return nil, &Error{Kind: KindNetwork, Op: op, Status: resp.StatusCode, Err: fmt.Errorf("read response body: %w", err)}
	}
	if len(body) > maxInvokeResponseBytes {
		return nil, &Error{Kind: KindNetwork, Op: op, Status: resp.StatusCode, Err: fmt.Errorf("response body exceeds %d bytes", maxInvokeResponseBytes)}
	}
	return body, nil
}

func (r *RuntimeClient) readErrorBody(resp *http.Response) error {
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	failure := newHTTPError(resp.StatusCode, body)
	if err != nil {
		return fmt.Errorf("%w: read error response: %w", failure, err)
	}
	return failure
}
