package manifest_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// partialManifestServer returns a fake that adds the server defaults of
// Keycloak to embedded objects and to client attributes, a service on it,
// and a function that applies resources and returns the report.
func partialManifestServer(t *testing.T) (*fakeKeycloak, func(resources ...manifest.Resource) manifest.ApplyReport) {
	t.Helper()
	fk := newFakeKeycloak(t)
	fk.embeddedDefaults = true
	fk.Seed("POST", "/admin/realms", map[string]interface{}{"realm": "demo"})
	service := newServiceForTest(t, fk.URL())
	return fk, func(resources ...manifest.Resource) manifest.ApplyReport {
		t.Helper()
		fk.ResetRequests()
		report, err := service.Apply(context.Background(), resources, nil, manifest.ApplyOptions{})
		require.NoError(t, err)
		require.Empty(t, conformanceFailures(report))
		return report
	}
}

// TestConformance_PartialProtocolMapperOfAClientScope (ADR 0002, live defect
// of TestLive_PartialManifestConverges): a manifest that a person wrote has
// a client scope, and a client, with a protocol mapper that has no id and no
// consentRequired key. The server adds an id and consentRequired=false to
// the mapper. The id of an embedded object is a server-managed field, and
// the registry names consentRequired as a server default of the list items:
// the second apply and the third apply change nothing and send no write.
// A mapper value of the manifest that differs is still sent.
func TestConformance_PartialProtocolMapperOfAClientScope(t *testing.T) {
	mapper := func(claim string) []interface{} {
		return []interface{}{map[string]interface{}{
			"name": "department", "protocol": "openid-connect", "protocolMapper": "oidc-usermodel-attribute-mapper",
			"config": map[string]interface{}{"claim.name": claim},
		}}
	}
	objects := map[string]struct {
		collection string
		resource   func(claim string) manifest.Resource
	}{
		"clientscope": {"/admin/realms/demo/client-scopes", func(claim string) manifest.Resource {
			return manifest.Resource{Type: "clientscope", Realm: "demo", Data: map[string]interface{}{"name": "extra", "protocol": "openid-connect", "protocolMappers": mapper(claim)}}
		}},
		"client": {"/admin/realms/demo/clients", func(claim string) manifest.Resource {
			return manifest.Resource{Type: "client", Realm: "demo", Data: map[string]interface{}{"clientId": "app", "protocolMappers": mapper(claim)}}
		}},
	}
	for name, object := range objects {
		t.Run(name, func(t *testing.T) {
			fk, apply := partialManifestServer(t)
			require.Equal(t, map[string]int{"created": 1}, conformanceActions(apply(object.resource("department"))))
			stored, _ := fk.Objects(object.collection)[0]["protocolMappers"].([]interface{})
			require.Len(t, stored, 1)
			storedMapper, _ := stored[0].(map[string]interface{})
			require.NotEmpty(t, storedMapper["id"], "the server adds the id of the mapper")
			require.Equal(t, false, storedMapper["consentRequired"], "the server adds the default")

			for run := 2; run <= 3; run++ {
				assert.Equal(t, map[string]int{"unchanged": 1}, conformanceActions(apply(object.resource("department"))), "run %d", run)
				assert.Empty(t, fk.Writes(), "run %d", run)
			}
			assert.Equal(t, map[string]int{"updated": 1}, conformanceActions(apply(object.resource("team"))), "a value of the manifest that differs is sent")
		})
	}
}

// TestConformance_ClientAttributesThatTheServerAddsAreNoDifference (ADR
// 0002, live defect of TestLive_PartialManifestConverges): the server adds
// attributes to a client (realm_client, backchannel.logout.session.required)
// and keeps them when an update does not send them. The registry names the
// attributes of a client as a merged map: a manifest with a part of the map
// is satisfied on the second apply and on the third apply. A key of the
// manifest with an other value is still sent, and the server keeps its keys.
func TestConformance_ClientAttributesThatTheServerAddsAreNoDifference(t *testing.T) {
	fk, apply := partialManifestServer(t)
	client := func(value string) manifest.Resource {
		return manifest.Resource{Type: "client", Realm: "demo", Data: map[string]interface{}{"clientId": "app", "attributes": map[string]interface{}{"a": value}}}
	}
	serverAttributes := func() map[string]interface{} {
		attributes, _ := fk.Objects("/admin/realms/demo/clients")[0]["attributes"].(map[string]interface{})
		return attributes
	}
	require.Equal(t, map[string]int{"created": 1}, conformanceActions(apply(client("1"))))
	require.Equal(t, map[string]interface{}{"a": "1", "realm_client": "false", "backchannel.logout.session.required": "true"}, serverAttributes())

	for run := 2; run <= 3; run++ {
		assert.Equal(t, map[string]int{"unchanged": 1}, conformanceActions(apply(client("1"))), "run %d", run)
		assert.Empty(t, fk.Writes(), "run %d", run)
	}
	assert.Equal(t, map[string]int{"updated": 1}, conformanceActions(apply(client("2"))), "a key of the manifest with an other value")
	assert.Equal(t, map[string]interface{}{"a": "2", "realm_client": "false", "backchannel.logout.session.required": "true"}, serverAttributes(), "the server keeps its keys after the update")
}
