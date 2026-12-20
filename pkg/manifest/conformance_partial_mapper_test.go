package manifest_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/pkg/manifest"
)

// TestConformance_PartialProtocolMapperOfAClientScope (ADR 0002): a manifest
// that a person wrote has a client scope with a protocol mapper and no
// consentRequired key. The server gives the mapper back with
// consentRequired=false. The registry has no rule for this key, so apply
// sees a difference and sends the client scope on each run. This test shows
// that result: it is an open risk, and a rule for the key needs a check on
// a live server first (does Keycloak keep false when the key is absent?).
func TestConformance_PartialProtocolMapperOfAClientScope(t *testing.T) {
	fk := newFakeKeycloak(t)
	fk.Seed("POST", "/admin/realms", map[string]interface{}{"realm": "demo"})
	// The server state: the mapper has the default of the server.
	fk.Seed("POST", "/admin/realms/demo/client-scopes", map[string]interface{}{"name": "extra", "protocol": "openid-connect", "protocolMappers": []interface{}{
		map[string]interface{}{"name": "department", "protocol": "openid-connect", "protocolMapper": "oidc-usermodel-attribute-mapper", "consentRequired": false},
	}})
	service := newServiceForTest(t, fk.URL())
	scope := func() []manifest.Resource {
		return []manifest.Resource{{Type: "clientscope", Realm: "demo", Data: map[string]interface{}{"name": "extra", "protocol": "openid-connect", "protocolMappers": []interface{}{
			map[string]interface{}{"name": "department", "protocol": "openid-connect", "protocolMapper": "oidc-usermodel-attribute-mapper"},
		}}}}
	}
	for run := 2; run <= 3; run++ {
		// The fake stores the body of the update as it is: it writes the default again, as the server of the scenario.
		mappers := fk.Objects("/admin/realms/demo/client-scopes")[0]["protocolMappers"].([]interface{})
		mappers[0].(map[string]interface{})["consentRequired"] = false
		fk.ResetRequests()
		report, err := service.Apply(context.Background(), scope(), nil, manifest.ApplyOptions{})
		require.NoError(t, err)
		require.Len(t, report.Results, 1)
		t.Logf("run %d: action=%s warning=%q writes=%v", run, report.Results[0].Action, report.Results[0].Warning, fk.Writes())
		require.Equal(t, "updated", report.Results[0].Action, "run %d: known result with no rule for consentRequired; change this test when a rule is confirmed live", run)
		require.Equal(t, []string{"PUT /admin/realms/demo/client-scopes/" + fk.Objects("/admin/realms/demo/client-scopes")[0]["id"].(string)}, fk.Writes(), "run %d", run)
	}
}
