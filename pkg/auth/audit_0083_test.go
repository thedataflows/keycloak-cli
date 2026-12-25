package auth_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/auth"
)

// TestAudit0083ClientCredentialsTokenExpiry pins issue 0083: a positive
// expires_in must become an absolute Expiry when the reply is received, and a
// missing or non-positive lifetime must keep the zero-Expiry behavior.
func TestAudit0083ClientCredentialsTokenExpiry(t *testing.T) {
	tests := []struct {
		name          string
		response      map[string]any
		wantTokenType string
		wantExpiry    bool
	}{
		{
			name:          "300 second lifetime sets absolute expiry",
			response:      map[string]any{"access_token": "cc-access-token", "token_type": "Bearer", "expires_in": 300},
			wantTokenType: "Bearer",
			wantExpiry:    true,
		},
		{
			name:          "300 second lifetime keeps token type spelling",
			response:      map[string]any{"access_token": "cc-access-token", "token_type": "bearer", "expires_in": 300},
			wantTokenType: "bearer",
			wantExpiry:    true,
		},
		{
			name:          "missing lifetime keeps zero expiry",
			response:      map[string]any{"access_token": "cc-access-token", "token_type": "Bearer"},
			wantTokenType: "Bearer",
		},
		{
			name:          "zero lifetime keeps zero expiry",
			response:      map[string]any{"access_token": "cc-access-token", "token_type": "Bearer", "expires_in": 0},
			wantTokenType: "Bearer",
		},
		{
			name:          "negative lifetime keeps zero expiry",
			response:      map[string]any{"access_token": "cc-access-token", "token_type": "Bearer", "expires_in": -5},
			wantTokenType: "Bearer",
		},
	}

	service := auth.New()
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, http.MethodPost, r.Method)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				assert.NoError(t, json.NewEncoder(w).Encode(tc.response))
			}))
			defer server.Close()

			started := time.Now()
			token, err := service.ClientCredentialsToken(context.Background(), server.URL, "master", "my-client", "secret")
			finished := time.Now()
			require.NoError(t, err)

			// Unchanged by the fix.
			assert.Equal(t, "cc-access-token", token.AccessToken)
			assert.Equal(t, tc.wantTokenType, token.TokenType)
			assert.Empty(t, token.RefreshToken)

			if !tc.wantExpiry {
				assert.True(t, token.Expiry.IsZero(), "no positive lifetime must leave Expiry zero, got %s", token.Expiry)
				assert.True(t, token.Valid(), "a zero-Expiry token never expires")
				return
			}

			// Absolute expiry is about five minutes after issuance.
			require.False(t, token.Expiry.IsZero(), "expires_in 300 must set an absolute Expiry")
			assert.False(t, token.Expiry.Before(started.Add(295*time.Second)), "Expiry %s is earlier than issuance + 295s", token.Expiry)
			assert.False(t, token.Expiry.After(finished.Add(305*time.Second)), "Expiry %s is later than issuance + 305s", token.Expiry)
			assert.True(t, token.Valid(), "a fresh token is valid")

			// Virtual time: move Expiry back as if the token was issued earlier.
			midLife := token
			midLife.Expiry = token.Expiry.Add(-100 * time.Second)
			assert.True(t, midLife.Valid(), "a token issued 100s ago is still valid")

			expired := token
			expired.Expiry = token.Expiry.Add(-301 * time.Second)
			assert.False(t, expired.Valid(), "a token issued 301s ago is expired")
		})
	}
}
