package internal

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"
)

// Issue 0047: saving the token pair must keep every other line of the env file
// byte for byte, whatever mix of LF and CRLF endings the file has. Both writers
// that publish the pair use saveEnv: SetEnvTokens and the renewal in AccessToken.
//
// A replaced token line keeps the ending it had. Uniform LF and uniform CRLF
// files with a final newline already work and are the positive controls.
func TestAudit0047PreserveUnrelatedSettingsWhenSavingTokens(t *testing.T) {
	const accessKey, refreshKey = "KEYCLOAK_ACCESS_TOKEN", "KEYCLOAK_REFRESH_TOKEN"

	signed := func(exp time.Time) string {
		claims := jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(exp)}
		raw, err := jwt.NewWithClaims(jwt.SigningMethodNone, claims).SignedString(jwt.UnsafeAllowNoneSignatureType)
		require.NoError(t, err)
		return raw
	}
	expired, fresh := signed(time.Now().Add(-time.Hour)), signed(time.Now().Add(time.Hour))
	const oldRefresh, newRefresh = "old-refresh", "new-refresh"
	fill := strings.NewReplacer(
		"{OLD_ACCESS}", expired, "{OLD_REFRESH}", oldRefresh,
		"{NEW_ACCESS}", fresh, "{NEW_REFRESH}", newRefresh,
	)

	const (
		oldA = accessKey + "={OLD_ACCESS}"
		oldR = refreshKey + "={OLD_REFRESH}"
		newA = accessKey + "={NEW_ACCESS}"
		newR = refreshKey + "={NEW_REFRESH}"
	)

	cases := []struct {
		name          string
		before, after string
		// alsoAllowed is a second correct result where the issue does not say
		// which ending a replaced last line without a newline gets.
		alsoAllowed string
	}{
		{
			name:   "mixed_LF_token_then_CRLF_keep_between",
			before: oldA + "\nKEEP=yes\r\n" + oldR + "\r\n",
			after:  newA + "\nKEEP=yes\r\n" + newR + "\r\n",
		},
		{
			name:   "mixed_unrelated_before_CRLF_tokens_LF",
			before: "BEFORE=1\r\n" + oldA + "\n" + oldR + "\n",
			after:  "BEFORE=1\r\n" + newA + "\n" + newR + "\n",
		},
		{
			name:   "mixed_unrelated_after_with_bare_LF_last_line",
			before: oldA + "\r\n" + oldR + "\r\nAFTER=1\r\nLAST=2\n",
			after:  newA + "\r\n" + newR + "\r\nAFTER=1\r\nLAST=2\n",
		},
		{
			name: "mixed_before_between_after_with_lookalikes_and_blank_lines",
			before: "# note\r\nBEFORE=1\n" + oldA + "\r\nMID=a=b # keep\n\r\n" +
				"KEYCLOAK_ACCESS_TOKEN_BACKUP=keep\r\n" + oldR + "\n" +
				"# KEYCLOAK_REFRESH_TOKEN=commented\r\nAFTER=3\n",
			after: "# note\r\nBEFORE=1\n" + newA + "\r\nMID=a=b # keep\n\r\n" +
				"KEYCLOAK_ACCESS_TOKEN_BACKUP=keep\r\n" + newR + "\n" +
				"# KEYCLOAK_REFRESH_TOKEN=commented\r\nAFTER=3\n",
		},
		{
			name:   "mixed_refresh_before_access",
			before: "KEEP=1\n" + oldR + "\r\nMID=2\r\n" + oldA + "\nAFTER=3\r\n",
			after:  "KEEP=1\n" + newR + "\r\nMID=2\r\n" + newA + "\nAFTER=3\r\n",
		},
		{
			name:   "uniform_LF_before_between_after",
			before: "BEFORE=1\n" + oldA + "\nMID=2\n" + oldR + "\nAFTER=3\n",
			after:  "BEFORE=1\n" + newA + "\nMID=2\n" + newR + "\nAFTER=3\n",
		},
		{
			name:   "uniform_CRLF_before_between_after",
			before: "BEFORE=1\r\n" + oldA + "\r\nMID=2\r\n" + oldR + "\r\nAFTER=3\r\n",
			after:  "BEFORE=1\r\n" + newA + "\r\nMID=2\r\n" + newR + "\r\nAFTER=3\r\n",
		},
		{
			name:   "uniform_LF_no_final_newline_unrelated_last",
			before: oldA + "\n" + oldR + "\nAFTER=3",
			after:  newA + "\n" + newR + "\nAFTER=3",
		},
		{
			name:   "uniform_CRLF_no_final_newline_unrelated_last",
			before: oldA + "\r\n" + oldR + "\r\nAFTER=3",
			after:  newA + "\r\n" + newR + "\r\nAFTER=3",
		},
		{
			name:   "mixed_no_final_newline_unrelated_last",
			before: "BEFORE=1\r\n" + oldA + "\nMID=2\r\n" + oldR + "\nAFTER=3",
			after:  "BEFORE=1\r\n" + newA + "\nMID=2\r\n" + newR + "\nAFTER=3",
		},
		{
			name:        "CRLF_no_final_newline_token_last",
			before:      "KEEP=1\r\n" + oldA + "\r\n" + oldR,
			after:       "KEEP=1\r\n" + newA + "\r\n" + newR,
			alsoAllowed: "KEEP=1\r\n" + newA + "\r\n" + newR + "\r\n",
		},
	}

	writers := []struct {
		name string
		save func(t *testing.T)
	}{
		{
			name: "SetEnvTokens",
			save: func(t *testing.T) {
				require.NoError(t, SetEnvTokens(accessKey, refreshKey, oauth2.Token{AccessToken: fresh, RefreshToken: newRefresh}))
			},
		},
		{
			name: "AccessToken_renewal",
			save: func(t *testing.T) {
				var calls atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					assert.Equal(t, oldRefresh, r.FormValue("refresh_token"))
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprintf(w, `{"access_token":%q,"refresh_token":%q,"token_type":"Bearer"}`, fresh, newRefresh)
				}))
				defer server.Close()

				got, err := New().AccessToken(t.Context(), server.URL, expired, oldRefresh)
				require.NoError(t, err)
				assert.Equal(t, fresh, got)
				assert.Equal(t, int32(1), calls.Load())
			},
		},
	}

	for _, w := range writers {
		t.Run(w.name, func(t *testing.T) {
			for _, c := range cases {
				t.Run(c.name, func(t *testing.T) {
					t.Chdir(t.TempDir())
					t.Setenv(accessKey, expired)
					t.Setenv(refreshKey, oldRefresh)
					t.Setenv("KEYCLOAK_REALM", "")
					original := fill.Replace(c.before)
					require.NoError(t, os.WriteFile(".env", []byte(original), 0o644))
					reader, err := os.Open(".env")
					require.NoError(t, err)
					defer reader.Close()

					w.save(t)

					got, err := os.ReadFile(".env")
					require.NoError(t, err)
					want, alsoAllowed := fill.Replace(c.after), fill.Replace(c.alsoAllowed)
					if c.alsoAllowed == "" || string(got) != alsoAllowed {
						assert.Equal(t, strconv.Quote(want), strconv.Quote(string(got)))
					}

					// Keep the protected file replacement and the pair update.
					snapshot, err := io.ReadAll(reader)
					require.NoError(t, err)
					assert.Equal(t, strconv.Quote(original), strconv.Quote(string(snapshot)), "an open reader keeps the complete old file")
					info, err := os.Stat(".env")
					require.NoError(t, err)
					assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
					assert.Equal(t, fresh, os.Getenv(accessKey))
					assert.Equal(t, newRefresh, os.Getenv(refreshKey))
					entries, err := os.ReadDir(".")
					require.NoError(t, err)
					for _, entry := range entries {
						assert.False(t, strings.HasPrefix(entry.Name(), ".token-"), "temporary file left behind: %s", entry.Name())
					}
				})
			}
		})
	}
}
