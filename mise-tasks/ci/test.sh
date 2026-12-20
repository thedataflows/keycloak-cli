#!/usr/bin/env bash
#MISE description="Run contained tests: mise run ci:test [unit] [adr] [race] [e2e] [e2e-2662] | down [--volumes]. CI_RUN selects live tests."
# A user slice limits the runner, the Podman engine and its children together.
set -euo pipefail
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.."

name=keycloak-cli-ci-engine
slice=keycloakcli.slice
fail() { printf '%s No test ran.\n' "$1" >&2; exit 1; }
limit=${CI_MEMORY:-1984m}
bytes=$(numfmt --from=iec "${limit^^}")
if [[ ! $bytes =~ ^[0-9]{1,10}$ ]] || ((bytes <= 0 || bytes > 2147483648)); then
  fail "CI_MEMORY=$limit must be positive and at most 2 GiB."
fi

if [[ ${1:-} != --in-slice ]]; then
  # The engine cache and slice have one owner. Stop the slice to reset its peak.
  exec 9>"${XDG_RUNTIME_DIR:?}/$name.lock"
  flock -n 9 || fail "Another test run owns $slice."
  if [[ ${1:-} == down ]]; then
    podman rm -f --ignore "$name"
    if [[ ${2:-} == --volumes ]]; then podman volume rm -f keycloak-cli-ci-dagger; fi
    exit
  fi
  trap 'systemctl --user stop "$slice"' EXIT
  systemd-run --user --scope --quiet --slice="$slice" bash mise-tasks/ci/test.sh --in-slice "$@"
  exit
fi
shift

group=$(systemctl --user show -p ControlGroup --value "$slice")
inside() { [[ $(<"/proc/$1/cgroup") == "0::$group/"* ]]; }
if [[ $group != */"$slice" ]] || ! inside $$; then fail "The runner is outside $slice."; fi
systemctl --user set-property --runtime "$slice" MemoryMax="$bytes" MemorySwapMax=0
dir=/sys/fs/cgroup$group
[[ $(<"$dir/memory.max") == "$bytes" && $(<"$dir/memory.swap.max") == 0 ]] ||
  fail "The requested memory or swap limit is not active on $slice."

unset DAGGER_SESSION_PORT DAGGER_SESSION_TOKEN _EXPERIMENTAL_DAGGER_RUNNER_HOST
version=$(dagger version -q)
image=registry.dagger.io/engine:${version%%+*}
nonce=$(</proc/sys/kernel/random/uuid)
podman rm --ignore "$name" > /dev/null
# Register cleanup by ID before starting the engine, even if startup fails.
id=$(podman --cgroup-manager=systemd create --name "$name" --hostname "$nonce" --privileged \
  --cgroup-parent="$slice" --memory "$bytes" --memory-swap "$bytes" \
  -v keycloak-cli-ci-dagger:/var/lib/dagger "$image")
trap 'podman rm -f --ignore "$id" > /dev/null' EXIT
podman --cgroup-manager=systemd start "$id" > /dev/null
pid=$(podman inspect --format '{{.State.Pid}}' "$id")
inside "$pid" || fail "The Podman engine is outside $slice."
printf 'Runner and engine in %s: memory.max=%s bytes, memory.swap.max=0. Engine host: %s.\n' "$group" "$bytes" "$nonce"

# The SDK checks the engine hostname before the first workload.
code=0
CI_ENGINE_HOST="$nonce" DAGGER_ENGINE=container+podman://$name GOMAXPROCS=2 GOMEMLIMIT=512MiB \
  GOWORK=off GOFLAGS="-mod=readonly -p=1" GOPROXY=https://proxy.golang.org,direct \
  dagger api with-session go -C ci run . "$@" || code=$?
declare -A events
while read -r event count; do events[$event]=$count; done < "$dir/memory.events"
if ((events[oom_kill] > 0 && code == 0)); then code=1; fi
printf 'Shared memory peak: %s bytes; memory.events: max=%s oom=%s oom_kill=%s; exit status: %s.\n' \
  "$(<"$dir/memory.peak")" "${events[max]}" "${events[oom]}" "${events[oom_kill]}" "$code"
exit "$code"
