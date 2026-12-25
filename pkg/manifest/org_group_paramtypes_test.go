package manifest

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
)

// TestOrgGroupKindParamTypesFromDefault pins ISSUE 0008 AC#2: the built-in
// org-group kinds' param types resolve through a spec with no path and no
// override file (no NewService / registry install), so fake-backed consumer
// tests resolve them.
func TestOrgGroupKindParamTypesFromDefault(t *testing.T) {
	spec, err := kcapi.NewSpecFromBytes([]byte(`{"openapi":"3.0.3","info":{"title":"none","version":"0"},"paths":{}}`))
	require.NoError(t, err)
	assert.Empty(t, spec.Registry().Kinds(), "parameter hints must not enable undeclared operations")
	assert.Equal(t, map[string]string{"org-id": "organization", "group-id": "group", "userId": "user"},
		spec.RelationshipParamTypes("organization-group-member"))
	assert.Equal(t, map[string]string{"org-id": "organization", "group-id": "group"},
		spec.RelationshipParamTypes("organization-group-child"))
}
