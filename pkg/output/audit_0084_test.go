package output_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
	"github.com/thedataflows/keycloak-cli/v2/pkg/output"
)

var errAudit0084Rejected = errors.New("audit 0084: output stream rejected the write")

// audit0084Writer records every write it is offered, also the rejected ones.
// reject decides per write; a nil reject accepts everything.
type audit0084Writer struct {
	reject   func(chunk string) bool
	attempts []string
	accepted strings.Builder
}

func (w *audit0084Writer) Write(p []byte) (int, error) {
	chunk := string(p)
	w.attempts = append(w.attempts, chunk)
	if w.reject != nil && w.reject(chunk) {
		return 0, errAudit0084Rejected
	}
	return w.accepted.Write(p)
}

func audit0084RejectAll(string) bool { return true }

func audit0084RejectContaining(text string) func(string) bool {
	return func(chunk string) bool { return strings.Contains(chunk, text) }
}

func audit0084Attempted(w *audit0084Writer, text string) bool {
	return strings.Contains(strings.Join(w.attempts, ""), text)
}

func audit0084User(name string) manifest.Resource {
	return manifest.Resource{Type: "user", Realm: "demo", Data: map[string]interface{}{"username": name}}
}

func audit0084Link(group string) manifest.RelationshipOperation {
	return manifest.RelationshipOperation{Kind: "user", Method: "PUT", Path: "demo/users/uid-alice/groups/" + group}
}

// audit0084Report has an entry in each of the five detail sections.
func audit0084Report() manifest.ComparisonReport {
	return manifest.ComparisonReport{
		Match:                   false,
		MissingResources:        []manifest.Resource{audit0084User("missing-user")},
		MismatchedResources:     []manifest.ResourceMismatch{{Expected: audit0084User("expected-user"), Actual: audit0084User("actual-user")}},
		UnexpectedResources:     []manifest.Resource{audit0084User("unexpected-user")},
		MissingRelationships:    []manifest.RelationshipOperation{audit0084Link("missing-group")},
		UnexpectedRelationships: []manifest.RelationshipOperation{audit0084Link("unexpected-group")},
	}
}

var audit0084SectionTitles = []string{
	"Missing Resources",
	"Mismatched Resources",
	"Unexpected Resources",
	"Missing Relationships",
	"Unexpected Relationships",
}

// Issue 0084: a table that the output stream rejects must make the writer
// return the error, and a comparison must print its summary before its details.
func TestAudit0084TableFlushFailuresAndSummaryFirst(t *testing.T) {
	spec := bundledSpec(t)

	t.Run("resource, apply and relationship tables return the write error", func(t *testing.T) {
		resources := []manifest.Resource{audit0084User("alice")}
		results := []manifest.ApplyResult{{Resource: "user", Realm: "demo", Name: "alice", Action: "created", Status: 201}}
		writers := []struct {
			name   string
			write  func(w *audit0084Writer) error
			header string
		}{
			{"resource table", func(w *audit0084Writer) error { return output.WriteResourceTable(w, spec, resources, false) }, "NAME"},
			{"detailed resource table", func(w *audit0084Writer) error { return output.WriteResourceTable(w, spec, resources, true) }, "DETAILS"},
			{"apply results table", func(w *audit0084Writer) error { return output.WriteApplyResults(w, results, "table") }, "RESOURCE"},
			{"relationship table", func(w *audit0084Writer) error {
				return output.WriteRelationshipTable(w, []manifest.RelationshipOperation{audit0084Link("g")})
			}, "KIND"},
		}
		for _, tt := range writers {
			t.Run(tt.name+" rejected", func(t *testing.T) {
				w := &audit0084Writer{reject: audit0084RejectAll}
				require.ErrorIs(t, tt.write(w), errAudit0084Rejected)
				assert.NotEmpty(t, w.attempts, "the table must reach the stream before it can fail")
			})
			t.Run(tt.name+" accepted", func(t *testing.T) {
				w := &audit0084Writer{}
				require.NoError(t, tt.write(w))
				assert.Contains(t, w.accepted.String(), tt.header)
			})
		}
	})

	t.Run("comparison with details prints the summary first", func(t *testing.T) {
		var out bytes.Buffer
		require.NoError(t, output.WriteComparisonReport(&out, spec, audit0084Report(), "table"))
		text := out.String()
		summary := strings.Index(text, "STATUS")
		require.GreaterOrEqual(t, summary, 0, "summary header missing:\n%s", text)
		assert.Contains(t, text, "different")
		previous := summary
		for _, title := range audit0084SectionTitles {
			at := strings.Index(text, title)
			require.GreaterOrEqual(t, at, 0, "section %q missing:\n%s", title, text)
			assert.Greater(t, at, previous, "section %q must follow the summary and the section before it:\n%s", title, text)
			previous = at
		}
	})

	t.Run("comparison without details returns the summary write error", func(t *testing.T) {
		w := &audit0084Writer{reject: audit0084RejectAll}
		require.ErrorIs(t, output.WriteComparisonReport(w, spec, manifest.ComparisonReport{Match: true}, "table"), errAudit0084Rejected)
		assert.NotEmpty(t, w.attempts)

		var out bytes.Buffer
		require.NoError(t, output.WriteComparisonReport(&out, spec, manifest.ComparisonReport{Match: true}, "table"))
		assert.Contains(t, out.String(), "match")
		for _, title := range audit0084SectionTitles {
			assert.NotContains(t, out.String(), title)
		}
	})

	t.Run("a rejected summary stops every later section", func(t *testing.T) {
		w := &audit0084Writer{reject: audit0084RejectAll}
		require.ErrorIs(t, output.WriteComparisonReport(w, spec, audit0084Report(), "table"), errAudit0084Rejected)
		require.NotEmpty(t, w.attempts)
		assert.Contains(t, w.attempts[0], "STATUS", "the first write offered to the stream must be the summary")
		for _, title := range audit0084SectionTitles {
			assert.False(t, audit0084Attempted(w, title), "section %q was written after the summary failed", title)
		}
		assert.Empty(t, w.accepted.String())
	})

	t.Run("a rejected detail section returns the error after the accepted summary", func(t *testing.T) {
		w := &audit0084Writer{reject: audit0084RejectContaining("Mismatched Resources")}
		require.ErrorIs(t, output.WriteComparisonReport(w, spec, audit0084Report(), "table"), errAudit0084Rejected)
		assert.Contains(t, w.accepted.String(), "STATUS", "the summary must reach the stream before the failing section")
		assert.Contains(t, w.accepted.String(), "Missing Resources")
		assert.False(t, audit0084Attempted(w, "Unexpected Resources"), "a section after the failed one was written")
		assert.False(t, audit0084Attempted(w, "Missing Relationships"), "a section after the failed one was written")
	})
}
