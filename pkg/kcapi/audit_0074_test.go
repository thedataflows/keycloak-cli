package kcapi

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAudit0074RemoteSpecDownloads(t *testing.T) {
	for _, tc := range []struct {
		name            string
		timeout, budget time.Duration
	}{
		{"timeout", 50 * time.Millisecond, 50 * time.Millisecond},
		{"default_timeout", 0, 30 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// Route the default transport in memory without supplying Config.HTTP.
				previous := http.DefaultTransport
				t.Cleanup(func() { http.DefaultTransport = previous })
				srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					assert.Equal(t, http.MethodGet, r.Method)
					select {
					case <-r.Context().Done():
					case <-time.After(2 * tc.budget): // Release a client with no deadline.
						w.WriteHeader(http.StatusGatewayTimeout)
					}
				}))
				http.DefaultTransport = srv.Client().Transport

				start := time.Now()
				_, err := New(Config{BaseURL: "http://test", Spec: SpecSource{URL: srv.URL}, Timeout: tc.timeout})
				assert.ErrorIs(t, err, context.DeadlineExceeded)
				assert.Equal(t, tc.budget, time.Since(start))
			})
		})
	}

	t.Run("local_sources", func(t *testing.T) {
		srv := httptest.NewTestServer(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			t.Error("local specification triggered an HTTP request")
		}))
		path := filepath.Join(t.TempDir(), "spec.json")
		require.NoError(t, os.WriteFile(path, []byte(syntheticSpec), 0o600))
		for _, src := range []SpecSource{{Path: path}, {Raw: []byte(syntheticSpec)}} {
			c, err := New(Config{BaseURL: "http://test", Spec: src, HTTP: srv.Client()})
			require.NoError(t, err)
			require.NoError(t, c.Reload(t.Context()))
		}
	})

	const limit = 32 << 20
	const empty = `{"openapi":"3.0.3","info":{"title":"empty","version":"1"},"paths":{}}`
	var size atomic.Int64
	srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := int(size.Load())
		if n == 0 {
			_, _ = io.WriteString(w, syntheticSpec)
			return
		}
		// Stream whitespace so the first 32 MiB alone are also valid JSON.
		_, _ = io.WriteString(w, empty)
		chunk := strings.Repeat(" ", 64<<10)
		for left := n - len(empty); left > 0; left -= len(chunk) {
			if _, err := io.WriteString(w, chunk[:min(left, len(chunk))]); err != nil {
				return
			}
		}
	}))
	cfg := Config{BaseURL: "http://test", Spec: SpecSource{URL: "http://127.0.0.1:0/spec"}, HTTP: srv.Client()}

	t.Run("at_limit", func(t *testing.T) {
		size.Store(limit)
		c, err := New(cfg)
		require.NoError(t, err)
		ops, err := c.Operations(OpFilter{})
		require.NoError(t, err)
		assert.Empty(t, ops)
	})

	t.Run("over_limit", func(t *testing.T) {
		size.Store(limit + 1)
		_, err := New(cfg)
		assert.ErrorContains(t, err, "exceeds")
	})

	t.Run("reload", func(t *testing.T) {
		size.Store(int64(len(empty)))
		c, err := New(cfg)
		require.NoError(t, err)
		initial, err := c.Operations(OpFilter{})
		require.NoError(t, err)
		require.Empty(t, initial)

		size.Store(0)
		require.NoError(t, c.Reload(t.Context()))
		before, err := c.Operations(OpFilter{})
		require.NoError(t, err)
		require.NotEmpty(t, before)

		size.Store(limit + 1)
		assert.ErrorContains(t, c.Reload(t.Context()), "exceeds")
		after, err := c.Operations(OpFilter{})
		require.NoError(t, err)
		assert.ElementsMatch(t, before, after)
	})
}
