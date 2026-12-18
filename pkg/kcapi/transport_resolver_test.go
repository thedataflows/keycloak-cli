package kcapi

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Resolver must build the contracts one time for each Spec.
func TestSpecResolverIsCached(t *testing.T) {
	spec, err := NewSpecFromBytes(realSpecBytes(t))
	require.NoError(t, err)
	assert.Same(t, spec.Resolver(), spec.Resolver())
}
