package kcapi

import (
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A long process loads many specs (reload of the MCP server, one service for
// each realm). A spec that is dropped must not stay in memory: the process
// caches of libopenapi hold each parsed document until they are cleared.
func TestNewSpec_DoesNotKeepEarlierDocuments(t *testing.T) {
	raw := realSpecBytes(t)
	heap := func() uint64 {
		runtime.GC()
		runtime.GC()
		var stats runtime.MemStats
		runtime.ReadMemStats(&stats)
		return stats.HeapAlloc
	}
	first, err := NewSpecFromBytes(raw)
	require.NoError(t, err)
	before := heap()
	for i := 0; i < 10; i++ {
		_, err := NewSpecFromBytes(raw)
		require.NoError(t, err)
	}
	after := heap()
	growth := int64(after) - int64(before)
	t.Logf("heap before %d MB, after 10 dropped specs %d MB", before>>20, after>>20)
	assert.Less(t, growth, int64(40<<20), "10 dropped specs stay in memory")

	// A spec that was loaded before the later loads still works.
	contracts, err := first.ResourceContracts()
	require.NoError(t, err)
	assert.Contains(t, contracts, "user")
	identities, err := first.ResourceIdentities()
	require.NoError(t, err)
	assert.NotEmpty(t, identities)
}
