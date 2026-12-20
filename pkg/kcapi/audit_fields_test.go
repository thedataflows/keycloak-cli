package kcapi

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAuditRemoveVolatileOnlyForClient(t *testing.T) {
	spec := tablesSpec(t, map[string]string{"field-overrides.yaml": "overrides:\n  - type: client\n    removeVolatile: [access]\n"})
	strip := func(kind string) map[string]any {
		return spec.StripVolatileFields(Resource{Type: kind, Data: map[string]any{"access": map[string]any{"view": true}}}).Data
	}
	assert.Contains(t, strip("client"), "access")
	assert.NotContains(t, strip("user"), "access")
}

func TestAuditDisplayOverridePreservesIDStripping(t *testing.T) {
	component := Resource{Type: "component", Data: map[string]any{"id": "server-id", "name": "directory"}}
	spec := tablesSpec(t, map[string]string{"field-overrides.yaml": "overrides:\n  - type: component\n    display: name\n"})
	assert.Equal(t, map[string]any{"name": "directory"}, spec.StripVolatileFields(component).Data)
}
