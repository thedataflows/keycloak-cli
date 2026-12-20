package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/alecthomas/kong"
	"github.com/thedataflows/keycloak-cli/pkg/kcapi"
	"github.com/thedataflows/keycloak-cli/pkg/manifest"
	"github.com/thedataflows/keycloak-cli/pkg/output"
)

type CompareCmd struct {
	InputFiles []string `arg:"" help:"Input JSON/YAML files to compare against Keycloak state"`
	Realm      string   `short:"r" help:"Realm to compare. If not provided, infer it from the manifests."`
	Format     string   `short:"f" default:"table" enum:"table,json,yaml" help:"Output format"`
	Output     string   `short:"o" help:"Output file for comparison report"`
	Force      bool     `help:"Force overwrite of output file" default:"false" env:"-"`
}

func (c *CompareCmd) Run(ctx *kong.Context, cli *CLI) error {
	if len(c.InputFiles) == 0 {
		return fmt.Errorf("at least one input file or directory required")
	}

	svc, err := cli.adminClient()
	if err != nil {
		return err
	}

	loaded, err := manifest.LoadPaths(svc.Spec(), c.InputFiles)
	if err != nil {
		return err
	}
	if len(loaded.Resources) == 0 && len(loaded.Relationships) == 0 {
		return fmt.Errorf("no manifests loaded")
	}

	realm, err := c.resolveRealm(svc.Spec(), loaded)
	if err != nil {
		return err
	}

	if err := output.CheckDestination(c.Output, c.Force); err != nil {
		return err
	}

	report, err := svc.Compare(context.Background(), realm, loaded.Resources, loaded.Relationships)
	if err != nil {
		return err
	}
	if err := c.outputReport(svc.Spec(), report); err != nil {
		return err
	}
	if !report.Match {
		return fmt.Errorf("comparison failed")
	}
	return nil
}

func (c *CompareCmd) outputReport(spec *kcapi.Spec, report manifest.ComparisonReport) error {
	dest, shouldClose, err := output.Destination(c.Output, c.Force)
	if err != nil {
		return err
	}
	if shouldClose {
		defer dest.Close()
	}
	return output.WriteComparisonReport(dest, spec, report, c.Format)
}

func (c *CompareCmd) resolveRealm(spec *kcapi.Spec, loaded manifest.LoadResult) (string, error) {
	if strings.TrimSpace(c.Realm) != "" {
		return strings.TrimSpace(c.Realm), nil
	}

	realms := collectUniqueRealms(spec, loaded)
	if len(realms) == 1 {
		return realms[0], nil
	}
	if len(realms) == 0 {
		return "", fmt.Errorf("realm is required")
	}
	return "", fmt.Errorf("multiple realms found in input; use --realm")
}

func collectUniqueRealms(spec *kcapi.Spec, loaded manifest.LoadResult) []string {
	seen := make(map[string]struct{})
	realms := make([]string, 0)
	add := func(realm string) {
		realm = strings.TrimSpace(realm)
		if realm == "" {
			return
		}
		if _, exists := seen[realm]; exists {
			return
		}
		seen[realm] = struct{}{}
		realms = append(realms, realm)
	}

	for _, resource := range loaded.Resources {
		realm := resource.Realm
		if realm == "" {
			realm = spec.NameOf(resource)
		}
		add(realm)
	}
	for _, relationship := range loaded.Relationships {
		parts := strings.Split(strings.TrimPrefix(strings.TrimSpace(relationship.Path), "/"), "/")
		if len(parts) > 0 {
			add(parts[0])
		}
	}
	return realms
}
