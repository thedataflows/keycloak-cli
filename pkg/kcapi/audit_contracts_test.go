package kcapi

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAuditValidateResourcesBuildsOneCatalog(t *testing.T) {
	parsed, err := NewSpecFromBytes([]byte(`{
        "openapi":"3.0.0","info":{"title":"catalog","version":"1"},
        "paths":{"/admin/realms/{realm}/widgets":{"get":{"responses":{"200":{"description":"OK"}}}}}
    }`))
	require.NoError(t, err)
	spec := &Spec{internal: parsed.internal, knowledge: parsed.knowledge}
	resources := make([]Resource, 1000)
	for i := range resources {
		resources[i].Type = "widget"
	}
	require.Nil(t, spec.resolverCache.resolver)
	require.NoError(t, ValidateResources(spec, resources, false))
	cached := spec.resolverCache.resolver
	require.NotNil(t, cached)

	// This type exists only in the first catalog. Rebuilding from the
	// input spec for any resource would reject it as unknown.
	cached.contracts["cached-widget"] = cached.contracts["widget"]
	for i := range resources {
		resources[i].Type = "cached-widget"
	}
	require.NoError(t, ValidateResources(spec, resources, false))
	require.Same(t, cached, spec.resolverCache.resolver)

	resources[999].Type = "unknown"
	require.EqualError(t, ValidateResources(spec, resources, false), "resources[999]: unknown resource type unknown")
}
