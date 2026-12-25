package kcapi

import (
	"net/http"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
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
			assert.Equal(t, primaryIdentifierParam(op.Path, spec.RealmParam()), identity.IDParam)
		})
	}
}

// A resource type that the spec gives no schema (a count) has no write-only
// and no read-only fields of the schema: the lookup must not fail.
func TestSchemaFields_TypeWithoutSchema(t *testing.T) {
	spec, err := NewSpec(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
	contracts, err := spec.ResourceContracts()
	require.NoError(t, err)
	require.Contains(t, contracts, "count")
	require.Nil(t, contracts["count"].Schema, "the test needs a type without a schema")

	writeOnly, err := spec.WriteOnlyFields("count")
	require.NoError(t, err)
	assert.Empty(t, writeOnly)
	volatile, err := spec.VolatileFields("count")
	require.NoError(t, err)
	assert.Empty(t, volatile)
}

// The identifier table of a type applies to that type only. The single GET of
// a user session is below a client: the session must not get the identifier
// fields of the client.
func TestResourceIdentities_IdentifierTableOnlyForItsOwnType(t *testing.T) {
	spec, err := NewSpec(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
	identities, err := spec.ResourceIdentities()
	require.NoError(t, err)

	session, ok := identities["usersession"]
	require.True(t, ok)
	assert.NotContains(t, session.IdentifierFields, "clientId")
	assert.Equal(t, []string{"id", "clientId"}, identities["client"].IdentifierFields)
}

// Apply asks for these models for each resource: a Spec derives them one time.
func TestSpecModels_AreDerivedOneTime(t *testing.T) {
	spec, err := NewSpec(testutil.KeycloakSpecPath(t))
	require.NoError(t, err)
	samePointer := func(a, b interface{}) bool { return reflect.ValueOf(a).Pointer() == reflect.ValueOf(b).Pointer() }

	firstIdentities, err := spec.ResourceIdentities()
	require.NoError(t, err)
	secondIdentities, err := spec.ResourceIdentities()
	require.NoError(t, err)
	assert.True(t, samePointer(firstIdentities, secondIdentities), "ResourceIdentities")

	firstPlaceholders, err := spec.PlaceholderToResourceType()
	require.NoError(t, err)
	secondPlaceholders, err := spec.PlaceholderToResourceType()
	require.NoError(t, err)
	assert.True(t, samePointer(firstPlaceholders, secondPlaceholders), "PlaceholderToResourceType")
	assert.Equal(t, "realm", spec.RealmParam())

	var none *Spec
	assert.Equal(t, "realm", none.RealmParam(), "a nil spec keeps the default name")
}
