package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/alecthomas/kong"
	"github.com/rs/zerolog/log"
	"github.com/thedataflows/keycloak-cli/pkg/output"
	"github.com/thedataflows/keycloak-cli/pkg/realmgen"
)

const (
	realmFilePrefix         = "realm."
	relationshipsFilePrefix = "relationships."
)

// GenerateCmd generates a complete Keycloak realm configuration with all resources
type GenerateCmd struct {
	Output                  string `short:"o" help:"Output file or directory (ends with / for directory)"`
	Format                  string `short:"f" default:"json" enum:"json,yaml,toml" help:"Output format"`
	Realm                   string `short:"r" help:"Name of the realm to generate" default:"test-realm"`
	WithUsers               int    `help:"Number of users to generate" default:"1"`
	WithClients             int    `help:"Number of clients to generate" default:"1"`
	WithRoles               int    `help:"Number of roles to generate" default:"1"`
	WithGroups              int    `help:"Number of groups to generate" default:"1"`
	WithOrganizations       int    `help:"Number of organizations to generate" default:"1"`
	WithIdentityProviders   int    `help:"Number of identity providers to generate" default:"1"`
	WithClientScopes        int    `help:"Number of client scopes to generate" default:"1"`
	WithAuthenticationFlows int    `help:"Number of authentication flows to generate" default:"1"`
	WithPasswordPolicies    int    `help:"Number of password policies to generate" default:"1"`
	WithSecurityDefenses    int    `help:"Generate security defenses configuration" default:"1"`
	Summary                 bool   `help:"Generate summary" default:"false"`
	Overwrite               bool   `help:"Overwrite existing files" default:"false" env:"-"`
}

// Validate validates the command options
func (c *GenerateCmd) Validate() error {
	return realmgen.ValidateOptions(c.realmgenOptions())
}

// Run executes the generate command
func (c *GenerateCmd) Run(_ *kong.Context, cli *CLI) error {
	options := c.realmgenOptions()

	service := realmgen.New()
	result, err := service.Generate(cli.SpecPath, options)
	if err != nil {
		return err
	}

	outPath := strings.TrimSpace(c.Output)
	var payload any = result.Resources
	if c.Format == "toml" {
		payload = fetchOutputPayload(result.Resources, nil)
	}
	switch {
	case outPath == "":
		if len(result.Relationships) > 0 {
			payload = fetchOutputPayload(result.Resources, result.Relationships)
		}
		if err := output.WritePayload(os.Stdout, payload, c.Format); err != nil {
			return err
		}
	case isDirTarget(outPath):
		if err := os.MkdirAll(outPath, 0o755); err != nil {
			return fmt.Errorf("create output directory: %w", err)
		}
		if err := c.checkDirectory(outPath, len(result.Relationships) > 0); err != nil {
			return err
		}
		realmPath := filepath.Join(outPath, realmFilePrefix+c.Format)
		if err := c.writeFile(realmPath, payload); err != nil {
			return err
		}
		log.Logger.Info().Str("pkg", PKG_CMD).Msgf("generated realm: %s", realmPath)

		if len(result.Relationships) > 0 {
			relPath := filepath.Join(outPath, relationshipsFilePrefix+c.Format)
			if err := c.writeFile(relPath, fetchOutputPayload(nil, result.Relationships)); err != nil {
				return err
			}
			log.Logger.Info().Str("pkg", PKG_CMD).Msgf("generated relationships: %s", relPath)
		}
	default:
		if err := c.writeFile(outPath, payload); err != nil {
			return err
		}
		log.Logger.Info().Str("pkg", PKG_CMD).Msgf("generated realm: %s", outPath)
	}

	if c.Summary {
		summaryJSON, err := json.MarshalIndent(result.Summary, "", "  ")
		if err != nil {
			return fmt.Errorf("marshal summary: %w", err)
		}
		log.Logger.Info().Str("pkg", PKG_CMD).Msgf("generated summary: %s", summaryJSON)
	}

	log.Logger.Info().Str("pkg", PKG_CMD).Msgf("generated %d resources for realm '%s'", len(result.Resources), c.Realm)
	return nil
}

// Check both outputs before replacing either. Directory uploads read every format.
func (c *GenerateCmd) checkDirectory(dir string, hasRelationships bool) error {
	for _, format := range []string{"json", "yaml", "toml"} {
		for _, prefix := range []string{realmFilePrefix, relationshipsFilePrefix} {
			path := filepath.Join(dir, prefix+format)
			info, err := os.Stat(path)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			if info.IsDir() || !c.Overwrite || format != c.Format || (prefix == relationshipsFilePrefix && !hasRelationships) {
				return fmt.Errorf("%s already exists; choose an empty output directory", path)
			}
		}
	}
	return nil
}

func (c *GenerateCmd) writeFile(path string, payload interface{}) error {
	if !c.Overwrite {
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("%s already exists (use --overwrite to replace)", path)
		}
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".generate-*")
	if err != nil {
		return fmt.Errorf("create file: %w", err)
	}
	defer os.Remove(file.Name())
	if err := output.WritePayload(file, payload, c.Format); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func (c *GenerateCmd) realmgenOptions() realmgen.Options {
	return realmgen.Options{
		Realm:                   c.Realm,
		WithUsers:               c.WithUsers,
		WithClients:             c.WithClients,
		WithRoles:               c.WithRoles,
		WithGroups:              c.WithGroups,
		WithOrganizations:       c.WithOrganizations,
		WithIdentityProviders:   c.WithIdentityProviders,
		WithClientScopes:        c.WithClientScopes,
		WithAuthenticationFlows: c.WithAuthenticationFlows,
		WithPasswordPolicies:    c.WithPasswordPolicies,
		WithSecurityDefenses:    c.WithSecurityDefenses,
	}
}
