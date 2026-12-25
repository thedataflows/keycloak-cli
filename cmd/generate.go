package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/alecthomas/kong"
	"github.com/rs/zerolog/log"
	"github.com/thedataflows/keycloak-cli/v2/pkg/output"
	"github.com/thedataflows/keycloak-cli/v2/pkg/realmgen"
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
	WithPasswordPolicies    int    `help:"Generate the realm password policy (0 or 1)" default:"1"`
	WithSecurityDefenses    int    `help:"Generate the realm security defenses (0 or 1)" default:"1"`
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
		outPath, err = filepath.EvalSymlinks(outPath)
		if err != nil {
			return fmt.Errorf("resolve output directory: %w", err)
		}
		hasRelationships := len(result.Relationships) > 0
		if err := c.checkDirectory(outPath, hasRelationships); err != nil {
			return err
		}
		realmPath := filepath.Join(outPath, realmFilePrefix+c.Format)
		relPath := filepath.Join(outPath, relationshipsFilePrefix+c.Format)
		if hasRelationships {
			relationships := fetchOutputPayload(nil, result.Relationships)
			err = output.PublishPair(realmPath, relPath, c.Overwrite, c.payloadWriter(payload), c.payloadWriter(relationships))
		} else {
			err = c.writeFile(realmPath, payload)
		}
		if err != nil {
			return err
		}
		log.Logger.Info().Str("pkg", PKG_CMD).Msgf("generated realm: %s", realmPath)
		if hasRelationships {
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
			info, err := os.Lstat(path)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() || !c.Overwrite || format != c.Format || (prefix == relationshipsFilePrefix && !hasRelationships) {
				return fmt.Errorf("%s already exists; choose an empty output directory", path)
			}
		}
	}
	return nil
}

func (c *GenerateCmd) payloadWriter(payload any) func(io.Writer) error {
	return func(w io.Writer) error {
		return output.WritePayload(w, payload, c.Format)
	}
}

func (c *GenerateCmd) writeFile(path string, payload interface{}) error {
	err := output.PublishPrivateFile(path, c.Overwrite, c.payloadWriter(payload))
	if !c.Overwrite && errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s already exists (use --overwrite to replace): %w", path, err)
	}
	return err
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
