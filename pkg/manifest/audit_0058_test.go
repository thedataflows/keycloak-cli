package manifest_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestAudit0058ApplyRejectsOversizedLookups(t *testing.T) {
	const users = "/admin/realms/demo/users"
	const limit = 10 << 20
	chunk := bytes.Repeat([]byte(" "), 64<<10)

	for _, tc := range []struct {
		name            string
		item, oversized bool
	}{
		{"valid_item", true, false},
		{"oversized_item", true, true},
		{"valid_page", false, false},
		{"oversized_page", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fk := newFakeKeycloak(t)
			gapRealm(t, fk)
			alice := manifest.Resource{Type: "user", Realm: "demo", Data: map[string]any{"username": "alice", "enabled": true}}
			path, prefix, wantWrite := users, `[]`, "POST "+users
			if tc.item {
				status, id := fk.Seed(http.MethodPost, users, map[string]any{"username": "alice"})
				require.Equal(t, http.StatusCreated, status)
				alice.Data["id"] = id
				path = users + "/" + id
				prefix = `{"id":"` + id + `","username":"alice","enabled":false}`
				wantWrite = "PUT " + path
			}

			var hit atomic.Bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != path || hit.Swap(true) {
					fk.serve(w, r)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				if _, err := w.Write([]byte(prefix)); err != nil || !tc.oversized {
					return
				}
				// Complete JSON is still too large with one byte of excess whitespace.
				for left := limit + 1 - len(prefix); left > 0; left -= len(chunk) {
					if _, err := w.Write(chunk[:min(left, len(chunk))]); err != nil {
						return
					}
				}
			}))
			defer server.Close()

			svc := newServiceForTest(t, server.URL)
			report, err := svc.Apply(t.Context(), []manifest.Resource{alice}, nil, manifest.ApplyOptions{})
			require.True(t, hit.Load(), "expected GET %s", path)
			if !tc.oversized {
				require.NoError(t, err)
				assert.Zero(t, report.Failed)
				assert.Equal(t, []string{wantWrite}, fk.Writes())
				return
			}

			assert.Empty(t, fk.Writes(), "no write may follow a failed lookup")
			assert.Error(t, err)
			assert.Equal(t, 1, report.Failed)
			require.Equal(t, 1, len(report.Results))
			result := report.Results[0]
			assert.Equal(t, "failed", result.Action)
			if !strings.Contains(result.Error, "lookup") || !strings.Contains(result.Error, "exceeds") {
				t.Errorf("expected lookup size error, got %.256q", result.Error)
			}
		})
	}
}
