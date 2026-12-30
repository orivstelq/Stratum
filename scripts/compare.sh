#!/usr/bin/env bash
# Run from the root of the candidate checkout. Write stdout to a new log.
set -euo pipefail
export GOTOOLCHAIN=local GOENV=off GOFLAGS= GOEXPERIMENT= GOTELEMETRY=off
export GOMAXPROCS=2 GOGC=100 CGO_ENABLED=0
unset GOMEMLIMIT
scratch=$(mktemp -d "${TMPDIR:-/tmp}/stratum-compare.XXXXXX")
trap 'rm -rf "$scratch"' EXIT
scratch=$(cd "$scratch" && pwd -P)
go version
for side in baseline candidate; do
  ref=v0.1.0 version=v0.1.0
  if [[ $side == candidate ]]; then ref=HEAD version=v0.2.0-rc.1; fi
  revision=$(git rev-parse "$ref^{commit}")
  echo "$side $revision"
  dir="$scratch/$side"
  mkdir "$dir"
  git archive "$revision" | tar -xf - -C "$dir"
  if [[ $side == baseline ]]; then
    git show HEAD:internal/config/scenarios_test.go > "$dir/internal/config/scenarios_test.go"
  fi
  (
    cd "$dir"
    go build -trimpath -buildvcs=false \
      -ldflags "-s -w -buildid= -X main.buildVersion=$version -X main.buildCommit=$revision" \
      -o stratum ./cmd/stratum
    echo "bytes $(wc -c < stratum)"
    ./stratum --version
    for pkg in config inspect; do
      go test -c -o "$pkg.test" "./internal/$pkg"
    done
  )
done

sample() {
  local side=$1 duration=$2
  local dir="$scratch/$side"
  export STRATUM_BENCH_BINARY="$dir/stratum" STRATUM_BENCH_ALL=0
  if [[ $side == candidate ]]; then export STRATUM_BENCH_ALL=1; fi
  echo "round $round $side"
  for pkg in config inspect; do
    (cd "$dir/internal/$pkg" && "$dir/$pkg.test" -test.run '^$' -test.bench . \
      -test.benchmem -test.benchtime "$duration" -test.cpu 2 -test.count 1)
  done
}

round=0
sample baseline 150ms
sample candidate 150ms
for round in 1 2 3 4 5; do
  if (( round % 2 )); then
    sample baseline 500ms
    sample candidate 500ms
  else
    sample candidate 500ms
    sample baseline 500ms
  fi
done
