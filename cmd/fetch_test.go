package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/alecthomas/kong"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsDirTarget(t *testing.T) {
	tmp := t.TempDir()
	filePath := filepath.Join(tmp, "file.txt")
	assert.NoError(t, os.WriteFile(filePath, []byte("x"), 0o644))

	tests := []struct {
		name     string
		path     string
		expected bool
	}{
		{"empty string", "", false},
		{"plain file", filePath, false},
		{"existing dir", tmp, true},
		{"trailing slash", tmp + "/", true},
		{"trailing backslash on non-windows", "out\\", false},
		{"nonexistent path", filepath.Join(tmp, "nope"), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, isDirTarget(tt.path))
		})
	}
}

func TestFetchCmdFullRepresentationFlag(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want bool
	}{
		{
			name: "flag absent keeps brief representation",
			args: []string{"fetch", "group"},
			want: false,
		},
		{
			name: "flag requests full representation",
			args: []string{"fetch", "--full-representation", "group"},
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cli CLI
			parser, err := kong.New(&cli, kong.Name("keycloak-cli"), kong.Exit(func(int) {}))
			require.NoError(t, err)

			// SpecPath is required; parsing never loads it, so any value works.
			args := append([]string{"--spec-path", "spec.json"}, tt.args...)
			_, err = parser.Parse(args)
			require.NoError(t, err)

			assert.Equal(t, tt.want, cli.Fetch.FullRepresentation)
		})
	}
}

func TestFetchCmdRun_ServerFailureReturnsErrorAfterOutput(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	outputPath := filepath.Join(t.TempDir(), "out.json")
	cmd := &FetchCmd{Realm: "demo", Resources: "user", Format: "json", Depth: 1, Output: outputPath}

	err := cmd.Run(nil, testCLI(t, server.URL))

	require.Error(t, err)
	assert.FileExists(t, outputPath)
}

func TestFetchCmdRun_NotFoundOnlyIsNotAnError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	cmd := &FetchCmd{Realm: "demo", Resources: "user", Format: "json", Depth: 1, Output: filepath.Join(t.TempDir(), "out.json")}

	require.NoError(t, cmd.Run(nil, testCLI(t, server.URL)))
}
