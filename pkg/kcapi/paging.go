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

// declaresPaging reports whether the operation declares both first and max
// as query parameters. Only such an operation can be walked page by page.
func declaresPaging(contract OperationContract) bool {
	var first, limit bool
	for _, p := range contract.Parameters {
		if p.In != "query" {
			continue
		}
		first = first || p.Name == "first"
		limit = limit || p.Name == "max"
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
// Invoke errors propagate as-is. A body that is not a JSON array is an
// error. A full page that starts with the same item as the page before it is
// an error: the server ignores first and the walk would not end. An empty body ends the walk, returning whatever has accumulated so
// far (nil when nothing did).
func (c *Client) ListAll(ctx context.Context, call Call) ([]json.RawMessage, error) {
	spec, _ := c.snapshot()
	// A resolve failure leaves paged false; the Invoke below reports it.
	op, _, _ := resolveCall(spec, call)
	paged := declaresPaging(op.contract)

	var all []json.RawMessage
	var prevFirst json.RawMessage
	for first := 0; ; first += DefaultPageSize {
		page := call
		if paged {
			params := make(P, len(call.Params)+2)
			maps.Copy(params, call.Params)
			params["first"] = strconv.Itoa(first)
			params["max"] = strconv.Itoa(DefaultPageSize)
			page.Params = params
		}

		raw, err := c.Invoke(ctx, page)
		if err != nil {
			return nil, err
		}
		if raw == nil {
			return all, nil // empty body: nothing more to page
		}
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, &Error{Kind: KindServer, Op: callLabel(call), Err: fmt.Errorf("list response is not a JSON array: %w", err)}
		}
		all = append(all, items...)
		if !paged || len(items) < DefaultPageSize {
			return all, nil
		}
		if prevFirst != nil && bytes.Equal(items[0], prevFirst) {
			return nil, &Error{Kind: KindServer, Op: callLabel(call), Err: errors.New("server returned the same page two times; it ignores the first parameter")}
		}
		prevFirst = items[0]
	}
}
