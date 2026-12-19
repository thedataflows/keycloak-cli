package manifest

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/thedataflows/keycloak-cli/pkg/kcapi"
)

// TestOrgGroupKindParamTypesFromDefault pins ISSUE 0008 AC#2: the built-in
// org-group kinds' param types resolve through the default spec of pkg/kcapi
// (no NewService / registry install), so fake-backed consumer tests resolve them.
func TestOrgGroupKindParamTypesFromDefault(t *testing.T) {
	assert.Equal(t, map[string]string{"org-id": "organization", "group-id": "group", "userId": "user"},
		kcapi.DefaultSpec().RelationshipParamTypes("organization-group-member"))
	assert.Equal(t, map[string]string{"org-id": "organization", "group-id": "group"},
		kcapi.DefaultSpec().RelationshipParamTypes("organization-group-child"))
}
