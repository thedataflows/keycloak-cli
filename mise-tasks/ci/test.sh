#!/usr/bin/env bash
#MISE description="Run the tests in a container with a hard memory limit: mise run ci:test [unit] [e2e] | down [--volumes]. CI_RUN=<go test -run pattern> selects the e2e tests"
# All test processes (go vet, go test, Keycloak) run in the Dagger engine container that this task starts with
# Podman. The kernel enforces CI_MEMORY (default 6g, no swap) on that container: a test that uses too much
# memory is stopped in the container, not on the host. The engine stops at the end of each run. `down` removes
# the engine container; the cache stays, but for `down --volumes`.
set -euo pipefail
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.."

name=keycloak-cli-ci-engine
if [[ ${1:-} == down ]]; then
  podman rm -f --ignore "$name"
  if [[ ${2:-} == --volumes ]]; then podman volume rm -f keycloak-cli-ci-dagger; fi
  exit
fi
fail() { printf '%s No test ran.\n' "$1" >&2; exit 1; }
grep -qw memory "/sys/fs/cgroup$(systemctl --user show -p ControlGroup --value)/cgroup.controllers" ||
  fail 'The systemd user manager does not delegate the memory controller, so the limit of the host side cannot work.'
limit=${CI_MEMORY:-6g}
bytes=$(numfmt --from=iec "${limit^^}")
half=$(awk '/^MemTotal:/ { print $2 * 512 }' /proc/meminfo)
((bytes <= half)) || fail "CI_MEMORY=$limit is more than half of the memory of this computer ($half bytes)."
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
[[ $(state) == "$bytes $bytes $image" && $seen == "$bytes" ]] ||
  fail "The memory limit is not active: want $bytes bytes, Podman has \"$(state)\", the cgroup has \"$seen\"."
trap 'podman stop -t 5 "$name" > /dev/null' EXIT # no memory stays in use after a run
printf 'Memory limit of engine container %s: %s bytes (CI_MEMORY=%s), swap off.\n' "$name" "$bytes" "$limit"
peak() { podman exec "$name" cat /sys/fs/cgroup/memory.peak; }
before=$(peak)

# ci/ is its own Go module with no vendor directory, so it does not use the Go settings of the repository.
code=0
# The host side (Dagger CLI and the small ci program) runs in its own cgroup with a 2 GiB limit and no swap.
# Without _EXPERIMENTAL_DAGGER_RUNNER_HOST: that variable sends the session to an other engine.
DAGGER_ENGINE=container+podman://$name GOWORK=off GOFLAGS=-mod=readonly GOPROXY=https://proxy.golang.org,direct GOMEMLIMIT=1500MiB \
  systemd-run --user --scope --quiet -p MemoryMax=2G -p MemorySwapMax=0 \
  env -u _EXPERIMENTAL_DAGGER_RUNNER_HOST dagger api with-session go -C ci run . "$@" || code=$?
after=$(peak)
printf 'Peak memory of the engine container: %s bytes; processes stopped at the limit: %s.\n' \
  "$after" "$(podman exec "$name" sed -n 's/^oom_kill //p' /sys/fs/cgroup/memory.events)"
((after > before)) || { echo "The peak memory of the engine did not go up ($before bytes before the run): the session did not use the limited engine." >&2; exit 1; }
exit "$code"
