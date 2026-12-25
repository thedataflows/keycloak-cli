package kcapi

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
)

// A DELETE has no body and no response schema. It must get the resource type
// of the GET or PUT on the same path, not a guess from the last path segment.
func TestResourceContracts_SchemaLessDeleteTakesSiblingResourceType(t *testing.T) {
	spec, err := NewSpec(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
	resolver := spec.Resolver()

	for _, resourceType := range []string{"clientscope", "identityprovider", "authenticationflow", "realm"} {
		t.Run(resourceType, func(t *testing.T) {
			get, err := resolver.ResolveResourceOperation(resourceType, "", http.MethodGet, OperationSingle)
			require.NoError(t, err)
			del, err := resolver.ResolveResourceOperation(resourceType, "", http.MethodDelete, OperationSingle)
			require.NoError(t, err)
			assert.Equal(t, get.Path, del.Path)
		})
	}

	del, err := resolver.ResolveResourceOperation("realm", "", http.MethodDelete, OperationSingle)
	require.NoError(t, err)
	assert.Equal(t, "/admin/realms/{realm}", del.Path)
}
