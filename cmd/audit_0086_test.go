package cmd

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
)

// audit0086Server counts every request that reaches a fake Keycloak server.
// Commands in these cases must not reach it.
func audit0086Server(t *testing.T) (string, func() int) {
	t.Helper()
	var mu sync.Mutex
	count := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		count++
		mu.Unlock()
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)
	return server.URL, func() int {
		mu.Lock()
		defer mu.Unlock()
		return count
	}
}

// TestAudit0086SpecIsRequiredOnlyByCommandsThatUseIt runs the built binary in an
// empty directory with an empty environment. The standalone version command
// needs no specification. Commands that read the specification must report the
// missing path before any request starts. Help must work in both cases.
func TestAudit0086SpecIsRequiredOnlyByCommandsThatUseIt(t *testing.T) {
	spec := testutil.KeycloakSpecPath(t)
	versionLine := regexp.MustCompile(`^keycloak-cli \S+\n$`)
	missingSpec := regexp.MustCompile(`(?i)spec[-_ ]path`)

	tests := []struct {
		name   string
		args   []string // the base URL flag is added before them
		wantOK bool
		check  func(t *testing.T, out string)
	}{
		// Positive controls: these pass on the current parser.
		{name: "version-with-spec-prints-name-and-version", args: []string{"--spec-path", spec, "version"}, wantOK: true,
			check: func(t *testing.T, out string) { assert.Regexp(t, versionLine, out) }},
		{name: "fetch-without-spec-reports-missing-path", args: []string{"fetch", "--realm", "demo"},
			check: func(t *testing.T, out string) { assert.Regexp(t, missingSpec, out) }},
		{name: "invoke-without-spec-reports-missing-path", args: []string{"invoke", "--list", "no-such-operation"},
			check: func(t *testing.T, out string) { assert.Regexp(t, missingSpec, out) }},
		{name: "root-help-without-spec", args: []string{"--help"}, wantOK: true,
			check: func(t *testing.T, out string) { assert.Contains(t, out, "Usage:") }},
		{name: "fetch-help-without-spec", args: []string{"fetch", "--help"}, wantOK: true,
			check: func(t *testing.T, out string) { assert.Contains(t, out, "Usage:") }},

		// RED on the current parser: the global required flag stops the command
		// before the version special case runs.
		{name: "version-without-spec-prints-name-and-version", args: []string{"version"}, wantOK: true,
			check: func(t *testing.T, out string) {
				assert.Regexp(t, versionLine, out)
				assert.NotRegexp(t, missingSpec, out)
			}},
		{name: "version-help-without-spec", args: []string{"version", "--help"}, wantOK: true,
			check: func(t *testing.T, out string) {
				assert.Contains(t, out, "Usage:")
				assert.NotRegexp(t, missingSpec, out)
			}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			url, hits := audit0086Server(t)
			args := append([]string{"--timeout", "2s", "--keycloak-base-url", url}, tt.args...)

			out, err := runBinary(t, t.TempDir(), []string{}, args...)

			if tt.wantOK {
				require.NoError(t, err, out)
			} else {
				require.Error(t, err, out)
			}
			tt.check(t, out)
			assert.Zero(t, hits(), "no request may reach the fake server")
		})
	}
}
