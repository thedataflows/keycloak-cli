package manifest_test

import (
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// TestAudit0071CompareOverlappingDuplicates pins issue 0071: components that
// share one key (type, parent, name) pair one to one, so a broad expected
// object must not use the only actual object that a narrow one needs.
func TestAudit0071CompareOverlappingDuplicates(t *testing.T) {
	type fields = map[string]any
	steps := func(items ...any) []any { return items }
	// ldapA and ldapB share providerId; only subType (and sometimes steps) tell them apart.
	ldapA := fields{"providerId": "ldap", "subType": "a"}
	ldapB := fields{"providerId": "ldap", "subType": "b"}
	ordered := func(base fields, order ...any) fields {
		merged := maps.Clone(base)
		merged["steps"] = steps(order...)
		return merged
	}

	for _, tc := range []struct {
		name             string
		expected, actual []fields
		match            bool
		// diffs counts missing plus mismatched resources when match is false.
		diffs int
		// unexpected is the exact count of unexpected resources; -1 does not check it.
		unexpected int
	}{
		// Both orders: the narrow object needs the first, or the second, actual object.
		{name: "original_pair_broad_takes_a", expected: []fields{{"providerId": "ldap"}, {"subType": "a"}}, actual: []fields{ldapA, ldapB}, match: true},
		{name: "original_pair_narrow_needs_b", expected: []fields{{"providerId": "ldap"}, {"subType": "b"}}, actual: []fields{ldapA, ldapB}, match: true},
		{name: "narrow_sorts_before_broad", expected: []fields{{"providerId": "ldap"}, ldapA}, actual: []fields{ldapA, ldapB}, match: true},
		{name: "broad_with_two_narrow", expected: []fields{{"providerId": "ldap"}, {"subType": "a"}, {"subType": "b"}}, actual: []fields{ldapA, ldapB, {"providerId": "ldap", "subType": "c"}}, match: true},
		{name: "unique_actual_has_extra_fields", expected: []fields{{"providerId": "ldap"}}, actual: []fields{ldapA}, match: true},
		// Ordered fields keep their order, and still pick the pairing.
		{name: "ordered_list_with_reassignment", expected: []fields{ordered(fields{"providerId": "ldap"}, "x", "y"), {"subType": "a"}}, actual: []fields{ordered(ldapA, "x", "y"), ordered(ldapB, "x", "y")}, match: true},
		{name: "ordered_list_selects_the_pair", expected: []fields{ordered(fields{"providerId": "ldap"}, "x", "y"), {"subType": "a"}}, actual: []fields{ordered(ldapA, "y", "x"), ordered(ldapB, "x", "y")}, match: true},
		// Pairs that cannot exist must still fail.
		{name: "extra_copy", expected: []fields{{"providerId": "ldap"}}, actual: []fields{ldapA, ldapB}, diffs: 0, unexpected: 1},
		{name: "missing_copy", expected: []fields{{"providerId": "ldap"}, {"subType": "a"}}, actual: []fields{ldapA}, diffs: 1, unexpected: 0},
		{name: "impossible_value", expected: []fields{{"providerId": "ldap"}, {"subType": "c"}}, actual: []fields{ldapA, ldapB}, diffs: 1, unexpected: -1},
		{name: "two_need_the_same_object", expected: []fields{{"subType": "a"}, {"subType": "a"}}, actual: []fields{ldapA, ldapB}, diffs: 1, unexpected: -1},
		{name: "ordered_list_blocks_pairing", expected: []fields{ordered(fields{"providerId": "ldap"}, "x", "y"), {"subType": "a"}}, actual: []fields{ordered(ldapA, "x", "y"), ordered(ldapB, "y", "x")}, diffs: 1, unexpected: -1},
		{name: "ordered_list_wrong_order_for_all", expected: []fields{ordered(fields{"providerId": "ldap"}, "x", "y"), {"subType": "a"}}, actual: []fields{ordered(ldapA, "y", "x"), ordered(ldapB, "y", "x")}, diffs: 1, unexpected: -1},
	} {
		resources := func(items []fields, reversed bool) []manifest.Resource {
			list := make([]manifest.Resource, 0, len(items))
			for _, item := range items {
				data := maps.Clone(item)
				data["name"] = "directory"
				list = append(list, manifest.Resource{Type: "component", Realm: "demo", Data: data})
			}
			if reversed {
				slices.Reverse(list)
			}
			return list
		}
		for _, expectedReversed := range []bool{false, true} {
			for _, actualReversed := range []bool{false, true} {
				name := tc.name
				if expectedReversed {
					name += "/expected_reversed"
				}
				if actualReversed {
					name += "/actual_reversed"
				}
				t.Run(name, func(t *testing.T) {
					report := manifest.CompareRoundTrip(bundledSpec(t), resources(tc.expected, expectedReversed), nil, resources(tc.actual, actualReversed), nil)
					if tc.match {
						assert.True(t, report.Match, "a one-to-one pairing exists: %+v", report)
						assert.Empty(t, report.MissingResources)
						assert.Empty(t, report.MismatchedResources)
						assert.Empty(t, report.UnexpectedResources)
						return
					}
					assert.False(t, report.Match, "no one-to-one pairing exists: %+v", report)
					assert.Equal(t, tc.diffs, len(report.MissingResources)+len(report.MismatchedResources), "%+v", report)
					if tc.unexpected >= 0 {
						assert.Len(t, report.UnexpectedResources, tc.unexpected, "%+v", report)
					}
				})
			}
		}
	}
}
