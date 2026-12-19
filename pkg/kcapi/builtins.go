package kcapi

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/goccy/go-yaml"
)

// BuiltInResource describes a resource type and the names that should be treated
// as built-in and ignored during round-trip comparison.
type BuiltInResource struct {
	Type  string   `yaml:"type"`
	Names []string `yaml:"names"`
	// Remove takes names out of the table.
	Remove []string `yaml:"remove,omitempty"`
	// DoNotCreate puts the entry in the table of the objects that the server
	// makes, and that an apply does not create.
	DoNotCreate bool `yaml:"doNotCreate,omitempty"`
}

// BuiltInResourcesFile is the top-level shape of a built-in resources YAML file.
type BuiltInResourcesFile struct {
	Resources []BuiltInResource `yaml:"resources"`
}

var defaultBuiltInResourceNames = map[string][]string{
	"client": {"account", "account-console", "admin-cli", "broker", "realm-management", "security-admin-console"},
	"role":   {"offline_access", "uma_authorization", "default-roles-*"},
	"clientscope": {
		"acr", "address", "basic", "email", "microprofile-jwt", "offline_access",
		"organization", "phone", "profile", "role_list", "roles", "saml_organization",
		"service_account", "web-origins",
	},
}

// defaultDoNotCreateNames are the objects that the server makes with their
// parent. A create request for them fails, so an apply does not create them.
var defaultDoNotCreateNames = map[string][]string{
	// The authorization resource of a client with authorization enabled.
	"resource": {"Default Resource"},
}

// The built-in values of the two tables: each install starts from them.
var (
	builtinBuiltInResourceNames = maps.Clone(defaultBuiltInResourceNames)
	builtinDoNotCreateNames     = maps.Clone(defaultDoNotCreateNames)
)

// LoadBuiltInResources reads built-in resource overrides from a YAML file.
func LoadBuiltInResources(path string) ([]BuiltInResource, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read built-in resources: %w", err)
	}

	var file BuiltInResourcesFile
	if err := yaml.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("parse built-in resources: %w", err)
	}
	return file.Resources, nil
}

// applyBuiltInResources merges the override entries into the two tables.
func applyBuiltInResources(builtIns, doNotCreate map[string][]string, overrides []BuiltInResource) error {
	for _, override := range overrides {
		if override.Type == "" {
			return fmt.Errorf("built-in resource override missing required field 'type'")
		}
		table := builtIns
		if override.DoNotCreate {
			table = doNotCreate
		}
		table[override.Type] = patchFieldList(
			table[override.Type],
			override.Names,
			override.Remove,
		)
	}
	return nil
}

// ApplyBuiltInResources merges override entries into the built-in tables in
// use. The tables change in one step, and only when all entries are valid.
func ApplyBuiltInResources(overrides []BuiltInResource) error {
	current := currentKnowledge().ownCopy()
	if err := applyBuiltInResources(current.builtIns, current.doNotCreate, overrides); err != nil {
		return err
	}
	publish(func() { defaultBuiltInResourceNames, defaultDoNotCreateNames = current.builtIns, current.doNotCreate })
	return nil
}

// InstallDefaultBuiltInResources loads built-in resource overrides from the
// directory containing the spec and puts the built-in table in use (it is not
// in use before the first install). It is safe to call when no override file
// exists. Each install starts from the defaults, and the tables in use change
// in one step at the end.
func InstallDefaultBuiltInResources(specPath string) error {
	specDir := filepath.Dir(specPath)
	overridePath := filepath.Join(specDir, "built-in-resources.yaml")

	builtIns, doNotCreate := maps.Clone(builtinBuiltInResourceNames), maps.Clone(builtinDoNotCreateNames)

	overrides, err := LoadBuiltInResources(overridePath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := applyBuiltInResources(builtIns, doNotCreate, overrides); err != nil {
		return err
	}
	publish(func() {
		defaultBuiltInResourceNames, defaultDoNotCreateNames, builtInsInstalled = builtIns, doNotCreate, true
	})
	return nil
}

// builtInsInstalled is true after the first InstallDefaultBuiltInResources.
var builtInsInstalled bool

// DoNotCreate reports whether the server makes the resource, so that an
// apply must not create it.
func (s *Spec) DoNotCreate(resource Resource) bool {
	return s.k().matchesName(s.k().doNotCreate[resource.Type], resource)
}

func matchSimplePattern(value, pattern string) bool {
	if strings.HasSuffix(pattern, "*") {
		return strings.HasPrefix(value, pattern[:len(pattern)-1])
	}
	if strings.HasPrefix(pattern, "*") {
		return strings.HasSuffix(value, pattern[1:])
	}
	return value == pattern
}
