package manifest_test

import "github.com/thedataflows/keycloak-cli/v2/pkg/manifest"

func relationshipKinds(relationships []manifest.RelationshipOperation) []string {
	kinds := make([]string, 0, len(relationships))
	for _, relationship := range relationships {
		kinds = append(kinds, relationship.Kind)
	}
	return kinds
}
