package cmd

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/alecthomas/kong"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
	"github.com/thedataflows/keycloak-cli/v2/pkg/output"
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

	loaded, err = selectRealm(svc.Spec(), loaded, realm)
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
	return publishOutput(c.Output, c.Force, func(w io.Writer) error {
		return output.WriteComparisonReport(w, spec, report, c.Format)
	})
}

func (c *CompareCmd) resolveRealm(spec *kcapi.Spec, loaded manifest.LoadResult) (string, error) {
	if strings.TrimSpace(c.Realm) != "" {
		return strings.TrimSpace(c.Realm), nil
	}

	resourceRealms, relationshipRealms, err := inputRealms(spec, loaded)
	if err != nil {
		return "", err
	}
	realms := slices.DeleteFunc(slices.Concat(resourceRealms, relationshipRealms), func(realm string) bool { return realm == "" })
	slices.Sort(realms)
	realms = slices.Compact(realms)
	if len(realms) == 1 {
		return realms[0], nil
	}
	if len(realms) == 0 {
		return "", fmt.Errorf("realm is required")
	}
	return "", fmt.Errorf("multiple realms found in input; use --realm")
}

// selectRealm keeps the input of the realm: the objects and the relationships
// of another realm are not compared with it. An object that names no realm stays.
func selectRealm(spec *kcapi.Spec, loaded manifest.LoadResult, realm string) (manifest.LoadResult, error) {
	resourceRealms, relationshipRealms, err := inputRealms(spec, loaded)
	if err != nil {
		return manifest.LoadResult{}, err
	}
	var selected manifest.LoadResult
	for i, resource := range loaded.Resources {
		if resourceRealms[i] == "" || resourceRealms[i] == realm {
			selected.Resources = append(selected.Resources, resource)
		}
	}
	for i, relationship := range loaded.Relationships {
		if relationshipRealms[i] == "" || relationshipRealms[i] == realm {
			selected.Relationships = append(selected.Relationships, relationship)
		}
	}
	if len(selected.Resources) == 0 && len(selected.Relationships) == 0 {
		return manifest.LoadResult{}, fmt.Errorf("no input for realm %q", realm)
	}
	return selected, nil
}

// inputRealms returns the realm of each resource and of each relationship, in
// the order of the input. The realm is "" when the input names none. Only a
// resource of the root type is named by its name. The realm of a relationship
// is the path value that the validation decodes once.
func inputRealms(spec *kcapi.Spec, loaded manifest.LoadResult) (resources, relationships []string, err error) {
	rootType := spec.RootType()
	for _, resource := range loaded.Resources {
		realm := strings.TrimSpace(resource.Realm)
		if realm == "" && resource.Type == rootType {
			realm = strings.TrimSpace(spec.NameOf(resource))
		}
		resources = append(resources, realm)
	}
	if len(loaded.Relationships) == 0 {
		return resources, nil, nil
	}

	// The validation writes the template and the path parameters: use a copy.
	validated := slices.Clone(loaded.Relationships)
	if err := kcapi.ValidateRelationshipOperations(spec, validated); err != nil {
		return nil, nil, err
	}
	for _, relationship := range validated {
		relationships = append(relationships, strings.TrimSpace(relationship.PathParams[spec.RealmParam()]))
	}
	return resources, relationships, nil
}
