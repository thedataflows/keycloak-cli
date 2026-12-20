package manifest

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestSameValue_ZeroValueOnOneSideIsADifference (ADR 0002): a zero value
// (false, 0, "", "false", "0") that only one side has is a difference. Only
// the manifest has it: the user set it, so it is sent (client attribute
// use.refresh.tokens="false"). Only the server has it: with no rule of the
// registry, apply cannot know that it is a default.
func TestSameValue_ZeroValueOnOneSideIsADifference(t *testing.T) {
	for name, zero := range map[string]interface{}{"false": false, "text false": "false", "number 0": 0, "text 0": "0", "empty text": ""} {
		t.Run(name, func(t *testing.T) {
			with := map[string]interface{}{"a": "1", "x": zero}
			without := map[string]interface{}{"a": "1"}
			assert.False(t, sameValue(with, without, false, nil), "only the manifest has the zero value")
			assert.False(t, sameValue(without, with, false, nil), "only the server has the zero value, and no rule names the key")
			assert.False(t, sameValue(zero, nil, false, nil), "a top-level field")
		})
	}
}

// TestSameValue_ServerDefaultKeyOfTheRegistry: a key that the registry names
// as a server default (verified of an organization domain) is no difference
// when only the server has it with the zero value, at each depth of the
// field. An other value of that key, and an other key, are a difference.
func TestSameValue_ServerDefaultKeyOfTheRegistry(t *testing.T) {
	domains := func(extra map[string]interface{}) []interface{} {
		domain := map[string]interface{}{"name": "acme.test"}
		for key, value := range extra {
			domain[key] = value
		}
		return []interface{}{domain}
	}
	keys := []string{"verified"}
	assert.True(t, sameValue(domains(nil), domains(map[string]interface{}{"verified": false}), true, keys))
	assert.False(t, sameValue(domains(nil), domains(map[string]interface{}{"verified": true}), true, keys), "not the zero value")
	assert.False(t, sameValue(domains(nil), domains(map[string]interface{}{"other": false}), true, keys), "a key with no rule")
	assert.False(t, sameValue(domains(nil), domains(map[string]interface{}{"verified": false}), true, nil), "no rule")
}

// TestAlreadySatisfied_ServerDefaultRuleIsFromTheRegistry: the registry has
// the rule for the domains of an organization, and no rule for the
// attributes of a client.
func TestAlreadySatisfied_ServerDefaultRuleIsFromTheRegistry(t *testing.T) {
	s := testService(t)
	organization := func(domain map[string]interface{}) Resource {
		return Resource{Type: "organization", Realm: "demo", Data: map[string]interface{}{"name": "acme", "domains": []interface{}{domain}}}
	}
	assert.True(t, s.alreadySatisfied(organization(map[string]interface{}{"name": "acme.test"}), organization(map[string]interface{}{"name": "acme.test", "verified": false})))
	assert.False(t, s.alreadySatisfied(organization(map[string]interface{}{"name": "acme.test"}), organization(map[string]interface{}{"name": "acme.test", "verified": true})))

	client := func(attributes map[string]interface{}) Resource {
		return Resource{Type: "client", Realm: "demo", Data: map[string]interface{}{"clientId": "app", "attributes": attributes}}
	}
	assert.False(t, s.alreadySatisfied(client(map[string]interface{}{"a": "1"}), client(map[string]interface{}{"a": "1", "use.refresh.tokens": "false"})),
		"a zero value that only the server has, with no rule, is a difference")
}
