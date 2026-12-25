package manifest_test

import (
	"context"
	"maps"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// TestConformance_SecondApplySendsNoCreate (ADR 0002, live defect of
// TestLive_ApplyTwiceAndRoundTrip): Keycloak addresses a flow, a group and a
// client scope by the id, not by the name. The second apply finds the object
// in its collection by the name and sends no write: no create that the
// server answers with 409. This holds with no id in the manifest and with
// the id of an other server.
func TestConformance_SecondApplySendsNoCreate(t *testing.T) {
	objects := map[string]map[string]interface{}{
		"authenticationflow": {"alias": "flow-1", "providerId": "basic-flow", "topLevel": true, "builtIn": false},
		"group":              {"name": "group-1"},
		"clientscope":        {"name": "scope-1", "protocol": "openid-connect"},
	}
	for resourceType, object := range objects {
		for name, id := range map[string]string{"no id": "", "id of an other server": conformanceID(1)} {
			t.Run(resourceType+"/"+name, func(t *testing.T) {
				fk := newFakeKeycloak(t)
				fk.Seed("POST", "/admin/realms", map[string]interface{}{"realm": "demo"})
				service := newServiceForTest(t, fk.URL())
				resources := func() []manifest.Resource {
					data := maps.Clone(object)
					if id != "" {
						data["id"] = id
					}
					return []manifest.Resource{{Type: resourceType, Realm: "demo", Data: data}}
				}
				first, err := service.Apply(context.Background(), resources(), nil, manifest.ApplyOptions{})
				require.NoError(t, err)
				require.Equal(t, map[string]int{"created": 1}, conformanceActions(first))

				fk.ResetRequests()
				second, err := service.Apply(context.Background(), resources(), nil, manifest.ApplyOptions{})
				require.NoError(t, err)
				assert.Equal(t, map[string]int{"unchanged": 1}, conformanceActions(second))
				assert.Empty(t, fk.Writes())
			})
		}
	}
}
