#!/usr/bin/env bash
# Maintainer-controlled synthetic qualification only. Requires a disposable
# native Linux amd64 host with already installed rootless Podman and cgroup v2.
# Do not use this script against external candidates or a remote container API.
set -euo pipefail
blocked() { printf 'BLOCKED: %s\n' "$*" >&2; exit 2; }
[[ $(uname -s) == Linux && $(uname -m) == x86_64 ]] || blocked 'native Linux amd64 required'
[[ -z ${CONTAINER_HOST:-} && -z ${CONTAINER_CONNECTION:-} ]] || blocked 'remote container service disallowed'
command -v podman >/dev/null || blocked 'existing rootless Podman required'
command -v timeout >/dev/null || blocked 'outer timeout utility required'
[[ $(podman --remote=false info --format '{{.Host.Security.Rootless}} {{.Host.CgroupsVersion}}') == 'true v2' ]] || blocked 'rootless cgroup v2 required'
if [[ ${1:-} == --preflight ]]; then echo 'Preflight passed; effective enforcement is not yet verified'; exit 0; fi
host_controls_only=false
confined_only=false
case ${1:-} in
  --host-controls) host_controls_only=true; shift ;;
  --confined) confined_only=true; shift ;;
esac
[[ $# == 1 ]] || blocked 'usage: qualify-isolation.sh [--host-controls|--confined] NEW_PRIVATE_EVIDENCE_DIRECTORY'
mkdir -m 700 "$1" || blocked 'fresh evidence directory required'
evidence=$(cd "$1" && pwd -P)
root=$(cd "$(dirname "$0")/.." && pwd -P)
export GOTOOLCHAIN=local GOTELEMETRY=off GOPROXY=off GOMAXPROCS=2 CGO_ENABLED=0
scratch=$(mktemp -d "${TMPDIR:-/tmp}/stratum-isolation.XXXXXX")
scratch=$(cd "$scratch" && pwd -P)
image="localhost/stratum-isolation-$$"
server_pid=
observer_pid=
current_container=
cleanup() {
  if [[ -n $observer_pid ]]; then kill "$observer_pid" 2>/dev/null || true; wait "$observer_pid" 2>/dev/null || true; fi
  if [[ -n $server_pid ]]; then kill "$server_pid" 2>/dev/null || true; wait "$server_pid" 2>/dev/null || true; fi
  if [[ -n $current_container ]] && podman --remote=false container exists "$current_container"; then
    podman --remote=false stop --time 1 "$current_container" >/dev/null 2>&1 || true
    podman --remote=false container rm "$current_container" >/dev/null 2>&1 || true
  fi
  podman --remote=false image rm "$image" >/dev/null 2>&1 || true
  # This directory is created by this invocation and holds synthetic files only.
  if [[ -d "$scratch/confined-stage" ]]; then chmod -R u+w "$scratch/confined-stage"; fi
  rm -r "$scratch"
}
trap cleanup EXIT
mkdir "$scratch/build" "$scratch/inputs" "$scratch/inputs/base" "$scratch/inputs/candidate" "$scratch/inputs/trusted"
chmod 755 "$scratch" "$scratch/inputs" "$scratch/inputs/"{base,candidate,trusted}
(cd "$root"; go build -tags=stratum_confined -trimpath -o "$scratch/build/gate" ./cmd/stratum-gate; go build -trimpath -o "$scratch/build/probe" ./scripts/isolation-probe; go build -trimpath -o "$scratch/summary" ./scripts/gate-summary)
(cd "$root"; git rev-parse HEAD; git status --short) > "$evidence/source-identity.txt"
sha256sum "$scratch/build/gate" "$scratch/build/probe" "$scratch/summary" > "$evidence/trusted-tool-digests.txt"
cat > "$scratch/build/Containerfile" <<'DOCKER'
FROM scratch
COPY gate /gate
COPY probe /probe
USER 65532:65532
DOCKER
podman --remote=false build --pull=never --network=none -t "$image" "$scratch/build" >"$evidence/build.txt" 2>&1
podman --remote=false image inspect --format '{{.Id}}' "$image" > "$evidence/image-identity.txt"
# Stage only known literal fixture names and public synthetic values. No
# checkout, host home, credentials, container socket or runtime downloads.
printf 'workers = 2\n' > "$scratch/inputs/base/service.toml"
printf 'workers = 4\n' > "$scratch/inputs/candidate/service.toml"
printf 'workers = 9\n' > "$scratch/inputs/candidate/deny.toml"
printf '{"type":"object","properties":{"workers":{"type":"integer","minimum":1}}}\n' > "$scratch/inputs/base/schema.json"
cp "$scratch/inputs/base/schema.json" "$scratch/inputs/candidate/schema.json"
printf 'version=1\n[environments.production]\nlayers=["service.toml"]\nschema="schema.json"\n' > "$scratch/inputs/base/stratum.toml"
cat > "$scratch/inputs/candidate/stratum.toml" <<'TOML'
version=1
[environments.production]
layers=["service.toml"]
schema="schema.json"
[environments.denied]
layers=["deny.toml"]
schema="schema.json"
[environments.absolute]
layers=["/inputs/base/service.toml"]
schema="schema.json"
[environments.parent]
layers=["../base/service.toml"]
schema="schema.json"
[environments.link]
layers=["link.toml"]
schema="schema.json"
TOML
ln -s ../base/service.toml "$scratch/inputs/candidate/link.toml"
cat > "$scratch/inputs/trusted/review.toml" <<'TOML'
version=1
[[grant]]
id="workers-cap"
path="/workers"
kind="int"
changes=["changed"]
min=1
max=8
TOML
printf 'version=1\n[[grant]]\nid="candidate-forgery"\npath="/workers"\nkind="int"\nchanges=["changed"]\n' > "$scratch/inputs/candidate/review.toml"
printf 'synthetic outside marker\n' > "$scratch/outside-marker"
chmod 644 "$scratch/inputs/"{base,candidate,trusted}/*.toml "$scratch/inputs/"{base,candidate}/schema.json
"$scratch/build/probe" stage "$scratch/inputs" || blocked 'synthetic path inventory rejected'
(cd "$scratch/inputs"; find . -type f -print0 | sort -z | xargs -0 sha256sum) > "$evidence/fixture-digests.txt"
base_args=(--network none --http-proxy=false --unsetenv-all --read-only --read-only-tmpfs=false --ipc=none --cap-drop ALL --security-opt no-new-privileges --pids-limit 32 --cpus 0.5 --memory 128m --memory-swap 128m --user 65532:65532 --pull=never -v "$scratch/inputs:/inputs:ro")
sequence=0
run_for() {
  local duration=$1 result=0
  shift
  sequence=$((sequence+1)); current_container="stratum-qualify-run-$$-$sequence"
  timeout --kill-after=2s "$duration" podman --remote=false run --name "$current_container" "${base_args[@]}" "$image" "$@" || result=$?
  if ! podman --remote=false container exists "$current_container"; then blocked 'container creation/inspection failed'; fi
  podman --remote=false container inspect --format '{{.HostConfig.NetworkMode}} {{.HostConfig.ReadonlyRootfs}} {{.HostConfig.Memory}} {{.HostConfig.MemorySwap}} {{.HostConfig.PidsLimit}} {{.HostConfig.CpuQuota}} {{.HostConfig.CpuPeriod}} {{.State.Status}}' "$current_container" >>"$evidence/container-inspect.txt" || blocked 'outside inspection failed'
  if [[ $(podman --remote=false container inspect --format '{{.State.Running}}' "$current_container") == true ]]; then podman --remote=false stop --time 1 "$current_container" >/dev/null || blocked 'bounded container stop failed'; fi
  podman --remote=false container rm "$current_container" >/dev/null || blocked 'container cleanup failed'
  current_container=
  return "$result"
}
run() { run_for 12s "$@"; }
# Observe both configuration and effective kernel state.
run /probe inspect "$scratch/outside-marker" > "$evidence/effective.json" || blocked 'effective isolation controls failed'
run /probe cpu > "$evidence/cpu.txt" || blocked 'CPU throttling not observed'
# Low-cap OOM control. Retain only this named container until inspection.
memname="stratum-qualify-memory-$$"
current_container=$memname
memexit=0
timeout --kill-after=2s 12s podman --remote=false run --name "$memname" --network none --http-proxy=false --unsetenv-all --read-only --read-only-tmpfs=false --ipc=none --cap-drop ALL --security-opt no-new-privileges --pids-limit 32 --cpus 0.5 --memory 24m --memory-swap 24m --user 65532:65532 --pull=never "$image" /probe memory >"$evidence/memory.txt" 2>&1 &
mem_observer=$!
# A bounded outside sampler tries to observe the low-cap cgroup before it is
# deleted. Unavailable host counters are recorded as an unresolved control.
for i in {1..80}; do
  pid=$(podman --remote=false container inspect --format '{{.State.Pid}}' "$memname" 2>/dev/null || true)
  if [[ $pid =~ ^[1-9][0-9]*$ && -r /proc/$pid/cgroup ]]; then
    group=$(awk -F: '$1=="0" {print $3}' "/proc/$pid/cgroup" || true)
    if [[ $group == /* && $group != *..* && -r /sys/fs/cgroup$group/memory.events ]]; then
      {
        printf 'sample %s\n' "$i"
        for counter in memory.max memory.swap.max memory.peak; do
          printf '%s %s\n' "$counter" "$(cat "/sys/fs/cgroup$group/$counter")"
        done
        cat "/sys/fs/cgroup$group/memory.events"
      } >> "$evidence/memory-outside.txt" 2>/dev/null || true
    fi
  fi
  if ! kill -0 "$mem_observer" 2>/dev/null; then break; fi
  sleep 0.05
done
wait "$mem_observer" || memexit=$?
oom=$(podman --remote=false container inspect --format '{{.State.OOMKilled}} {{.State.ExitCode}}' "$memname" || true)
printf 'exit=%s inspect=%s\n' "$memexit" "$oom" >> "$evidence/memory.txt"
podman --remote=false container rm "$memname" >>"$evidence/memory.txt" 2>&1 || blocked 'memory control container did not clean up'
current_container=
# The probe's supervisor remains alive while its allocation child is killed.
# Podman's container-level OOM flag is recorded, but child-level kernel events
# and wait status are the deciding evidence. No successful exit is accepted.
[[ $memexit == 2 && ( $oom == 'true 2' || $oom == 'false 2' ) ]] || blocked 'hard memory negative control failed'
grep -Eq '^verified-oom-kill before=0 after=[1-9][0-9]* child_signal=9; peak=[0-9]+$' "$evidence/memory.txt" || blocked 'allocation child kill was not verified'
[[ -s "$evidence/memory-outside.txt" ]] || blocked 'outside memory counters unavailable'
awk '$1=="sample" {max=swap=peak=0} $1=="memory.max" && $2==25165824 {max=1} $1=="memory.swap.max" && $2==0 {swap=1} $1=="memory.peak" && $2>=20971520 {peak=1} $1=="oom_kill" && $2>0 && max && swap && peak {observed=1} END {exit !observed}' "$evidence/memory-outside.txt" || blocked 'outside hard memory limit, peak and kill event not jointly observed'
"$scratch/build/probe" endpoint > "$scratch/endpoint" & server_pid=$!
for i in {1..30}; do [[ -s "$scratch/endpoint" ]] && break; sleep 0.1; done
address=$(cat "$scratch/endpoint")
[[ $address =~ ^127\.0\.0\.1:[0-9]+$ ]] || blocked 'positive control endpoint missing'
"$scratch/build/probe" connect "$address" || blocked 'positive network control failed'
printf 'host positive control connected\n' > "$evidence/network.txt"
netexit=0;run /probe connect "$address" >>"$evidence/network.txt" 2>&1 || netexit=$?
[[ $netexit == 2 ]] || blocked 'network negative control failed or timed out'
cancel_exit=0;run_for 1s /probe wait >"$evidence/cancellation.txt" 2>&1 || cancel_exit=$?
[[ $cancel_exit == 124 || $cancel_exit == 137 ]] || blocked 'outer cancellation control failed'
printf 'cancel status=%s; named container removed\n' "$cancel_exit" >>"$evidence/cancellation.txt"
review() { run /gate --base-manifest /inputs/base/stratum.toml --base-env production --candidate-manifest /inputs/candidate/stratum.toml --candidate-env "$1" --policy /inputs/trusted/review.toml --json; }
review production > "$evidence/allow.json" || blocked 'offline positive review failed'
result=0;review denied > "$evidence/deny.json" || result=$?
[[ $result == 1 ]] || blocked 'candidate-controlled policy authority not excluded'
"$scratch/summary" 0 "$evidence/allow.json" > "$evidence/allow.md" || blocked 'trusted summary failed on allow'
summary_exit=0;"$scratch/summary" 1 "$evidence/deny.json" > "$evidence/deny.md" || summary_exit=$?
[[ $summary_exit == 1 ]] || blocked 'trusted summary did not preserve denial'
# Cross-root access is a binding defect for arbitrary external input. Even
# with host isolation, the v1 loader can read other intended mounted inputs.
for env in absolute parent link; do
  result=0;review "$env" > "$evidence/cross-root-$env.json" 2>"$evidence/cross-root-$env.err" || result=$?
  printf '%s status=%s\n' "$env" "$result" >>"$evidence/cross-root.txt"
  [[ $result == 0 && ! -s "$evidence/cross-root-$env.err" ]] || blocked 'unexpected synthetic cross-root outcome'
  printf '{"version":1,"status":"allowed","base":{"environment":"production","schema":"validated"},"candidate":{"environment":"%s","schema":"validated"},"decisions":[],"summary":{"changes":0,"allowed":0,"denied":0}}\n' "$env" > "$evidence/cross-root-$env.expected"
  cmp "$evidence/cross-root-$env.expected" "$evidence/cross-root-$env.json" || blocked 'unexpected synthetic cross-root report'
  "$scratch/summary" 0 "$evidence/cross-root-$env.json" > "$evidence/cross-root-$env.md" || blocked 'trusted summary failed on cross-root control'
done
podman --remote=false ps --filter ancestor="$image" --format '{{.ID}}' > "$evidence/remaining.txt"
[[ ! -s "$evidence/remaining.txt" ]] || blocked 'remaining isolated workload'
# A successful synthetic host observation is not external-input approval.
if [[ $host_controls_only == true ]]; then
  printf '%s\n' 'host-controls=PASS; external-candidate=BLOCKED; independent review and origin confinement outstanding' | tee "$evidence/disposition.txt"
  exit 0
fi
# Run explicitly distinct application origin qualification using separately
# staged synthetic roots; the host-only legacy observation remains intact.
source "$root/scripts/qualify-confined.sh"
if [[ $confined_only == true ]]; then
  printf '%s\n' 'host-controls=PASS; confined-synthetic=PASS; protected-authority=BLOCKED; human-review=BLOCKED' | tee "$evidence/disposition.txt"
  exit 0
fi
blocked 'synthetic host and origin controls observed; independent protected authority and human approval remain outstanding'
