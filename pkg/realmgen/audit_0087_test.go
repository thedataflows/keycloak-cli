package realmgen_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"github.com/thedataflows/keycloak-cli/v2/pkg/realmgen"
)

func TestAudit0087RealmSettingCounts(t *testing.T) {
	service := realmgen.New()
	specPath := testutil.KeycloakSpecPath(t)
	for _, tc := range []struct {
		name               string
		policies, defenses int
		wantErr            bool
	}{
		{name: "neither"},
		{name: "policy", policies: 1},
		{name: "defense", defenses: 1},
		{name: "both", policies: 1, defenses: 1},
		{name: "two_policies", policies: 2, wantErr: true},
		{name: "two_defenses", defenses: 2, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			options := realmgen.Options{
				Realm:                "demo",
				WithGroups:           2,
				WithPasswordPolicies: tc.policies,
				WithSecurityDefenses: tc.defenses,
			}
			validationErr := realmgen.ValidateOptions(options)
			result, err := service.Generate(specPath, options)
			if tc.wantErr {
				assert.Error(t, validationErr, "ValidateOptions")
				assert.Error(t, err, "Generate")
				assert.Len(t, result.Resources, 0)
				assert.Empty(t, result.Summary.ResourceCounts)
				return
			}
			require.NoError(t, validationErr)
			require.NoError(t, err)

			counts := make(map[string]int)
			realms := 0
			for _, resource := range result.Resources {
				switch resource.Type {
				case "group":
					counts["group"]++
				case "realm":
					realms++
					if policy, ok := resource.Data["passwordPolicy"]; ok {
						assert.NotEmpty(t, policy)
						counts["passwordPolicies"]++
					}
					if protected, ok := resource.Data["bruteForceProtected"]; ok {
						assert.Equal(t, true, protected)
						counts["securityDefenses"]++
					}
				}
			}
			assert.Equal(t, 1, realms)
			assert.Equal(t, 2, counts["group"])
			assert.Equal(t, tc.policies, counts["passwordPolicies"])
			assert.Equal(t, tc.defenses, counts["securityDefenses"])
			assert.Equal(t, counts, result.Summary.ResourceCounts)
		})
	}
}
