#!/usr/bin/env bash
# Prospective incremental and confinement comparisons. Execute only after the
# original guard finishes, the Mac is idle and final corrective HEAD is clean.
# Retain stdout verbatim; an objectively interrupted series is invalid.
set -euo pipefail
[[ $# == 0 && $(uname -s):$(uname -m) == Darwin:arm64 ]] || { echo 'native idle macOS arm64 required' >&2; exit 2; }
checkpoint=25945ba7b4e1451b546a67b33f8c47106aa8143d
[[ -z $(git status --porcelain) ]] || { echo 'clean final corrective source required' >&2; exit 2; }
active() { ps -axo pcpu,command | awk 'tolower($0) ~ /logmantle|traceweld/ && $0 !~ /awk/ {if ($1+0>1 || (tolower($0) ~ /logmantle/ && $0 ~ /campaign\.py|build\/driver|build\/c2-node/)) found=1} END {exit !found}'; }
check_idle() { if active; then echo 'BLOCKED: competing workload appeared'; return 3; fi; }
check_idle
export GOTOOLCHAIN=local GOENV=off GOFLAGS= GOEXPERIMENT= GOTELEMETRY=off GOPROXY=off GOMAXPROCS=2 GOGC=100 CGO_ENABLED=0
unset GOMEMLIMIT
scratch=$(mktemp -d "${TMPDIR:-/tmp}/stratum-corrective-compare.XXXXXX")
trap 'rm -r "$scratch"' EXIT
scratch=$(cd "$scratch" && pwd -P)
final=$(git rev-parse HEAD)
printf 'checkpoint=%s final=%s tree=%s\n' "$checkpoint" "$final" "$(git rev-parse HEAD^{tree})"
go version; uname -sm
for entry in "checkpoint $checkpoint" "final $final"; do
  read -r side revision <<< "$entry"
  mkdir "$scratch/$side"
  git archive "$revision" | tar -xf - -C "$scratch/$side"
  (cd "$scratch/$side"; go test -tags=stratum_confined -c -o gate.test ./internal/gate; go test -tags=stratum_confined -c -o process.test ./cmd/stratum-gate; go test -c -o summary.test ./scripts/gate-summary)
done
(cd "$scratch/final"; go test -c -o stage.test ./internal/reviewstage)
cmp "$scratch/checkpoint/internal/gate/benchmark_test.go" "$scratch/final/internal/gate/benchmark_test.go"
cmp "$scratch/checkpoint/cmd/stratum-gate/benchmark_test.go" "$scratch/final/cmd/stratum-gate/benchmark_test.go"
cmp "$scratch/checkpoint/scripts/gate-summary/qualification_benchmark_test.go" "$scratch/final/scripts/gate-summary/qualification_benchmark_test.go"
shasum -a 256 "$scratch/final/internal/gate/confined_benchmark_test.go" "$scratch/final/cmd/stratum-gate/confined_benchmark_test.go" "$scratch/final/internal/reviewstage/stage_benchmark_test.go"
pmset -g batt
run_timed() { check_idle || return $?; printf 'timestamp=%s\n' "$(date -u +%FT%TZ)"; uptime; "$@" || return $?; check_idle; }
incremental() {
  local side=$1 dir="$scratch/$1"
  printf 'incremental round %s %s\n' "$round" "$side"
  (cd "$dir/internal/gate"; run_timed "$dir/gate.test" -test.run '^$' -test.bench '^BenchmarkGate/(complete_review|typed_comparison|render_json|render_text)$' -test.benchmem -test.benchtime 150ms -test.cpu 2 -test.count 1)
  (cd "$dir/scripts/gate-summary"; run_timed "$dir/summary.test" -test.run '^$' -test.bench '^BenchmarkSummaryQualification$' -test.benchmem -test.benchtime 150ms -test.cpu 2 -test.count 1)
  (cd "$dir/cmd/stratum-gate"; export GOFLAGS=-tags=stratum_confined; run_timed "$dir/process.test" -test.run '^$' -test.bench 'BenchmarkWorkerStartup|BenchmarkGateProcess/(small_allow|small_deny|large_no_drift|large_sparse|large_dense|large_near_limit|schema_failure|incomplete)' -test.benchmem -test.benchtime 150ms -test.cpu 2 -test.count 1)
}
confined() {
  local arm=$1 dir="$scratch/final"
  printf 'confined round %s %s\n' "$round" "$arm"
  (cd "$dir/internal/gate"; export STRATUM_CONFINED_ARM="$arm"; run_timed "$dir/gate.test" -test.run '^$' -test.bench '^BenchmarkConfinedReview$' -test.benchmem -test.benchtime 150ms -test.cpu 2 -test.count 1)
  (cd "$dir/cmd/stratum-gate"; export STRATUM_CONFINED_ARM="$arm" GOFLAGS=-tags=stratum_confined; run_timed "$dir/process.test" -test.run '^$' -test.bench '^BenchmarkConfinedProcess$' -test.benchmem -test.benchtime 150ms -test.cpu 2 -test.count 1)
}
for round in 0 1 2 3 4 5 6 7 8 9 10; do
  printf 'attempt %s 1\n' "$round"
  if ((round%2)); then incremental checkpoint; incremental final; confined local; confined confined
  else incremental final; incremental checkpoint; confined confined; confined local; fi
  printf 'staging round %s synthetic\n' "$round"
  (cd "$scratch/final/internal/reviewstage"; run_timed "$scratch/final/stage.test" -test.run '^$' -test.bench '^BenchmarkSyntheticStaging$' -test.benchmem -test.benchtime 150ms -test.cpu 2 -test.count 1)
  printf 'completed round %s attempt 1\n' "$round"
done
