package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/alecthomas/kong"
	"github.com/rs/zerolog/log"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
	"github.com/thedataflows/keycloak-cli/v2/pkg/output"
)

// UploadCmd uploads objects to Keycloak
type UploadCmd struct {
	InputFiles      []string `arg:"" help:"Input JSON/YAML files to upload"`
	DryRun          bool     `help:"Show what would be uploaded without actually doing it" default:"false" env:"-"`
	ContinueOnError bool     `help:"Continue uploading other resources if one fails" default:"false"`
	Format          string   `short:"f" default:"table" enum:"table,json,yaml" help:"Output format"`
	Output          string   `short:"o" help:"Output file for upload results"`
	Force           bool     `help:"Force overwrite of output file" default:"false" env:"-"`
	Delete          bool     `help:"Delete resources regardless if they are marked for deletion or not" default:"false" env:"-"`
	Reconcile       bool     `help:"Remove relationships that exist in Keycloak but are not listed in the manifest" default:"false" env:"-"`
}

func (c *UploadCmd) Run(ctx *kong.Context, cli *CLI) error {
	if len(c.InputFiles) == 0 {
		return fmt.Errorf("at least one input file or directory required")
	}

	specClient, err := cli.adminClient()
	if err != nil {
		return err
	}

	loaded, err := manifest.LoadPaths(specClient.Spec(), c.InputFiles)
	if err != nil {
		return err
	}

	if err := output.CheckDestination(c.Output, c.Force); err != nil {
		return err
	}

	// Start requests only after the report writer is open. An apply error
	// must not stop publication of the available results.
	var applyErr error
	outputErr := publishOutput(c.Output, c.Force, func(w io.Writer) error {
		report, err := specClient.Apply(context.Background(), loaded.Resources, loaded.Relationships, manifest.ApplyOptions{
			DryRun:          c.DryRun,
			Delete:          c.Delete,
			ContinueOnError: c.ContinueOnError,
			Reconcile:       c.Reconcile,
		})
		applyErr = err
		if err == nil {
			total := countApplied(report.Results)
			log.Logger.Info().Str("pkg", PKG_CMD).Msgf("uploaded %d resources (%d failed)", total, report.Failed)
			if report.Failed > 0 {
				applyErr = fmt.Errorf("upload failed for %d of %d resources%s", report.Failed, total, failureDetails(report.Results))
			}
		}
		return output.WriteApplyResults(w, report.Results, c.Format)
	})
	return errors.Join(applyErr, outputErr)
}

// countApplied returns the number of results that are an object or a
// relationship. A warning result is a note, not a resource.
func countApplied(results []manifest.ApplyResult) int {
	total := 0
	for _, result := range results {
		if result.Action != "warning" {
			total++
		}
	}
	return total
}

// failureDetails lists the status and cause of each failed result, one per
// line, so a continued upload keeps the errors that it did not return.
func failureDetails(results []manifest.ApplyResult) string {
	var details strings.Builder
	for _, result := range results {
		if result.Action == "failed" || result.Status >= 400 {
			fmt.Fprintf(&details, "\n%s %s: status %d: %s", result.Resource, result.Name, result.Status, result.Error)
		}
	}
	return details.String()
}

func publishOutput(path string, force bool, write func(io.Writer) error) error {
	if strings.TrimSpace(path) == "" {
		return write(os.Stdout)
	}
	return output.PublishFile(path, force, write)
}
