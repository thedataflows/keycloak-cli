// Command ci runs the tests of the repository in Dagger containers.
// mise-tasks/ci/test.sh starts it on a Dagger engine container that has a kernel memory limit; each container
// of this program is a child of that engine, so the limit applies to all of them together.
//
// Usage from the repository root: dagger api with-session go -C ci run . [unit] [e2e]
// CI_RUN is the go test -run pattern of e2e (default TestLive_).
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"dagger.io/dagger"
	"dagger.io/dagger/core"
)

const (
	goImage = "golang:1.27"
	// The live tests ran on a 26.7.1 server (docs/adr/conformance-2026-12-19.md).
	keycloakImage = "quay.io/keycloak/keycloak:26.7.1@sha256:f1f1f01e472c8a78df40d8f2a49a925274eda4d3d80d5f6edbb5c880ee3c01c6"

	// printLimit prints the memory limit of the nearest cgroup that has one. A private cgroup namespace hides
	// the cgroup of the engine; the result is then "max" and the proof of the limit is the output of the task.
	printLimit = `d=/sys/fs/cgroup$(sed -n 's/^0:://p' /proc/self/cgroup)
while m=$(cat "$d/memory.max" 2>/dev/null); [ "${m:-max}" = max ] && [ "$d" != /sys/fs/cgroup ]; do d=${d%/*}; done
echo "memory.max in the test container: ${m:-max} bytes ($d)"
`
	unitTests = "go vet ./... && go test -p 1 -count=1 ./..."
	liveTests = `go test -p 1 -count=1 -run "$CI_RUN" -v -timeout 60m ./pkg/manifest/`
	// oomProof is the hidden suite "oomproof": tail keeps 2 GiB with no line end in memory. With a limit
	// below 2 GiB the kernel stops it (exit code 137): the proof that the limit of the engine is active.
	oomProof = "head -c 2G /dev/zero | tail > /dev/null"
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
		if suite != "unit" && suite != "e2e" && suite != "oomproof" {
			return fmt.Errorf("unknown suite %q (use unit or e2e)", suite)
		}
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
		WithEnvVariable("GOMEMLIMIT", "1500MiB").
		WithEnvVariable("KEYCLOAK_VERSION", "26.7.4").
		WithDirectory("/src", src).
		WithWorkdir("/src").
		// Dagger keeps the result of a command with equal inputs; the time makes each run a new one.
		WithEnvVariable("CI_TIME", time.Now().Format(time.RFC3339Nano))

	for _, suite := range suites {
		ctr, script := tests, unitTests
		switch suite {
		case "e2e":
			ctr, script = withKeycloak(c, tests).WithEnvVariable("CI_RUN", pattern), liveTests
		case "oomproof":
			script = oomProof
		}
		if err := sh(ctx, ctr, printLimit+script); err != nil {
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
		WithEnvVariable("JAVA_OPTS_KC_HEAP", "-Xmx768m").
		WithExposedPort(8080).
		AsService(core.ContainerAsServiceOpts{Args: []string{"start-dev"}, UseEntrypoint: true})
	return ctr.WithServiceBinding("keycloak", keycloak).
		WithEnvVariable("KEYCLOAK_LIVE_BASE_URL", "http://keycloak:8080").
		WithEnvVariable("KEYCLOAK_LIVE_USERNAME", "admin").
		WithEnvVariable("KEYCLOAK_LIVE_PASSWORD", "admin").
		WithEnvVariable("KEYCLOAK_LIVE_REALMS", "master")
}

// sh runs script in ctr and prints its output. An exit code that is not 0 is an error; 137 is a process
// that the kernel stopped, for example at the memory limit.
func sh(ctx context.Context, ctr *core.Container, script string) error {
	ctr = ctr.WithExec([]string{"sh", "-c", "exec 2>&1\n" + script}, core.ContainerWithExecOpts{Expect: core.ReturnTypeAny})
	out, err := ctr.Stdout(ctx)
	if err != nil {
		return err
	}
	fmt.Print(out)
	code, err := ctr.ExitCode(ctx)
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("exit code %d", code)
	}
	return nil
}
