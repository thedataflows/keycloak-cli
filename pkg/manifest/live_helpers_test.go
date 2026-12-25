package manifest_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// The helpers of the live tests are checked offline, so that a lax helper
// does not need a live server to be found.

func TestLiveRealmName_IsUniqueAndHasItsAge(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	first, second := liveRealmName(now), liveRealmName(now)
	assert.NotEqual(t, first, second, "two realms of the same second")
	assert.Contains(t, first, liveRealmPrefix+"1800000000-")
	assert.Equal(t, strings.ToLower(first), first, "Keycloak makes lower case names from the realm name")

	assert.False(t, liveRealmIsStale(first, now.Add(liveStaleAfter-time.Second)), "a realm of a run that can still be active")
	assert.True(t, liveRealmIsStale(first, now.Add(liveStaleAfter+time.Second)))
	assert.True(t, liveRealmIsStale(first+"-b", now.Add(liveStaleAfter+time.Second)), "the copy realm of a test")
	assert.True(t, liveRealmIsStale(liveRealmPrefix+"1800000000", now.Add(liveStaleAfter+time.Second)), "the name of an earlier version of the tests")
	assert.False(t, liveRealmIsStale("master", now.Add(liveStaleAfter+time.Second)))
	assert.False(t, liveRealmIsStale(liveRealmPrefix+"mine", now.Add(liveStaleAfter+time.Second)), "no time in the name")
}

func TestLiveCostUnavailable(t *testing.T) {
	resources := []manifest.Resource{
		{Type: "realm", Data: map[string]any{"organizationsEnabled": false}},
		{Type: "client", Data: map[string]any{"id": "plain"}},
		{Type: "client", Data: map[string]any{"id": "protected", "authorizationServicesEnabled": true}},
	}
	for _, tc := range []struct {
		resource, detail string
		status           int
		optional         bool
	}{
		{"user", "master", 404, false},
		{"client", "master", 500, false},
		{"organization", "master", 404, true},
		{"organization", "master", 500, false},
		{"scope", "client:plain", 404, true},
		{"resource", "client:plain", 404, true},
		{"resource", "client:protected", 404, false},
		{"abstractpolicy", "client:plain", 404, true},
		{"abstractpolicy", "client:protected", 404, false},
		{"abstractpolicy", "client:unknown", 404, false},
		{"abstractpolicy", "client:plain", 500, false},
	} {
		failure := manifest.FetchFailure{Resource: tc.resource, Detail: tc.detail, NotFound: tc.status == 404, Err: &kcapi.Error{Status: tc.status}}
		assert.Equal(t, tc.optional, liveCostUnavailable(failure, resources), "%s", failure)
	}
}

func TestLiveFetchClass(t *testing.T) {
	tests := []struct {
		name     string
		objects  int
		statuses []int
		want     string
	}{
		{name: "objects and no failure", objects: 3, want: "read"},
		{name: "empty collection and no failure", want: "read"},
		{name: "objects, and one parent is absent", objects: 8, statuses: []int{http.StatusNotFound}, want: "read"},
		{name: "objects, and one parent refuses with 400", objects: 14, statuses: []int{http.StatusBadRequest}, want: "read"},
		{name: "no object, only 404", statuses: []int{http.StatusNotFound, http.StatusNotFound}, want: "absent"},
		{name: "no object, 501", statuses: []int{http.StatusNotImplemented}, want: "absent"},
		{name: "no object, 403", statuses: []int{http.StatusForbidden}, want: "absent"},
		{name: "no object, only 400: the request can be wrong", statuses: []int{http.StatusBadRequest}, want: "failed"},
		{name: "status 500", objects: 2, statuses: []int{http.StatusInternalServerError}, want: "failed"},
		{name: "a failure with no status", objects: 2, statuses: []int{0}, want: "failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, liveFetchClass(tt.objects, tt.statuses))
		})
	}
}

func TestLiveValueDifferences(t *testing.T) {
	want := map[string]interface{}{"name": "m", "config": map[string]interface{}{"a": "1", "clientSecret": "y"}}
	have := map[string]interface{}{"name": "m", "consentRequired": false, "config": map[string]interface{}{"a": "2", "clientSecret": "**"}}
	assert.Equal(t, []string{
		"client.protocolMappers.config.a = 2 (manifest: 1)",
		"client.protocolMappers.config.clientSecret = <not shown> (manifest: <not shown>)",
		"client.protocolMappers.consentRequired = false (not in the manifest)",
	}, liveValueDifferences("client.protocolMappers", []interface{}{want}, []interface{}{have}))
	assert.Empty(t, liveValueDifferences("user.username", "a", "a"))
	assert.Equal(t, []string{"client.protocolMappers: 0 items on the server, 1 in the manifest"}, liveValueDifferences("client.protocolMappers", []interface{}{want}, nil))
}

func TestLiveHasKey(t *testing.T) {
	keys := []string{"credentials", "clientSecret"}
	assert.True(t, liveHasKey(map[string]interface{}{"username": "a", "credentials": []interface{}{}}, keys))
	assert.True(t, liveHasKey(map[string]interface{}{"config": map[string]interface{}{"clientSecret": "x"}}, keys), "a nested key")
	assert.True(t, liveHasKey(map[string]interface{}{"list": []interface{}{map[string]interface{}{"clientSecret": "x"}}}, keys), "a key in a list item")
	assert.False(t, liveHasKey(map[string]interface{}{"username": "a", "config": map[string]interface{}{"clientId": "x"}}, keys))
}
