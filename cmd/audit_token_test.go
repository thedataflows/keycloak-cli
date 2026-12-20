package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAuditAdminTokenRejectsPartialPair(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("ADMIN_ACCESS", "old")
	const original = "KEEP=setting\nADMIN_ACCESS=old\nADMIN_REFRESH=old-refresh\n"
	require.NoError(t, os.WriteFile(".env", []byte(original), 0o600))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"new","refresh_token":"new-refresh"}`))
	}))
	defer server.Close()

	// The invalid second key must not leave the first token published.
	cmd := AdminTokenCmd{Realm: "master", SetEnv: true, AccessTokenEnv: "ADMIN_ACCESS", RefreshTokenEnv: ""}
	require.Error(t, cmd.Run(nil, &CLI{Globals: Globals{KeycloakBaseURL: server.URL}}))
	data, err := os.ReadFile(".env")
	require.NoError(t, err)
	require.Equal(t, original, string(data))
	require.Equal(t, "old", os.Getenv("ADMIN_ACCESS"))
}
