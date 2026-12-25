package cmd

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The MCP stdio smoke test drives the real binary over stdin/stdout, so
// TestMain builds it once.
var mcpBinary string

func TestMain(m *testing.M) {
	testutil.LimitMemory()
	dir, err := os.MkdirTemp("", "kcc-mcp-smoke-*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	mcpBinary = filepath.Join(dir, "keycloak-cli")
	build := exec.Command("go", "build", "-o", mcpBinary, ".")
	build.Dir = ".." // repo root
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		panic("build keycloak-cli binary: " + err.Error())
	}
	os.Exit(m.Run())
}

type rpcResponse struct {
	Result struct {
		ServerInfo struct {
			Name string `json:"name"`
		} `json:"serverInfo"`
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	} `json:"result"`
}

// mcpSpecFlag is the explicit spec flag: SpecPath no longer has a default, so
// every smoke test names the vendored spec.
func mcpSpecFlag(t *testing.T) string {
	t.Helper()
	return testutil.KeycloakSpecPath(t)
}

// Scenario 11: the built binary completes an MCP initialize handshake over
// stdio and lists the library tools. The startup quick guide lands on stderr
// while stdout stays protocol-clean.
func TestMcpStdioHandshake(t *testing.T) {
	cmd := exec.Command(mcpBinary, "mcp", "--spec-path", mcpSpecFlag(t))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr := &bytes.Buffer{}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })

	reader := bufio.NewReader(stdout)
	readResponse := func() rpcResponse {
		t.Helper()
		type res struct {
			line string
			err  error
		}
		got := make(chan res, 1)
		go func() {
			line, err := reader.ReadString('\n')
			got <- res{line, err}
		}()
		select {
		case r := <-got:
			if r.err != nil {
				t.Fatalf("read rpc response: %v", r.err)
			}
			var out rpcResponse
			if err := json.Unmarshal([]byte(r.line), &out); err != nil {
				t.Fatalf("decode rpc response %q: %v", r.line, err)
			}
			return out
		case <-time.After(30 * time.Second):
			t.Fatal("timed out waiting for rpc response")
			return rpcResponse{}
		}
	}
	send := func(v map[string]any) {
		t.Helper()
		line, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := stdin.Write(append(line, '\n')); err != nil {
			t.Fatalf("write request: %v", err)
		}
	}

	send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{
		"protocolVersion": "2025-06-18",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "smoke", "version": "0"},
	}})
	init := readResponse()
	if init.Result.ServerInfo.Name == "" {
		t.Fatalf("initialize returned no serverInfo: %+v", init)
	}

	send(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
	list := readResponse()

	names := make([]string, 0, len(list.Result.Tools))
	for _, tool := range list.Result.Tools {
		names = append(names, tool.Name)
	}
	if len(names) != 9 {
		t.Fatalf("tools/list returned %d tools (%v), want 9", len(names), names)
	}
	_ = stdin.Close()
	_ = cmd.Wait()

	for _, want := range []string{"kc_apply", "kc_fetch", "claude mcp add", `"mcpServers"`} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("startup guide on stderr missing %q", want)
		}
	}
}

// Scenario 13: the built binary serves the same library tools over streamable
// HTTP when launched with --transport=http, and the guide names the endpoint.
func TestMcpHTTPHandshake(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	cmd := exec.Command(mcpBinary, "mcp", "--transport", "http",
		"--http-addr", fmt.Sprintf("127.0.0.1:%d", port),
		"--spec-path", mcpSpecFlag(t))
	stderr := &bytes.Buffer{}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })

	endpoint := fmt.Sprintf("127.0.0.1:%d", port)
	waited := make(chan struct{})
	go func() {
		for {
			conn, err := net.DialTimeout("tcp", endpoint, time.Second)
			if err == nil {
				_ = conn.Close()
				close(waited)
				return
			}
		}
	}()
	select {
	case <-waited:
	case <-time.After(10 * time.Second):
		t.Fatal("binary never opened the HTTP listener")
	}

	mcpClient := mcp.NewClient(&mcp.Implementation{Name: "smoke", Version: "0"}, nil)
	session, err := mcpClient.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: "http://" + endpoint}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	result, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Tools) != 9 {
		t.Fatalf("tools/list over HTTP returned %d tools, want 9", len(result.Tools))
	}

	// The guide prints before Serve starts, so it is in the buffer once the
	// endpoint has answered. Kill and Wait first: Wait joins the stderr copy
	// goroutine, which would otherwise race the buffer read below.
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if !strings.Contains(stderr.String(), fmt.Sprintf("http://127.0.0.1:%d", port)) {
		t.Errorf("startup guide on stderr must name the HTTP endpoint, got: %s", stderr.String())
	}
}

// The HTTP transport has no authentication: a listen address that is not
// loopback needs --allow-remote.
func TestMcpCmdRun_HTTPRefusesRemoteAddressWithoutAllowRemote(t *testing.T) {
	for _, addr := range []string{"0.0.0.0:0", ":0", "192.0.2.1:8081"} {
		cmd := &McpCmd{Transport: "http", HTTPAddr: addr}
		err := cmd.Run(nil, &CLI{Globals: Globals{SpecPath: mcpSpecFlag(t)}})
		if err == nil || !strings.Contains(err.Error(), "no authentication") {
			t.Errorf("addr %q: want an error that says the transport has no authentication, got %v", addr, err)
		}
	}
}

func TestCheckHTTPAddr(t *testing.T) {
	tests := []struct {
		addr        string
		allowRemote bool
		wantErr     bool
	}{
		{"127.0.0.1:8081", false, false},
		{"[::1]:8081", false, false},
		{"localhost:8081", false, false},
		{"0.0.0.0:8081", false, true},
		{"0.0.0.0:8081", true, false},
	}
	for _, tt := range tests {
		err := checkHTTPAddr(tt.addr, tt.allowRemote)
		if (err != nil) != tt.wantErr {
			t.Errorf("checkHTTPAddr(%q, %v) = %v, wantErr %v", tt.addr, tt.allowRemote, err, tt.wantErr)
		}
	}
}
