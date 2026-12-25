package cmd

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
)

// TestAudit0081InvokePreservesResponseBytesAndErrors (ISSUE 0081): the
// invoke command prints a reply that is not JSON byte for byte, also when it
// looks like JSON. A malformed JSON reply prints the received text and
// returns the original typed error. Valid JSON and an empty reply keep their
// current output.
func TestAudit0081InvokePreservesResponseBytesAndErrors(t *testing.T) {
	const localization = "/admin/realms/{realm}/localization/{locale}/{key}"
	tests := []struct {
		name        string
		contentType string
		status      int
		body        string
		want        string
		wantKind    kcapi.ErrorKind // empty: no error
	}{
		{name: "numeric text keeps its bytes", contentType: "text/plain", body: "123", want: "123"},
		{name: "spaced JSON-shaped text keeps its bytes", contentType: "text/plain;charset=UTF-8", body: `{ "a" : 1 }`, want: `{ "a" : 1 }`},
		{name: "JSON-shaped download keeps its bytes", contentType: "application/octet-stream", body: "[1, 2]\n", want: "[1, 2]\n"},
		{name: "malformed JSON prints the text and returns the original error", contentType: "application/json", body: `{"a":`, want: `{"a":`, wantKind: kcapi.KindServer},
		// Controls: current behavior that must stay.
		{name: "plain text keeps its bytes", contentType: "text/plain", body: "Hello: world", want: "Hello: world"},
		{name: "binary download keeps its bytes", contentType: "application/octet-stream", body: "PK\x03\x04\x00\xff", want: "PK\x03\x04\x00\xff"},
		{name: "valid JSON is formatted", contentType: "application/json", body: `{"a":1}`, want: "{\n  \"a\": 1\n}\n"},
		{name: "empty reply prints null", contentType: "application/json", status: http.StatusNoContent, want: "null\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/admin/realms/demo/localization/en/greeting" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", tc.contentType)
				if tc.status != 0 {
					w.WriteHeader(tc.status)
				}
				_, _ = w.Write([]byte(tc.body))
			}))
			t.Cleanup(server.Close)
			cmd := InvokeCmd{Path: localization, Verb: "GET", Realm: "demo", Param: map[string]string{"locale": "en", "key": "greeting"}}

			got, err := audit0081Stdout(t, func() error { return cmd.Run(nil, testCLI(t, server.URL)) })

			assert.Equal(t, tc.want, got, "stdout must match the expected bytes")
			if tc.wantKind == "" {
				require.NoError(t, err)
				return
			}
			var kerr *kcapi.Error
			require.True(t, errors.As(err, &kerr), "the original typed error must be returned, got %v", err)
			assert.Equal(t, tc.wantKind, kerr.Kind)
			assert.ErrorContains(t, err, "not valid JSON")
		})
	}
}

// audit0081Stdout runs fn with os.Stdout sent to a file and returns what fn
// wrote there.
func audit0081Stdout(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	file, err := os.Create(filepath.Join(t.TempDir(), "stdout"))
	require.NoError(t, err)
	saved := os.Stdout
	os.Stdout = file
	t.Cleanup(func() { os.Stdout = saved })
	runErr := fn()
	os.Stdout = saved
	require.NoError(t, file.Close())
	data, err := os.ReadFile(file.Name())
	require.NoError(t, err)
	return string(data), runErr
}
