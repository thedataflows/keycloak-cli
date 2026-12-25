package manifest_test

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

type countingTransport struct{ count atomic.Int64 }

func (c *countingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	c.count.Add(1)
	return http.DefaultTransport.RoundTrip(req)
}

// TestNewService_UsesInjectedHTTPClient: each Keycloak request of the service
// goes through the HTTP client of the config.
func TestNewService_UsesInjectedHTTPClient(t *testing.T) {
	server := newFakeKeycloak(t)
	t.Setenv("KEYCLOAK_ACCESS_TOKEN", validAccessToken())
	t.Setenv("KEYCLOAK_REFRESH_TOKEN", "")
	transport := &countingTransport{}
	service, err := manifest.NewService(manifest.Config{
		BaseURL:  server.URL(),
		SpecPath: testutil.KeycloakSpecPath(t),
		Timeout:  time.Second,
		HTTP:     &http.Client{Transport: transport},
	})
	require.NoError(t, err)

	_, err = service.Fetch(context.Background(), manifest.FetchQuery{Resources: "realm"})
	require.NoError(t, err)
	assert.Equal(t, int64(len(server.Requests())), transport.count.Load())
	assert.Positive(t, transport.count.Load())
}
