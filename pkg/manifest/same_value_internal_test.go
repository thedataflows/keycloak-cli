package manifest

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestSameValue_ManifestOnlyZeroValueIsADifference (ADR 0002): a zero value
// that only the server has is no difference. A zero value that the user set
// and the server does not have is a difference and is sent: the absent key
// can have an other meaning (client attribute use.refresh.tokens="false").
func TestSameValue_ManifestOnlyZeroValueIsADifference(t *testing.T) {
	for name, zero := range map[string]interface{}{"false": false, "text false": "false", "number 0": 0, "text 0": "0", "empty text": ""} {
		t.Run(name, func(t *testing.T) {
			manifestOnly := map[string]interface{}{"a": "1", "x": zero}
			serverOnly := map[string]interface{}{"a": "1"}
			assert.False(t, sameValue(manifestOnly, serverOnly, false, nil), "only the manifest has the zero value")
			assert.True(t, sameValue(serverOnly, manifestOnly, false, nil), "only the server has the zero value")
			assert.False(t, sameValue(zero, nil, false, nil), "a top-level field")
		})
	}
	attributes := map[string]interface{}{"use.refresh.tokens": "false"}
	assert.False(t, sameValue(attributes, map[string]interface{}{"other": "1"}, false, nil), "use.refresh.tokens=false of the manifest must be sent")
	assert.False(t, sameValue(map[string]interface{}{"a": "1", "x": true}, map[string]interface{}{"a": "1"}, false, nil), "a value that is not zero is a difference")
}

// TestSameValue_ReportsServerOnlyZeroKey: the caller gets each key of a zero
// value that only the server has, for the debug log.
func TestSameValue_ReportsServerOnlyZeroKey(t *testing.T) {
	var keys []string
	want := map[string]interface{}{"attributes": map[string]interface{}{"a": "1"}}
	have := map[string]interface{}{"attributes": map[string]interface{}{"a": "1", "use.refresh.tokens": "false"}}
	assert.True(t, sameValue(want, have, false, func(key string) { keys = append(keys, key) }))
	assert.Equal(t, []string{"use.refresh.tokens"}, keys)
}
