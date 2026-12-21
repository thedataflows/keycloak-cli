package kcapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strconv"
)

// DefaultPageSize is the page size ListAll requests from list operations via
// the first/max query parameters.
const DefaultPageSize = 100

// declaresPaging reports whether the operation declares both the page offset
// and the page size parameter of the registry (first and max) as query
// parameters. Only such an operation can be walked page by page.
func declaresPaging(contract OperationContract, offsetParam, sizeParam string) bool {
	if offsetParam == "" || sizeParam == "" {
		return false
	}
	var first, limit bool
	for _, p := range contract.Parameters {
		if p.In != "query" {
			continue
		}
		first = first || p.Name == offsetParam
		limit = limit || p.Name == sizeParam
	}
	return first && limit
}

// ListAll returns every item of a list operation. Call must target a
// collection operation.
//
// When the operation declares both first and max as query parameters, ListAll
// pages with them until a short page is returned. Each page request carries a
// clone of call.Params with first and max filled in; the caller's Params are
// never mutated. Any other operation gets one request, and its items are
// returned as they are.
//
// Invoke errors propagate as-is. A page that does not agree with the response
// schema of the spec stays in the result: ListAll returns all items together
// with the first such validation error. A body that is not a JSON array is an
// error. A full page that starts with the same item as the page before it is
// an error: the server ignores first and the walk would not end. An empty body ends the walk, returning whatever has accumulated so
// far (nil when nothing did).
func (c *Client) ListAll(ctx context.Context, call Call) ([]json.RawMessage, error) {
	return c.Snapshot().listAll(ctx, call, false)
}

// listAll runs on a snapshot. Only graph edges can return a single object.
func (c *Client) listAll(ctx context.Context, call Call, allowObject bool) ([]json.RawMessage, error) {
	spec := c.spec
	// A resolve failure leaves paged false; the Invoke below reports it.
	op, _, _ := resolveCall(spec, call)
	offsetParam, sizeParam := spec.QueryParamName(QueryParamPageOffset), spec.QueryParamName(QueryParamPageSize)
	paged := declaresPaging(op.contract, offsetParam, sizeParam)

	var all []json.RawMessage
	var prevFirst json.RawMessage
	var mismatch error // first response validation error; the items are still returned
	for first := 0; ; first += DefaultPageSize {
		page := call
		if paged {
			params := make(P, len(call.Params)+2)
			maps.Copy(params, call.Params)
			params[offsetParam] = strconv.Itoa(first)
			params[sizeParam] = strconv.Itoa(DefaultPageSize)
			page.Params = params
		}

		raw, err := c.Invoke(ctx, page)
		if err != nil && raw == nil {
			return nil, err
		}
		if mismatch == nil {
			mismatch = err
		}
		if raw == nil {
			return all, mismatch // empty body: nothing more to page
		}
		if allowObject && bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) && json.Valid(raw) {
			return append(all, raw), mismatch
		}
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, &Error{Kind: KindServer, Op: callLabel(call), Err: fmt.Errorf("list response is not a JSON array: %w", err)}
		}
		if items == nil {
			return nil, &Error{Kind: KindServer, Op: callLabel(call), Err: errors.New("list response is null, not a JSON array")}
		}
		all = append(all, items...)
		if !paged || len(items) < DefaultPageSize {
			return all, mismatch
		}
		if prevFirst != nil && bytes.Equal(items[0], prevFirst) {
			return nil, &Error{Kind: KindServer, Op: callLabel(call), Err: errors.New("server returned the same page two times; it ignores the first parameter")}
		}
		prevFirst = items[0]
	}
}
