package manifest_test

import (
	"fmt"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

// TestAudit0076StandaloneRelationshipSelectors checks that the
// relationship selector in --resources has the same effect as
// --relationships true at depths zero and one (issue 0076).
func TestAudit0076StandaloneRelationshipSelectors(t *testing.T) {
	_, service, _, _, _, _ := seedRelationshipKinds(t)
	fetch := func(t *testing.T, query manifest.FetchQuery) manifest.FetchReport {
		t.Helper()
		query.Realm = "demo"
		report, err := service.Fetch(t.Context(), query)
		require.NoError(t, err)
		require.Empty(t, report.Failures)
		return report
	}
	links := func(report manifest.FetchReport) []string {
		out := make([]string, 0, len(report.Relationships))
		for _, link := range report.Relationships {
			out = append(out, link.Kind+" "+link.Method+" "+link.Path+" "+string(link.Data))
		}
		sort.Strings(out)
		return out
	}
	hasMembership := func(t *testing.T, report manifest.FetchReport) {
		t.Helper()
		for _, link := range report.Relationships {
			if link.Kind == "user-group-membership" {
				return
			}
		}
		t.Errorf("no user-group-membership in %d links", len(report.Relationships))
	}

	for _, depth := range []int{0, 1} {
		for _, spelling := range []string{"relationship", "relationships"} {
			t.Run(fmt.Sprintf("explicit %s depth %d", spelling, depth), func(t *testing.T) {
				flagged := fetch(t, manifest.FetchQuery{Resources: spelling, Depth: depth, IncludeRelationships: true})
				hasMembership(t, flagged) // positive control: the flag path works
				selected := fetch(t, manifest.FetchQuery{Resources: spelling, Depth: depth})
				hasMembership(t, selected)
				assert.Equal(t, links(flagged), links(selected), "selector without the flag must match the flag")
			})
		}
		t.Run(fmt.Sprintf("mixed user,relationships depth %d", depth), func(t *testing.T) {
			flagged := fetch(t, manifest.FetchQuery{Resources: "user", Depth: depth, IncludeRelationships: true})
			hasMembership(t, flagged) // positive control
			plain := fetch(t, manifest.FetchQuery{Resources: "user", Depth: depth})
			assert.Empty(t, plain.Relationships, "negative control: no selector and no flag")
			mixed := fetch(t, manifest.FetchQuery{Resources: "user,relationships", Depth: depth})
			hasMembership(t, mixed)
			assert.Equal(t, links(flagged), links(mixed), "mixed selector must have the scope of a user selection with the flag")
		})
		t.Run(fmt.Sprintf("empty owner selection depth %d", depth), func(t *testing.T) {
			for _, query := range []manifest.FetchQuery{
				{Resources: "user,relationships", Depth: depth, Filter: "nobody"},
				{Resources: "user", Depth: depth, Filter: "nobody", IncludeRelationships: true},
			} {
				report := fetch(t, query)
				assert.Empty(t, report.Resources, "%+v", query)
				assert.Empty(t, report.Relationships, "%+v", query)
			}
		})
	}
}
