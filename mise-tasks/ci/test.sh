#!/usr/bin/env bash
#MISE description="Run the tests in a container with a hard memory limit: mise run ci:test [unit] [e2e] | down"
# All test processes (go vet, go test, Keycloak) run in the Dagger engine container that this task starts with
# Podman. The kernel enforces CI_MEMORY (default 6g, no swap) on that container: a test that uses too much
# memory is stopped in the container, not on the host. `down` removes the engine container; the cache stays.
set -euo pipefail
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.."

name=keycloak-cli-ci-engine
if [[ ${1:-} == down ]]; then exec podman rm -f --ignore "$name"; fi
limit=${CI_MEMORY:-6g}
bytes=$(numfmt --from=iec "${limit^^}")
# The engine image must have the version of the CLI. `dagger version -q` prints for example v1.0.0-beta.32+1a5c6d85.
version=$(dagger version -q)
image=registry.dagger.io/engine:${version%%+*}

# An engine container with another limit or another version is replaced.
state() { podman inspect "$name" --format '{{.HostConfig.Memory}} {{.HostConfig.MemorySwap}} {{.ImageName}}' 2> /dev/null || :; }
[[ $(state) == "$bytes $bytes $image" ]] || podman rm -f --ignore "$name" > /dev/null
podman start "$name" > /dev/null 2>&1 || podman run -d --name "$name" --privileged --memory "$bytes" --memory-swap "$bytes" \
  -v keycloak-cli-ci-dagger:/var/lib/dagger "$image" > /dev/null

# No proof of the limit, no test: the configuration of Podman and the cgroup file of the kernel must agree.
seen=$(podman exec "$name" cat /sys/fs/cgroup/memory.max)
if [[ $(state) != "$bytes $bytes $image" || $seen != "$bytes" ]]; then
  printf 'The memory limit is not active: want %s bytes, Podman has "%s", the cgroup has "%s". No test ran.\n' "$bytes" "$(state)" "$seen" >&2
  exit 1
fi
printf 'Memory limit of engine container %s: %s bytes (CI_MEMORY=%s), swap off.\n' "$name" "$bytes" "$limit"

# ci/ is its own Go module with no vendor directory, so it does not use the Go settings of the repository.
code=0
# The host side (Dagger CLI and the small ci program) runs in its own cgroup with a 2 GiB limit and no swap.
DAGGER_ENGINE=container+podman://$name GOWORK=off GOFLAGS=-mod=readonly GOPROXY=https://proxy.golang.org,direct GOMEMLIMIT=1500MiB \
  systemd-run --user --scope --quiet -p MemoryMax=2G -p MemorySwapMax=0 \
  dagger api with-session go -C ci run . "$@" || code=$?
printf 'Peak memory of the engine container: %s bytes; processes stopped at the limit: %s.\n' \
  "$(podman exec "$name" cat /sys/fs/cgroup/memory.peak)" "$(podman exec "$name" sed -n 's/^oom_kill //p' /sys/fs/cgroup/memory.events)"
exit "$code"
