package manifest_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func namedObjects(names ...string) []interface{} {
	out := make([]interface{}, 0, len(names))
	for _, name := range names {
		out = append(out, map[string]interface{}{"name": name})
	}
	return out
}

// TestConformance_CanonicalExportKeepsListOrder (ADR 0003): the order of a
// list of objects is state (the attributes of the user profile). The
// canonical export keeps it. Only a field that the registry names as a set
// (the protocol mappers of a client) is sorted, so that two exports are equal.
func TestConformance_CanonicalExportKeepsListOrder(t *testing.T) {
	export, _ := manifest.NormalizeForApply(bundledSpec(t), []manifest.Resource{
		{Type: "upconfig", Realm: "demo", Data: map[string]interface{}{"attributes": namedObjects("username", "email", "firstName", "lastName"), "groups": namedObjects("user-metadata", "address")}},
		{Type: "client", Realm: "demo", Data: map[string]interface{}{"clientId": "app", "protocolMappers": namedObjects("z", "a")}},
	}, nil)
	require.Len(t, export, 2)
	byType := map[string]map[string]interface{}{}
	for _, resource := range export {
		byType[resource.Type] = resource.Data
	}
	assert.Equal(t, namedObjects("username", "email", "firstName", "lastName"), byType["upconfig"]["attributes"], "the order of the server")
	assert.Equal(t, namedObjects("user-metadata", "address"), byType["upconfig"]["groups"], "the order of the server")
	assert.Equal(t, namedObjects("a", "z"), byType["client"]["protocolMappers"], "a set is sorted")
}
