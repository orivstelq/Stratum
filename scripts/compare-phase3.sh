#!/usr/bin/env bash
# Ten paired warm observations per arm, plus recorded first-run warmups.
# Supply the verified private incoming source snapshot, never a guessed commit.
set -euo pipefail
[[ $# == 1 ]] || { echo 'usage: compare-phase3.sh VERIFIED_INCOMING_SOURCE' >&2; exit 2; }
incoming=$(cd "$1" && pwd -P)
active_jobs() { ps -Ao %cpu,comm | awk '$1+0 > 1 && tolower($0) ~ /traceweld|logmantle/ && $0 !~ /awk/ {found=1} END {exit !found}'; }
if active_jobs; then echo 'BLOCKED: competing project processes visible'; exit 3; fi
export GOTOOLCHAIN=local GOENV=off GOFLAGS= GOEXPERIMENT= GOTELEMETRY=off GOPROXY=off GOMAXPROCS=2 GOGC=100 CGO_ENABLED=0
unset GOMEMLIMIT
scratch=$(mktemp -d "${TMPDIR:-/tmp}/stratum-phase3-compare.XXXXXX")
trap 'rm -r "$scratch"' EXIT
scratch=$(cd "$scratch" && pwd -P)
baseline=$(git rev-parse 'v0.2.0^{commit}')
state=clean
if [[ -n $(git status --porcelain) ]]; then state=dirty; fi
printf 'baseline=%s final HEAD=%s %s\n' "$baseline" "$(git rev-parse HEAD)" "$state"
go version;uname -sm
mkdir "$scratch/baseline" "$scratch/incoming" "$scratch/final"
git archive "$baseline" | tar -xf - -C "$scratch/baseline"
for side in incoming final; do
  src=$incoming;if [[ $side == final ]]; then src=$PWD; fi
  cp "$src/go.mod" "$src/go.sum" "$scratch/$side/"
  cp -R "$src/cmd" "$src/internal" "$src/examples" "$scratch/$side/"
  mkdir "$scratch/$side/scripts";cp -R "$src/scripts/gate-summary" "$scratch/$side/scripts/"
done
# Original source byte identity and identical metadata are checked separately.
# Verify every original source file byte-for-byte. Additive, Gate-only files
# may share the config package; the identical-metadata binary cmp below must
# still prove that the original CLI did not change.
for dir in cmd/stratum internal/config internal/inspect internal/process; do
  (cd "$scratch/baseline"; find "$dir" -type f -print0) | while IFS= read -r -d '' file; do
    cmp "$scratch/baseline/$file" "$scratch/final/$file"
  done
done
for side in baseline final; do
  (cd "$scratch/$side"; go build -trimpath -buildvcs=false -ldflags "-s -w -buildid= -X main.buildVersion=v0.2.0 -X main.buildCommit=$baseline" -o stratum ./cmd/stratum;go test -c -o config.test ./internal/config;go test -c -o inspect.test ./internal/inspect)
done
cmp "$scratch/baseline/stratum" "$scratch/final/stratum"
echo 'original CLI binary identical with matching build metadata'
# Same benchmark source in both Gate arms. Only the implementation differs.
cmp "$scratch/incoming/internal/gate/benchmark_test.go" "$scratch/final/internal/gate/benchmark_test.go"
cmp "$scratch/incoming/cmd/stratum-gate/benchmark_test.go" "$scratch/final/cmd/stratum-gate/benchmark_test.go"
# The summary benchmark is a new test-only overlay with identical bytes in
# both source snapshots; production renderer and decoder remain their own arm.
cp scripts/gate-summary/qualification_benchmark_test.go "$scratch/incoming/scripts/gate-summary/"
for side in incoming final; do
  (cd "$scratch/$side";go test -tags=stratum_confined -c -o gate.test ./internal/gate;go test -tags=stratum_confined -c -o process.test ./cmd/stratum-gate;go test -c -o summary.test ./scripts/gate-summary)
done
check_idle() { if active_jobs; then echo 'Competing workload observed; timed subgroup/pair is invalid'; return 3; fi; }
run_timed() { check_idle || return $?; printf 'timestamp=%s\n' "$(date -u +%FT%TZ)"; uptime; "$@" || return $?; check_idle || return $?; }
sample_original() {
  local side=$1 duration=$2 dir="$scratch/$1"
  printf 'original round %s %s\n' "$round" "$side"
  export STRATUM_BENCH_BINARY="$dir/stratum" STRATUM_BENCH_ALL=1
  (cd "$dir/internal/config" && run_timed "$dir/config.test" -test.run '^$' -test.bench 'BenchmarkResolveFileBacked10Layers5000Keys|BenchmarkScenario/(Small|MediumVerify)|BenchmarkCLI/(Version|Resolve)' -test.benchmem -test.benchtime "$duration" -test.cpu 2 -test.count 1) || return $?
  (cd "$dir/internal/inspect" && run_timed "$dir/inspect.test" -test.run '^$' -test.bench '^BenchmarkStructuralDiff5000Keys$' -test.benchmem -test.benchtime "$duration" -test.cpu 2 -test.count 1) || return $?
}
sample_gate() {
  local side=$1 duration=$2 dir="$scratch/$1"
  printf 'gate round %s %s\n' "$round" "$side"
  (cd "$dir/internal/gate" && run_timed "$dir/gate.test" -test.run '^$' -test.bench '^BenchmarkGate/(complete_review|typed_comparison|render_json|render_text)$' -test.benchmem -test.benchtime "$duration" -test.cpu 2 -test.count 1) || return $?
  (cd "$dir/scripts/gate-summary" && run_timed "$dir/summary.test" -test.run '^$' -test.bench '^BenchmarkSummaryQualification$' -test.benchmem -test.benchtime "$duration" -test.cpu 2 -test.count 1) || return $?
  (cd "$dir/cmd/stratum-gate" && export GOFLAGS=-tags=stratum_confined && run_timed "$dir/process.test" -test.run '^$' -test.bench 'BenchmarkWorkerStartup|BenchmarkGateProcess/(small_allow|small_deny|large_no_drift|large_sparse|large_dense|large_near_limit|schema_failure|incomplete)' -test.benchmem -test.benchtime "$duration" -test.cpu 2 -test.count 1) || return $?
}
paired() {
  local duration=$1
  if ((round%2)); then
    sample_original baseline "$duration" && sample_original final "$duration" && sample_gate incoming "$duration" && sample_gate final "$duration"
  else
    sample_original final "$duration" && sample_original baseline "$duration" && sample_gate final "$duration" && sample_gate incoming "$duration"
  fi
}
# Retry only for observed competition, preserving every partial attempt. The
# waiting budget avoids indefinite benchmarking against an active shared Mac.
waited=0
wait_idle() {
  while active_jobs; do
    ((waited<180)) || { echo 'BLOCKED: competing workload persisted'; return 3; }
    sleep 5; waited=$((waited+5))
  done
}
for round in 0 1 2 3 4 5 6 7 8 9 10; do
  duration=150ms; if [[ $round == 0 ]]; then duration=100ms; fi
  attempt=0
  while :; do
    wait_idle || exit $?
    attempt=$((attempt+1)); printf 'attempt %s %s\n' "$round" "$attempt"
    result=0; paired "$duration" || result=$?
    if [[ $result == 0 ]]; then printf 'completed round %s attempt %s\n' "$round" "$attempt"; break; fi
    printf 'incomplete round %s attempt %s exit %s\n' "$round" "$attempt" "$result"
    if [[ $result != 3 ]]; then exit "$result"; fi
    if ((attempt>=5)); then echo 'BLOCKED: repeated competing workload interruptions'; exit 3; fi
  done
done
