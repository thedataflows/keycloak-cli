package cmd

import (
	"context"
	"fmt"
	"net"
	"os"

	"github.com/alecthomas/kong"
	"github.com/rs/zerolog/log"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
	"github.com/thedataflows/keycloak-cli/v2/pkg/mcpserver"
)

// McpCmd serves the kcapi library to LLM agents as an MCP server: JSON-RPC
// over stdio (default) or over the streamable HTTP transport. stdout carries
// protocol frames in stdio mode, logging stays on stderr. State-changing
// kc_invoke calls require confirm:true on both transports.
type McpCmd struct {
	Transport string `help:"MCP transport (stdio,http)" enum:"stdio,http" default:"stdio"`
	// HTTPAddr only applies to --transport=http. The HTTP surface has no
	// authentication, so the default stays on loopback.
	HTTPAddr string `help:"Listen address for --transport=http" default:"127.0.0.1:8081"`
	// AllowRemote lets --http-addr name a host that is not loopback.
	AllowRemote bool `help:"Allow an --http-addr that is not a loopback address. The HTTP transport has no authentication" default:"false" env:"-"`
}

// checkHTTPAddr refuses a listen address whose host is not loopback, unless
// allowRemote is set: every client that reaches the address can call the tools.
func checkHTTPAddr(addr string, allowRemote bool) error {
	if allowRemote {
		return nil
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid --http-addr %q: %w", addr, err)
	}
	if ip := net.ParseIP(host); host == "localhost" || (ip != nil && ip.IsLoopback()) {
		return nil
	}
	return fmt.Errorf("--http-addr %q is not a loopback address and the HTTP transport has no authentication; use --allow-remote to accept this", addr)
}

func (c *McpCmd) Run(ctx *kong.Context, cli *CLI) error {
	if c.Transport == "http" {
		if err := checkHTTPAddr(c.HTTPAddr, c.AllowRemote); err != nil {
			return err
		}
	}
	client, err := cli.Kcapi()
	if err != nil {
		return err
	}
	// The server binds this service to each new spec on reload. Do not
	// open the spec path a second time in the manifest builder.
	svc, err := manifest.NewService(manifest.Config{
		BaseURL: cli.KeycloakBaseURL,
		Spec:    client.Spec(),
		Timeout: cli.effectiveTimeout(),
	})
	if err != nil {
		return err
	}
	newManifest := func() (manifest.Service, error) { return svc, nil }
	if c.Transport == "http" {
		ln, err := net.Listen("tcp", c.HTTPAddr)
		if err != nil {
			return err
		}
		// The quick guide goes to stderr: stdout is protocol surface in stdio
		// mode, and the HTTP surface never carries it either.
		fmt.Fprintln(os.Stderr, mcpserver.Guide("http", ln.Addr().String()))
		log.Logger.Info().Str("pkg", PKG_CMD).Str("addr", ln.Addr().String()).Msg("Serving MCP over streamable HTTP")
		return mcpserver.RunHTTP(context.Background(), client, newManifest, ln)
	}
	fmt.Fprintln(os.Stderr, mcpserver.Guide("stdio", ""))
	log.Logger.Info().Str("pkg", PKG_CMD).Msg("Serving MCP over stdio")
	return mcpserver.Run(context.Background(), client, newManifest)
}
