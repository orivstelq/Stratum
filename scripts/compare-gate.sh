#!/usr/bin/env bash
# Local paired v0.2.0 comparison. Preserve scripts/compare.sh's v0.1.0 record.
set -euo pipefail
export GOTOOLCHAIN=local GOENV=off GOFLAGS= GOEXPERIMENT= GOTELEMETRY=off GOPROXY=off
export GOMAXPROCS=2 GOGC=100 CGO_ENABLED=0
unset GOMEMLIMIT
scratch=$(mktemp -d "${TMPDIR:-/tmp}/stratum-gate-compare.XXXXXX")
trap 'rm -rf "$scratch"' EXIT
scratch=$(cd "$scratch" && pwd -P)
go version
uname -sm
baseline=$(git rev-parse 'v0.2.0^{commit}')
head=$(git rev-parse HEAD)
printf 'baseline %s\ncandidate HEAD %s (working tree snapshot)\n' "$baseline" "$head"
mkdir "$scratch/baseline" "$scratch/candidate"
git archive "$baseline" | tar -xf - -C "$scratch/baseline"
cp go.mod go.sum "$scratch/candidate/"
cp -R cmd internal "$scratch/candidate/"
# Original CLI and its benchmarked dependencies must have the same sources.
for source in cmd/stratum internal/config internal/inspect internal/process; do
  diff -r "$scratch/baseline/$source" "$scratch/candidate/$source"
done
printf 'original CLI and dependencies are byte-identical to baseline\n'
for side in baseline candidate; do
  dir="$scratch/$side"
  (
    cd "$dir"
    go build -trimpath -buildvcs=false -ldflags "-s -w -buildid= -X main.buildVersion=v0.2.0 -X main.buildCommit=$baseline" -o stratum ./cmd/stratum
    printf '%s bytes %s\n' "$side" "$(wc -c < stratum)"
    for pkg in config inspect; do go test -c -o "$pkg.test" "./internal/$pkg"; done
  )
done
sample() {
  local side=$1 duration=$2 dir="$scratch/$1"
  export STRATUM_BENCH_BINARY="$dir/stratum" STRATUM_BENCH_ALL=1
  printf 'round %s %s\n' "$round" "$side"
  (cd "$dir/internal/config" && "$dir/config.test" -test.run '^$' -test.bench 'BenchmarkResolveFileBacked10Layers5000Keys|BenchmarkScenario/(Small|MediumVerify)|BenchmarkCLI/(Version|Resolve)' -test.benchmem -test.benchtime "$duration" -test.cpu 2 -test.count 1)
  (cd "$dir/internal/inspect" && "$dir/inspect.test" -test.run '^$' -test.bench 'BenchmarkStructuralDiff5000Keys' -test.benchmem -test.benchtime "$duration" -test.cpu 2 -test.count 1)
}
round=0
sample baseline 100ms
sample candidate 100ms
for round in 1 2 3 4 5; do
  if ((round % 2)); then sample baseline 200ms; sample candidate 200ms; else sample candidate 200ms; sample baseline 200ms; fi
done
