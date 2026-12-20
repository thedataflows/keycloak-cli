// Command ci runs the tests of the repository in Dagger containers.
// The task places both this client and the engine in one memory-limited slice.
//
// Usage from the repository root: mise run ci:test [unit] [adr] [race] [e2e]
// CI_RUN is the go test -run pattern of e2e (default TestLive_).
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dagger.io/dagger"
	"dagger.io/dagger/core"
)

const (
	goImage = "golang:1.27"
	// The live tests ran on a 26.7.1 server (docs/adr/conformance-2026-12-19.md).
	keycloakImage = "quay.io/keycloak/keycloak:26.7.1@sha256:f1f1f01e472c8a78df40d8f2a49a925274eda4d3d80d5f6edbb5c880ee3c01c6"

	unitTests = "go vet -p 1 ./... && go test -p 1 -count=1 ./..."
	adrTests  = `go test -p 1 -count=1 -v -run '^Test(Conformance_|ADR|FieldRules_|EdgesInferredFromSpec$|AuditFederatedIdentityExportAndReplay$)' ./pkg/kcapi ./pkg/manifest`
	raceTests = `go test -p 1 -race -count=1 -run '^Test(Audit|ADR)' -v ./pkg/auth/... ./pkg/kcapi ./pkg/manifest ./pkg/mcpserver`
	liveTests = `go test -p 1 -count=1 -run "$CI_RUN" -v -timeout 60m ./pkg/manifest/`
)

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "ci:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, suites []string) error {
	if len(suites) == 0 {
		suites = []string{"unit"}
	}
	for _, suite := range suites {
		if suite != "unit" && suite != "adr" && suite != "e2e" && suite != "race" {
			return fmt.Errorf("unknown suite %q (use unit, adr, race or e2e)", suite)
		}
	}
	want := os.Getenv("CI_ENGINE_HOST")
	if want == "" || os.Getenv("DAGGER_SESSION_PORT") == "" {
		return fmt.Errorf("no limited Dagger session; run mise run ci:test")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		return err
	}
	conn, err := dagger.Connect(ctx, dagger.WithLogOutput(os.Stderr))
	if err != nil {
		return err
	}
	defer conn.Close()
	c := core.NewQuery(conn)
	got, err := c.Engine().Name(ctx)
	if err != nil {
		return fmt.Errorf("verify Dagger engine: %w", err)
	}
	if got != want {
		return fmt.Errorf("wrong Dagger engine: got %q, want %q; no test ran", got, want)
	}
	fmt.Println("Verified Dagger engine:", got)

	// No build output, no git data and no secret file goes to the engine.
	exclude := []string{".git", "tmp", "dist", "graft", "keycloak-cli", "**/.env", "**/.*.env"}
	src := c.Host().Directory(root, core.HostDirectoryOpts{Exclude: exclude})
	pattern := os.Getenv("CI_RUN")
	if pattern == "" {
		pattern = "TestLive_"
	}
	tests := c.Container().From(goImage).
		WithMountedCache("/go/pkg/mod", c.CacheVolume("keycloak-cli-gomod")).
		WithMountedCache("/root/.cache/go-build", c.CacheVolume("keycloak-cli-gobuild")).
		WithEnvVariable("GOFLAGS", "-mod=vendor").
		WithEnvVariable("GOPROXY", "off").
		WithEnvVariable("GOMAXPROCS", "2").
		WithEnvVariable("GOMEMLIMIT", "640MiB").
		WithEnvVariable("KEYCLOAK_VERSION", "26.7.4").
		WithDirectory("/src", src).
		WithWorkdir("/src").
		// Dagger keeps the result of a command with equal inputs; the time makes each run a new one.
		WithEnvVariable("CI_TIME", time.Now().Format(time.RFC3339Nano))

	for _, suite := range suites {
		ctr, script := tests, unitTests
		switch suite {
		case "adr":
			var failures error
			for _, version := range []string{"26.6.2", "26.7.4"} {
				fmt.Println("ADR conformance: KEYCLOAK_VERSION=" + version)
				out, err := sh(ctx, tests.WithEnvVariable("KEYCLOAK_VERSION", version), adrTests)
				if err == nil && (strings.Contains(out, "--- SKIP:") || strings.Contains(out, "[no tests to run]") || !strings.Contains(out, "--- PASS:")) {
					err = errors.New("skipped or missing conformance tests")
				}
				if err != nil {
					failures = errors.Join(failures, fmt.Errorf("adr %s: %w", version, err))
				}
			}
			if failures != nil {
				return failures
			}
			continue
		case "e2e":
			ctr, script = withKeycloak(c, tests).WithEnvVariable("CI_RUN", pattern), liveTests
		case "race":
			script = raceTests
		}
		if _, err := sh(ctx, ctr, script); err != nil {
			return fmt.Errorf("%s: %w", suite, err)
		}
	}
	return nil
}

// withKeycloak binds a new Keycloak server with an empty database as host "keycloak". Dagger starts it
// before the command of ctr, waits for port 8080, and stops it when the session ends.
func withKeycloak(c *core.Query, ctr *core.Container) *core.Container {
	keycloak := c.Container().From(keycloakImage).
		WithEnvVariable("KC_BOOTSTRAP_ADMIN_USERNAME", "admin").
		WithEnvVariable("KC_BOOTSTRAP_ADMIN_PASSWORD", "admin").
		WithEnvVariable("JAVA_OPTS_KC_HEAP", "-Xmx512m -XX:ActiveProcessorCount=2").
		WithExposedPort(8080).
		AsService(core.ContainerAsServiceOpts{Args: []string{"start-dev"}, UseEntrypoint: true})
	return ctr.WithServiceBinding("keycloak", keycloak).
		WithEnvVariable("KEYCLOAK_LIVE_BASE_URL", "http://keycloak:8080").
		WithEnvVariable("KEYCLOAK_LIVE_USERNAME", "admin").
		WithEnvVariable("KEYCLOAK_LIVE_PASSWORD", "admin").
		WithEnvVariable("KEYCLOAK_LIVE_COST_REALM", "master").
		WithEnvVariable("KEYCLOAK_LIVE_REALMS", "master")
}

// sh runs script in ctr and prints its output. An exit code that is not 0 is an error; 137 is a process
// that the kernel stopped, for example at the memory limit.
func sh(ctx context.Context, ctr *core.Container, script string) (string, error) {
	ctr = ctr.WithExec([]string{"sh", "-c", "exec 2>&1\n" + script}, core.ContainerWithExecOpts{Expect: core.ReturnTypeAny})
	out, err := ctr.Stdout(ctx)
	if err != nil {
		return "", err
	}
	fmt.Print(out)
	code, err := ctr.ExitCode(ctx)
	if err != nil {
		return out, err
	}
	if code != 0 {
		return out, fmt.Errorf("exit code %d", code)
	}
	return out, nil
}
