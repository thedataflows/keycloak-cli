package internal

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAuditConcurrentTokenRenewal(t *testing.T) {
	t.Chdir(t.TempDir())
	token := func(exp time.Time) string {
		claims := jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(exp)}
		raw, err := jwt.NewWithClaims(jwt.SigningMethodNone, claims).SignedString(jwt.UnsafeAllowNoneSignatureType)
		require.NoError(t, err)
		return raw
	}
	expired, fresh := token(time.Now().Add(-time.Hour)), token(time.Now().Add(time.Hour))
	t.Setenv("KEYCLOAK_ACCESS_TOKEN", expired)
	t.Setenv("KEYCLOAK_REFRESH_TOKEN", "old")
	original := "KEEP=setting\nKEYCLOAK_ACCESS_TOKEN=" + expired + "\nKEYCLOAK_REFRESH_TOKEN=old\n"
	require.NoError(t, os.WriteFile(".env", []byte(original), 0o644))
	reader, err := os.Open(".env")
	require.NoError(t, err)
	defer reader.Close()

	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, "old", r.FormValue("refresh_token"))
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"access_token":%q,"refresh_token":"new","token_type":"Bearer"}`, fresh)
	}))
	defer server.Close()

	start := make(chan struct{})
	var requests sync.WaitGroup
	for range 2 {
		requests.Go(func() {
			<-start
			got, err := New().AccessToken(t.Context(), server.URL, expired, "old")
			assert.NoError(t, err)
			assert.Equal(t, fresh, got)
		})
	}
	close(start)
	requests.Wait()
	assert.Equal(t, int32(1), calls.Load())

	// A reader that opened the old file must still see the complete original.
	snapshot, err := io.ReadAll(reader)
	require.NoError(t, err)
	assert.Equal(t, original, string(snapshot))
	current, err := os.ReadFile(".env")
	require.NoError(t, err)
	assert.Equal(t, "KEEP=setting\nKEYCLOAK_ACCESS_TOKEN="+fresh+"\nKEYCLOAK_REFRESH_TOKEN=new\n", string(current))
	info, err := os.Stat(".env")
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}
