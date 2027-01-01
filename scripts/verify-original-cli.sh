#!/usr/bin/env bash
# Verify original CLI identity under matched build flags on the native host.
set -euo pipefail
baseline=43c1b1b2a4ce1caa6a01d361868db070d6ea9263
[[ $# == 0 && $(git rev-parse "$baseline^{commit}") == "$baseline" ]] || exit 2
root=$(pwd -P)
scratch=$(mktemp -d "${TMPDIR:-/tmp}/stratum-cli-parity.XXXXXX")
trap 'rm -r "$scratch"' EXIT
mkdir "$scratch/baseline"
git archive "$baseline" | tar -xf - -C "$scratch/baseline"
export GOTOOLCHAIN=local GOENV=off GOFLAGS= GOEXPERIMENT= GOTELEMETRY=off GOMAXPROCS=2 GOGC=100 CGO_ENABLED=0
unset GOMEMLIMIT
flags="-s -w -buildid= -X main.buildVersion=v0.2.0 -X main.buildCommit=$baseline"
for dir in cmd/stratum internal/config internal/inspect internal/process; do
  (cd "$scratch/baseline"; find "$dir" -type f -print0) | while IFS= read -r -d '' path; do
    cmp "$scratch/baseline/$path" "$root/$path"
  done
done
cmp "$scratch/baseline/go.mod" "$root/go.mod"
cmp "$scratch/baseline/go.sum" "$root/go.sum"
(cd "$scratch/baseline"; go build -trimpath -buildvcs=false -ldflags "$flags" -o "$scratch/baseline-stratum" ./cmd/stratum)
go build -trimpath -buildvcs=false -ldflags "$flags" -o "$scratch/current-stratum" ./cmd/stratum
shasum -a 256 "$scratch/baseline-stratum" "$scratch/current-stratum"
cmp "$scratch/baseline-stratum" "$scratch/current-stratum"
echo 'Original CLI binary identical with matching metadata'
