package internal

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
)

type audit0088Generator struct {
	original, replacement string
}

func (g audit0088Generator) GenerateBundle(spec *kcapi.Spec, options Options) (generatedBundle, error) {
	// Replace the source after the service loads it, before native generation.
	if err := os.Rename(g.replacement, g.original); err != nil {
		return generatedBundle{}, err
	}
	return nativeGenerator{}.GenerateBundle(spec, options)
}

func TestAudit0088GenerateUsesLoadedSpec(t *testing.T) {
	options := Options{Realm: "demo"}

	t.Run("replaced", func(t *testing.T) {
		const original = `openapi: 3.0.3
info: {title: Realms, version: "1"}
paths:
  /realms:
    get:
      responses:
        "200": {description: OK}
  /realms/{realm}:
    get:
      parameters: [{name: realm, in: path, required: true, schema: {type: string}}]
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema: {$ref: "#/components/schemas/RealmRepresentation"}
components:
  schemas:
    RealmRepresentation:
      type: object
      required: [defaultLocale]
      properties:
        realm: {type: string}
        defaultLocale: {type: string, enum: [en]}
`
		replacement := strings.Replace(original, "[en]", "[fr]", 1) + "    Extra: {type: object}"
		dir := t.TempDir()
		path := filepath.Join(dir, "spec.yaml")
		next := filepath.Join(dir, "next.yaml")
		require.NoError(t, os.WriteFile(path, []byte(original), 0o600))
		require.NoError(t, os.WriteFile(next, []byte(replacement), 0o600))

		service := &Service{generator: audit0088Generator{original: path, replacement: next}}
		first, err := service.Generate(path, options)
		require.NoError(t, err)
		assert.Equal(t, 1, first.Summary.SchemaCount)
		require.Len(t, first.Resources, 1)
		assert.Equal(t, "en", first.Resources[0].Data["defaultLocale"], "realm must use the same spec as the summary")

		second, err := New().Generate(path, options)
		require.NoError(t, err)
		assert.Equal(t, 2, second.Summary.SchemaCount)
		require.Len(t, second.Resources, 1)
		assert.Equal(t, "fr", second.Resources[0].Data["defaultLocale"])
	})

	t.Run("missing", func(t *testing.T) {
		dir := t.TempDir()
		fake := &fakeGenerator{}
		service := &Service{generator: fake}
		result, err := service.Generate(filepath.Join(dir, "missing.yaml"), options)
		require.ErrorIs(t, err, os.ErrNotExist)
		assert.Zero(t, fake.seen)
		assert.Zero(t, result)
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		assert.Empty(t, entries)
	})
}
