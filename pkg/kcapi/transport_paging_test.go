package kcapi

import (
	"bytes"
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

// GET client-scopes declares neither first nor max. A server that ignores
// them and always returns 150 items must be asked exactly once.
func TestListAllDoesNotPageUndeclaredOperation(t *testing.T) {
	items := make([]string, 150)
	for i := range items {
		items[i] = fmt.Sprintf(`{"id":"s-%d"}`, i)
	}
	var gotQueries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQueries = append(gotQueries, r.URL.RawQuery)
		_, _ = w.Write([]byte("[" + strings.Join(items, ",") + "]"))
	}))
	defer srv.Close()

	c := newInvokeClient(t, srv.URL, realSpecBytes(t))
	out, err := c.ListAll(context.Background(), Call{Resource: "client-scopes", Verb: Get, Realm: "demo"})
	require.NoError(t, err)
	assert.Len(t, out, 150)
	assert.Equal(t, []string{""}, gotQueries)
}

func TestListAllReturnsDecodeError(t *testing.T) {
	c, _ := newInvokeServer(t, realSpecBytes(t), http.StatusOK, `{"error":"not a list"}`)
	_, err := c.ListAll(context.Background(), Call{Resource: "users", Verb: Get, Realm: "demo"})
	require.Error(t, err)
}

func TestListAllEmptyBodyEndsWalk(t *testing.T) {
	c, _ := newInvokeServer(t, realSpecBytes(t), http.StatusOK, "")
	out, err := c.ListAll(context.Background(), Call{Resource: "users", Verb: Get, Realm: "demo"})
	require.NoError(t, err)
	assert.Empty(t, out)
}

// A body longer than the read limit must be an error, not a cut result.
func TestInvokeRejectsOversizedResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("["))
		_, _ = w.Write(bytes.Repeat([]byte(" "), maxInvokeResponseBytes))
		_, _ = w.Write([]byte("]"))
	}))
	defer srv.Close()

	c := newInvokeClient(t, srv.URL, realSpecBytes(t))
	_, err := c.Invoke(context.Background(), Call{Resource: "users", Verb: Get, Realm: "demo"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "exceeds")
}

// newUsersServer serves n users with first/max paging and at most 100 users
// for each request, like Keycloak. It records the query of each request.
func newUsersServer(t *testing.T, n int, queries *[]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*queries = append(*queries, r.URL.RawQuery)
		first, _ := strconv.Atoi(r.URL.Query().Get("first"))
		limit, err := strconv.Atoi(r.URL.Query().Get("max"))
		if err != nil || limit > 100 {
			limit = 100
		}
		end := min(first+limit, n)
		users := make([]string, 0, limit)
		for i := first; i < end; i++ {
			users = append(users, fmt.Sprintf(`{"id":"u-%d","username":"user-%d"}`, i, i))
		}
		_, _ = w.Write([]byte("[" + strings.Join(users, ",") + "]"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFetchResourcesPagesWhenCallerSetsNoLimit(t *testing.T) {
	var queries []string
	srv := newUsersServer(t, 168, &queries)

	got, err := newFetchClient(t, srv.URL).FetchResources(context.Background(), "user", map[string]string{"realm": "demo"})
	require.NoError(t, err)
	assert.Len(t, got, 168)
	assert.Len(t, queries, 2)
}

func TestFetchResourcesWithParentPagesWhenCallerSetsNoLimit(t *testing.T) {
	var queries []string
	srv := newUsersServer(t, 168, &queries)

	got, err := newFetchClient(t, srv.URL).FetchResourcesWithParent(context.Background(), Resource{Type: "user", Realm: "demo"})
	require.NoError(t, err)
	assert.Len(t, got, 168)
	assert.Len(t, queries, 2)
}

func TestFetchResourcesKeepsSingleRequestWhenCallerSetsMax(t *testing.T) {
	var queries []string
	srv := newUsersServer(t, 168, &queries)

	got, err := newFetchClient(t, srv.URL).FetchResources(context.Background(), "user",
		map[string]string{"realm": "demo"}, map[string]string{"max": "100"})
	require.NoError(t, err)
	assert.Len(t, got, 100)
	assert.Equal(t, []string{"max=100"}, queries)
}

// newSamePageServer ignores first and always returns the same 100 users.
func newSamePageServer(t *testing.T, requests *int) *httptest.Server {
	t.Helper()
	users := make([]string, DefaultPageSize)
	for i := range users {
		users[i] = fmt.Sprintf(`{"id":"u-%d","username":"user-%d"}`, i, i)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		*requests++
		_, _ = w.Write([]byte("[" + strings.Join(users, ",") + "]"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFetchResourcesStopsWhenServerRepeatsPage(t *testing.T) {
	var requests int
	srv := newSamePageServer(t, &requests)

	_, err := newFetchClient(t, srv.URL).FetchResources(context.Background(), "user", map[string]string{"realm": "demo"})
	require.Error(t, err)
	assert.Equal(t, 2, requests)
}

func TestListAllStopsWhenServerRepeatsPage(t *testing.T) {
	var requests int
	srv := newSamePageServer(t, &requests)

	c := newInvokeClient(t, srv.URL, realSpecBytes(t))
	_, err := c.ListAll(context.Background(), Call{Resource: "users", Verb: Get, Realm: "demo"})
	require.Error(t, err)
	assert.Equal(t, 2, requests)
}
