package manifest_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
	"github.com/thedataflows/keycloak-cli/v2/pkg/output"
)

// TestAudit0049UserKeysNamedLikeWriteOnlyFieldsSurvive is the acceptance test
// of ISSUE 0049. A user attribute and a client ID in clientRoles can have the
// name "credentials". They are user keys, not the write-only field of the
// user. The canonical export (JSON and YAML) and the comparison must keep
// them, the raw input must stay as it is, and an apply of these keys alone
// must give no write-only warning and no second update. The real user
// credential, the client secret and identity provider config.clientSecret
// stay out of every export and report. Case 1, 5 and 6 are controls that pass
// before the fix; the cases with the name "credentials" fail before it.
func TestAudit0049UserKeysNamedLikeWriteOnlyFieldsSurvive(t *testing.T) {
	const users = "/admin/realms/demo/users"
	tests := []struct {
		name    string
		kind    string
		data    map[string]any
		want    map[string]any // canonical data of the resource
		labels  []string       // user text that the exports must keep
		secrets []string       // text that no export and no report may have
		replay  bool           // no real credential: apply it two times
	}{
		{
			name: "control: keys with other names", kind: "user", replay: true,
			data:   map[string]any{"username": "alice", "attributes": map[string]any{"department": []any{"engineering"}}, "clientRoles": map[string]any{"app": []any{"reader"}}},
			want:   map[string]any{"username": "alice", "attributes": map[string]any{"department": []any{"engineering"}}, "clientRoles": map[string]any{"app": []any{"reader"}}},
			labels: []string{"engineering", "reader"},
		},
		{
			name: "attribute named credentials", kind: "user", replay: true,
			data:   map[string]any{"username": "alice", "attributes": map[string]any{"credentials": []any{"label-attribute"}}},
			want:   map[string]any{"username": "alice", "attributes": map[string]any{"credentials": []any{"label-attribute"}}},
			labels: []string{"label-attribute"},
		},
		{
			name: "client ID named credentials", kind: "user", replay: true,
			data:   map[string]any{"username": "alice", "clientRoles": map[string]any{"credentials": []any{"label-role"}}},
			want:   map[string]any{"username": "alice", "clientRoles": map[string]any{"credentials": []any{"label-role"}}},
			labels: []string{"label-role"},
		},
		{
			name: "real user credential beside both keys", kind: "user",
			data: map[string]any{
				"username":    "alice",
				"credentials": []any{map[string]any{"type": "password", "value": "secret-user-password"}},
				"attributes":  map[string]any{"credentials": []any{"label-attribute"}},
				"clientRoles": map[string]any{"credentials": []any{"label-role"}},
			},
			want: map[string]any{
				"username":    "alice",
				"attributes":  map[string]any{"credentials": []any{"label-attribute"}},
				"clientRoles": map[string]any{"credentials": []any{"label-role"}},
			},
			labels:  []string{"label-attribute", "label-role"},
			secrets: []string{"secret-user-password"},
		},
		{
			name: "control: client secret", kind: "client",
			data:    map[string]any{"clientId": "app", "secret": "secret-client-value", "clientSecret": "secret-client-other"},
			want:    map[string]any{"clientId": "app"},
			secrets: []string{"secret-client-value", "secret-client-other"},
		},
		{
			name: "control: identity provider config.clientSecret", kind: "identityprovider",
			data:    map[string]any{"alias": "corp", "providerId": "oidc", "config": map[string]any{"clientId": "kc", "clientSecret": "secret-idp-value"}},
			want:    map[string]any{"alias": "corp", "providerId": "oidc", "config": map[string]any{"clientId": "kc"}},
			secrets: []string{"secret-idp-value"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec := bundledSpec(t)
			input := manifest.Resource{Type: tt.kind, Realm: "demo", Data: audit0049Copy(t, tt.data)}
			before := audit0049Copy(t, tt.data)

			// Canonical export: the user keys stay, the real secrets go.
			exported, _ := manifest.NormalizeForApply(spec, []manifest.Resource{input}, nil)
			require.Len(t, exported, 1)
			assert.Equal(t, tt.want, exported[0].Data, "canonical data")
			assert.Equal(t, before, input.Data, "the raw input must not change")
			for _, format := range []string{"json", "yaml"} {
				var text bytes.Buffer
				require.NoError(t, output.WritePayload(&text, exported, format))
				for _, label := range tt.labels {
					assert.Contains(t, text.String(), label, "%s export", format)
				}
				for _, secret := range tt.secrets {
					assert.NotContains(t, text.String(), secret, "%s export", format)
				}
			}

			// Comparison: the same data match. A changed label is a difference,
			// and no report shows a secret. Without a label the actual side is empty.
			same := []manifest.Resource{{Type: tt.kind, Realm: "demo", Data: audit0049Copy(t, tt.data)}}
			assert.True(t, manifest.CompareRoundTrip(spec, []manifest.Resource{input}, nil, same, nil).Match, "same data")
			var actual []manifest.Resource
			if len(tt.labels) > 0 {
				actual = []manifest.Resource{{Type: tt.kind, Realm: "demo", Data: audit0049Drift(t, tt.data, tt.labels)}}
			}
			report := manifest.CompareRoundTrip(spec, []manifest.Resource{input}, nil, actual, nil)
			assert.False(t, report.Match, "a changed label or a missing resource is a difference")
			for _, format := range []string{"json", "yaml", "table"} {
				var text bytes.Buffer
				require.NoError(t, output.WriteComparisonReport(&text, spec, report, format))
				for _, secret := range tt.secrets {
					assert.NotContains(t, text.String(), secret, "%s report", format)
				}
			}

			if !tt.replay {
				return
			}

			// Replay on a server that has the user with no attribute: the first apply
			// is one update with no write-only warning, the second one writes nothing.
			fk := newFakeKeycloak(t)
			gapRealm(t, fk)
			status, _ := fk.Seed("POST", users, map[string]any{"username": "alice"})
			require.Less(t, status, 300)
			service := newServiceForTest(t, fk.URL())
			apply := func() manifest.ApplyReport {
				t.Helper()
				applied, err := service.Apply(t.Context(), []manifest.Resource{{Type: tt.kind, Realm: "demo", Data: audit0049Copy(t, tt.data)}}, nil, manifest.ApplyOptions{})
				require.NoError(t, err)
				require.Empty(t, conformanceFailures(applied))
				require.Len(t, applied.Results, 1)
				return applied
			}

			fk.ResetRequests()
			first := apply()
			assert.Equal(t, map[string]int{"updated": 1}, conformanceActions(first))
			assert.NotContains(t, first.Results[0].Warning, "write-only", "a user key is not a write-only field")
			if writes := fk.Writes(); assert.Len(t, writes, 1, "one update") {
				assert.True(t, strings.HasPrefix(writes[0], "PUT "+users+"/"), writes[0])
			}
			stored := fk.Objects(users)
			require.Len(t, stored, 1)
			for key, value := range tt.want {
				assert.Equal(t, value, stored[0][key], "stored %s", key)
			}

			fk.ResetRequests()
			second := apply()
			assert.Equal(t, map[string]int{"unchanged": 1}, conformanceActions(second))
			assert.Empty(t, second.Results[0].Warning)
			assert.Empty(t, fk.Writes(), "the replay must not write again")
		})
	}
}

// audit0049Copy returns a deep copy of the data, so a case cannot change the
// table or an other step of the case.
func audit0049Copy(t *testing.T, data map[string]any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(data)
	require.NoError(t, err)
	var copied map[string]any
	require.NoError(t, json.Unmarshal(raw, &copied))
	return copied
}

// audit0049Drift returns a deep copy of the data in which each label has a
// changed text.
func audit0049Drift(t *testing.T, data map[string]any, labels []string) map[string]any {
	t.Helper()
	raw, err := json.Marshal(data)
	require.NoError(t, err)
	text := string(raw)
	for _, label := range labels {
		text = strings.ReplaceAll(text, label, label+"-drift")
	}
	var drifted map[string]any
	require.NoError(t, json.Unmarshal([]byte(text), &drifted))
	return drifted
}
