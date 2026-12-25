package mcpserver

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
)

// ADR 0001: kc_invoke and kc_list take the exact path template, so an MCP
// client can address every operation of the spec.
func TestConformance_InvokeInputTakesPathTemplate(t *testing.T) {
	call, err := invokeCall(invokeIn{Path: "/admin/realms/{realm}/groups/count", Verb: "GET", Realm: "demo"})
	require.NoError(t, err)
	assert.Equal(t, kcapi.Call{Path: "/admin/realms/{realm}/groups/count", Verb: kcapi.Get, Realm: "demo", Params: kcapi.P(nil)}, call)

	verb, known := callVerb(nil, call)
	assert.True(t, known)
	assert.Equal(t, "GET", verb, "the confirm gate reads the verb of a path call")

	_, err = invokeCall(invokeIn{Path: "/admin/realms/{realm}/groups/count", Resource: "groups", Verb: "GET"})
	require.ErrorContains(t, err, "not both")
	_, err = invokeCall(invokeIn{Path: "/admin/realms/{realm}/groups/count"})
	require.ErrorContains(t, err, "requires verb")
}
