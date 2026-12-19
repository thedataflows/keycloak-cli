package kcapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// GET .../clients/{client-uuid}/roles declares first and max. A server that
// gives at most 100 items for each request must be read to the end: a nested
// collection read pages as a collection read of a resource type does.
func TestFetchPathCollectionPagesWhenOperationDeclaresFirstAndMax(t *testing.T) {
	const total = 150
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		first, _ := strconv.Atoi(r.URL.Query().Get("first"))
		limit, err := strconv.Atoi(r.URL.Query().Get("max"))
		if err != nil || limit > 100 {
			limit = 100
		}
		roles := []string{}
		for i := first; i < min(first+limit, total); i++ {
			roles = append(roles, fmt.Sprintf(`{"id":"r-%d","name":"role-%d"}`, i, i))
		}
		_, _ = w.Write([]byte("[" + strings.Join(roles, ",") + "]"))
	}))
	defer srv.Close()

	c := newFetchClient(t, srv.URL)
	roles, err := c.FetchPathCollection(context.Background(),
		"/admin/realms/{realm}/clients/{client-uuid}/roles",
		map[string]string{"realm": "demo", "client-uuid": "c1"})
	require.NoError(t, err)
	assert.Len(t, roles, total, "queries: %v", queries)
}

// A 2xx answer with no body is an empty result, not a failure (the server
// answers 204 on some GET operations).
func TestFetchCollectionNoContentIsEmptyResult(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	c := newFetchClient(t, srv.URL)

	items, err := c.FetchPathCollection(context.Background(),
		"/admin/realms/{realm}/identity-provider/instances/{alias}/export",
		map[string]string{"realm": "demo", "alias": "idp"})
	require.NoError(t, err)
	assert.Empty(t, items)

	resources, err := c.FetchResources(context.Background(), "client", map[string]string{"realm": "demo"})
	require.NoError(t, err)
	assert.Empty(t, resources)
}
