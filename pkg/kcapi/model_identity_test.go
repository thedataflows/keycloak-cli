package kcapi

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/internal/testutil"
)

func TestSingularOf(t *testing.T) {
	for plural, want := range map[string]string{
		"roles":         "role",
		"client-scopes": "client-scope",
		"users":         "user",
		"policies":      "policy",
	} {
		assert.Equal(t, want, singularOf(plural), plural)
	}
}

// Plural path segments must resolve to the identity of their resource type.
func TestLookupIdentity_PluralPathSegments(t *testing.T) {
	spec, err := NewSpec(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
	identities, err := spec.ResourceIdentities()
	require.NoError(t, err)

	for segment, want := range map[string]string{"roles": "role", "client-scopes": "clientscope"} {
		identity, ok := lookupIdentity(identities, segment)
		require.True(t, ok, "type %q must be known", segment)
		assert.Equal(t, want, identity.Type)
	}
}

// The identifier of a resource is the value its single GET addresses it by.
func TestResourceIdentities_IdentifierFieldsFollowResolverSingleGet(t *testing.T) {
	spec, err := NewSpec(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
	identities, err := spec.ResourceIdentities()
	require.NoError(t, err)

	for _, resourceType := range []string{"group", "organization"} {
		t.Run(resourceType, func(t *testing.T) {
			identity, ok := identities[resourceType]
			require.True(t, ok)
			require.NotEmpty(t, identity.IdentifierFields)
			assert.Equal(t, "id", identity.IdentifierFields[0])

			op, err := spec.Resolver().ResolveResourceOperation(resourceType, "", http.MethodGet, OperationSingle)
			require.NoError(t, err)
			assert.Equal(t, primaryIdentifierParam(op.Path), identity.IDParam)
		})
	}
}
