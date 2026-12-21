package internal

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAudit0063RenewedProcessPairScope(t *testing.T) {
	for _, tc := range []struct {
		name, realm                   string
		otherServer, override, reject bool
	}{
		{name: "same_scope", realm: "X"},
		{name: "other_server", realm: "X", otherServer: true, reject: true},
		{name: "other_realm", realm: "Y", reject: true},
		{name: "process_override", realm: "Y", otherServer: true, override: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, expired := audit0063Fixture(t)
			t.Setenv("KEYCLOAK_BASE_URL", a.URL)
			t.Setenv("KEYCLOAK_REALM", "X")
			// A different file-backed pair forces process-only renewal.
			const filePair = "KEYCLOAK_ACCESS_TOKEN=file-access\nKEYCLOAK_REFRESH_TOKEN=file-refresh\n"
			require.NoError(t, os.WriteFile(".env", []byte(filePair), 0o600))

			var diagnostics strings.Builder
			previous := log.Logger
			log.Logger = zerolog.New(&diagnostics)
			t.Cleanup(func() { log.Logger = previous })

			first, err := New().AccessToken(t.Context(), a.URL, expired, "old")
			require.NoError(t, err)
			access, refresh := os.Getenv("KEYCLOAK_ACCESS_TOKEN"), os.Getenv("KEYCLOAK_REFRESH_TOKEN")
			require.NoError(t, TokenValid(access))
			require.True(t, access == first && refresh == "rotated-A-1", "process pair was not renewed")

			target := a
			if tc.otherServer {
				target = newAudit0063Server(t, "B", "unused")
			}
			t.Setenv("KEYCLOAK_BASE_URL", target.URL)
			t.Setenv("KEYCLOAK_REALM", tc.realm)
			if tc.override {
				access, refresh = audit0063Must(t, time.Now().Add(time.Hour), "override"), "override-refresh"
				t.Setenv("KEYCLOAK_ACCESS_TOKEN", access)
				t.Setenv("KEYCLOAK_REFRESH_TOKEN", refresh)
			}

			got, err := New().AccessToken(t.Context(), target.URL, access, refresh)
			if err != nil {
				diagnostics.WriteString(err.Error())
			}
			if tc.reject {
				assert.True(t, err != nil && got == "", "accepted the renewed A/X pair outside its scope")
			} else {
				assert.True(t, err == nil && got == access, "did not return the valid process token")
			}
			for _, secret := range []string{
				expired, "old", first, "rotated-A-1", access, refresh,
				"fixture-password", "file-access", "file-refresh",
			} {
				assert.False(t, strings.Contains(diagnostics.String(), secret), "credential in diagnostics")
			}
			assert.Len(t, a.snapshot(), 1)
			if tc.otherServer {
				assert.Len(t, target.snapshot(), 0)
			}
			stored, err := os.ReadFile(".env")
			require.NoError(t, err)
			assert.True(t, string(stored) == filePair, "overwrote the file-backed pair")
		})
	}
}
