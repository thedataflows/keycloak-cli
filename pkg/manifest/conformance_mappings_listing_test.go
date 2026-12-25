package manifest_test

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// TestConformance_DifferentTypeParentsAreReadFromTheMappingsListing (ADR 0005,
// gap "a pair relationship between two different types needs N x M
// requests"): the client role mappings of a user are below a user and a
// client. The mappings listing of the user names the clients that have
// mappings. Fetch reads the listing one time for each user, and then only
// the pairs that it names.
func TestConformance_DifferentTypeParentsAreReadFromTheMappingsListing(t *testing.T) {
	fk := newFakeKeycloak(t)
	const realm = "/admin/realms/demo"
	fk.Seed("POST", "/admin/realms", map[string]interface{}{"realm": "demo"})
	var users, clients []string
	for i := 1; i <= 4; i++ {
		_, id := fk.Seed("POST", realm+"/users", map[string]interface{}{"username": fmt.Sprintf("user-%d", i)})
		users = append(users, id)
	}
	for i := 1; i <= 3; i++ {
		_, id := fk.Seed("POST", realm+"/clients", map[string]interface{}{"clientId": fmt.Sprintf("client-%d", i)})
		clients = append(clients, id)
	}
	_, roleID := fk.Seed("POST", realm+"/clients/"+clients[1]+"/roles", map[string]interface{}{"name": "reader"})
	role := fk.Objects(realm + "/clients/" + clients[1] + "/roles")[0]
	require.NotEmpty(t, roleID)
	status, _ := fk.Seed("POST", realm+"/users/"+users[2]+"/role-mappings/clients/"+clients[1], []interface{}{map[string]interface{}{"id": role["id"], "name": "reader"}})
	require.Less(t, status, 300)

	service := newServiceForTest(t, fk.URL())
	fk.ResetRequests()
	fetched, err := service.Fetch(context.Background(), manifest.FetchQuery{Realm: "demo", Resources: "user", IncludeRelationships: true})
	require.NoError(t, err)
	require.Empty(t, fetched.Failures)

	kinds := map[string]int{}
	for _, relationship := range fetched.Relationships {
		kinds[relationship.Kind]++
	}
	assert.Equal(t, 1, kinds["user-client-role-mapping"])
	pair := regexp.MustCompile(`/users/[^/]+/role-mappings/clients/[^/]+$`)
	listing := regexp.MustCompile(`/users/[^/]+/role-mappings$`)
	pairs, listings := 0, 0
	for _, request := range fk.Requests() {
		if pair.MatchString(request.Path) {
			pairs++
		}
		if listing.MatchString(request.Path) {
			listings++
		}
	}
	assert.Equal(t, 1, pairs, "only the pair that the listing names")
	assert.Equal(t, 4, listings, "one listing for each user")
}
