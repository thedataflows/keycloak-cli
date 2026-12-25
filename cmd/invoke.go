package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/alecthomas/kong"
	"github.com/rs/zerolog/log"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
	"github.com/thedataflows/keycloak-cli/v2/pkg/output"
)

// InvokeCmd performs one generic, spec-driven API call against the loaded
// Keycloak OpenAPI specification, or lists the spec's operations.
type InvokeCmd struct {
	OpID        string            `arg:"" optional:"" help:"OpenAPI operationId to invoke. Only usable with specs that define operationIds; the bundled spec has none, so use --path or --resource with --verb"`
	Realm       string            `short:"r" help:"Realm scope; fills the {realm} path placeholder when the operation's template has one"`
	Param       map[string]string `help:"Path or query parameters as k=v (repeatable); keys matching path placeholders are substituted, the rest must be query parameters the operation declares (array parameter: comma-separated values)"`
	Body        string            `help:"Request body: inline JSON or @file (a JSON string for a text/plain operation, a JSON object for a form operation)"`
	ContentType string            `env:"-" help:"Request content type, for an operation that declares more than one (for example application/yaml: --body is then a JSON string with the text). It must be one that the operation declares"`
	Path        string            `env:"-" help:"Exact spec path template to invoke (e.g. /admin/realms/{realm}/groups/count), combined with --verb; reaches every operation of the spec. --list shows the templates"`
	Resource    string            `help:"Resource path segment to resolve (e.g. users); primary resolution mode, combined with --verb instead of an operationId"`
	Verb        string            `help:"HTTP verb declared in the spec for --path or --resource" default:"GET"`
	List        string            `help:"List the spec's operations whose id, path or summary contain this substring (case-insensitive), print them as JSON and exit"`
}

func (c *InvokeCmd) Run(ctx *kong.Context, cli *CLI) error {
	log.Logger.Info().Str("pkg", PKG_CMD).Msg("Invoke API operation")

	client, err := cli.Kcapi()
	if err != nil {
		return err
	}

	if c.List != "" {
		ops, err := client.Operations(kcapi.OpFilter{Search: c.List})
		if err != nil {
			return err
		}
		if ops == nil {
			ops = []kcapi.Operation{}
		}
		return output.WriteJSON(os.Stdout, ops)
	}

	var body json.RawMessage
	if c.Body != "" {
		body, err = readBodyArg(c.Body)
		if err != nil {
			return err
		}
	}

	call, err := invokeCall(c.OpID, c.Realm, c.Param, body, c.Resource, c.Verb, c.Path)
	if err != nil {
		return err
	}

	call.ContentType = c.ContentType

	resp, err := client.InvokeResponse(context.Background(), call)
	return writeInvokeResponse(os.Stdout, resp, err)
}

// writeInvokeResponse prints the response and then returns invokeErr. A
// response that does not agree with the spec comes with a validation error:
// the body is printed first, so the user sees what the server sent. Only
// valid JSON labelled JSON, or without a Content-Type, is formatted; any
// other body, malformed JSON included, prints byte for byte.
func writeInvokeResponse(w io.Writer, resp kcapi.Response, invokeErr error) error {
	if invokeErr != nil && len(resp.Body) == 0 {
		return invokeErr
	}
	var err error
	switch {
	case len(resp.Body) == 0:
		err = output.WriteJSON(w, nil) // an empty (204-style) body prints null
	case (resp.IsJSON() || resp.ContentType == "") && json.Valid(resp.Body):
		err = output.WriteJSON(w, json.RawMessage(resp.Body))
	default:
		_, err = w.Write(resp.Body) // not JSON (text, YAML, download): print as received
	}
	if err != nil {
		return err
	}
	return invokeErr
}

// invokeCall maps the parsed command arguments onto a kcapi.Call. Exactly one
// resolution mode may be used: an operationId, --path together with --verb,
// or --resource together with --verb.
func invokeCall(opID, realm string, params map[string]string, body json.RawMessage, resource, verb, path string) (kcapi.Call, error) {
	// Body stays a nil interface when there is no body: a typed-nil
	// json.RawMessage inside interface{} would make kcapi treat the call as
	// carrying a body and reject operations without a request schema.
	call := kcapi.Call{Realm: realm, Params: kcapi.P(params)}
	if len(body) > 0 {
		call.Body = body
	}
	switch {
	case opID != "" && resource != "", path != "" && (opID != "" || resource != ""):
		return kcapi.Call{}, fmt.Errorf("use only one of an operationId, --path with --verb or --resource with --verb, not both")
	case path != "":
		if verb == "" {
			return kcapi.Call{}, fmt.Errorf("--path %q requires a --verb", path)
		}
		call.Path = path
		call.Verb = kcapi.Verb(verb)
	case resource != "":
		if verb == "" {
			return kcapi.Call{}, fmt.Errorf("--resource %q requires a --verb", resource)
		}
		call.Resource = resource
		call.Verb = kcapi.Verb(verb)
	case opID != "":
		call.Op = opID
	default:
		return kcapi.Call{}, fmt.Errorf("provide an operationId, --path or --resource (with --verb) to select an operation")
	}
	return call, nil
}

// readBodyArg resolves the --body argument: a leading "@" reads the named
// file, anything else is inline JSON. The result must be valid JSON either way.
func readBodyArg(arg string) (json.RawMessage, error) {
	raw := []byte(arg)
	if len(arg) > 0 && arg[0] == '@' {
		var err error
		raw, err = os.ReadFile(arg[1:])
		if err != nil {
			return nil, fmt.Errorf("read body file: %w", err)
		}
	}
	if !json.Valid(raw) {
		return nil, fmt.Errorf("body is not valid JSON")
	}
	return json.RawMessage(raw), nil
}
