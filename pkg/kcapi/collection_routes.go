package kcapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"
)

// Some collections list string keys. The representation is a writable map
// at the matching item path, not the key returned by the collection.
func (r *Resolver) keyedItem(resourceType string, list OperationContract) string {
	if !schemaHasType(list.ResponseSchema, "array") {
		return ""
	}
	items := list.ResponseSchema.Schema().Items
	if items == nil || !items.IsA() || !schemaHasType(items.A, "string") {
		return ""
	}
	for _, op := range r.contracts[resourceType].AllOperations[http.MethodGet] {
		if path.Dir(op.Path) != list.Path || !strings.HasSuffix(op.Path, "}") || !schemaHasType(op.ResponseSchema, "object") {
			continue
		}
		post, err := r.spec.OperationContract(op.Path, http.MethodPost)
		if err == nil && schemaHasType(post.RequestBodySchema, "object") {
			return op.Path
		}
	}
	return ""
}

// CollectionRoutes returns sibling lists of the same type with a JSON string
// create operation. Each list must be replayed through its own POST.
func (r *Resolver) CollectionRoutes(resourceType, selected string) []string {
	var routes []string
	for _, op := range r.contracts[resourceType].AllOperations[http.MethodGet] {
		if path.Dir(op.Path) != path.Dir(selected) || !isCollectionEndpoint(op.Path) || !schemaHasType(op.ResponseSchema, "array") {
			continue
		}
		post, err := r.spec.OperationContract(op.Path, http.MethodPost)
		if err == nil && schemaHasType(post.RequestBodySchema, "string") {
			routes = append(routes, op.Path)
		}
	}
	return routes
}

// A selector only chooses among operations from this spec. Never build a URL
// from the collection name or use a key as an endpoint.
func (r *Resolver) routeOperation(resource Resource, method string, shape OperationShape) (OperationContract, error) {
	if resource.Key == "" && resource.Collection == "" {
		return r.ResolveResourceOperation(resource.Type, resource.ParentType, method, shape)
	}
	list, err := r.ResolveResourceOperation(resource.Type, resource.ParentType, http.MethodGet, OperationCollection)
	if err != nil {
		return OperationContract{}, err
	}
	if resource.Key != "" && resource.Collection == "" {
		if item := r.keyedItem(resource.Type, list); item != "" && (method == http.MethodGet || method == http.MethodPost || method == http.MethodDelete) {
			return r.spec.OperationContract(item, method)
		}
	} else if resource.Key == "" {
		for _, route := range r.CollectionRoutes(resource.Type, list.Path) {
			if resource.Collection != path.Base(route) {
				continue
			}
			switch method {
			case http.MethodGet, http.MethodPost:
				return r.spec.OperationContract(route, method)
			case http.MethodPut:
				for _, op := range r.contracts[resource.Type].AllOperations[method] {
					if path.Dir(op.Path) == route && !isCollectionEndpoint(op.Path) {
						return op, nil
					}
				}
				return OperationContract{}, &Error{
					Kind: KindValidation, Op: route,
					Err: fmt.Errorf("the spec has no item %s: %w", method, errors.ErrUnsupported),
				}
			}
		}
	}
	return OperationContract{}, fmt.Errorf("no matching %s route for %s (key %q, collection %q)", method, resource.Type, resource.Key, resource.Collection)
}

func (r *Resolver) requestBody(resource Resource, contract OperationContract) (any, error) {
	// Keyed maps contain only user data. Their key is not part of the map.
	if resource.Key == "" {
		r.sanitizeResourcePayload(&resource, contract.Method, contract)
	}
	if resource.Collection != "" && schemaHasType(contract.RequestBodySchema, "string") {
		data, err := json.Marshal(resource.Data)
		return string(data), err
	}
	return resource.Data, nil
}
