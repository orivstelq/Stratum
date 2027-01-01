#!/usr/bin/env bash
# Discover every fuzz entry point and reject an omission before running the
# seven reviewed targets individually. Default is the native 30-second budget.
set -euo pipefail
export GOTOOLCHAIN=local GOTELEMETRY=off GOMAXPROCS=2 GOMEMLIMIT=768MiB
workers=${FUZZ_PARALLEL:-1}
[[ $workers == 1 || $workers == 2 ]] || { echo 'FUZZ_PARALLEL must be 1 or 2' >&2; exit 2; }
expected=$(printf '%s\n' FuzzJSON FuzzYAML FuzzTOML FuzzDotenv FuzzPolicy FuzzDecisions FuzzWorkerResponse | sort)
found=$(go test -p 1 -list '^Fuzz' ./... | awk '/^Fuzz[A-Za-z0-9_]+$/ {print}' | sort)
[[ $found == "$expected" ]] || { printf 'Fuzz inventory mismatch\nExpected:\n%s\nFound:\n%s\n' "$expected" "$found" >&2; exit 2; }
if [[ -n ${FUZZ_LOG_DIR:-} ]]; then mkdir "$FUZZ_LOG_DIR"; fi
run() {
  local package=$1 target=$2
  if [[ -n ${FUZZ_LOG_DIR:-} ]]; then
    go test "$package" -run '^$' -fuzz "^${target}$" -fuzztime=30s -parallel="$workers" -timeout=90s 2>&1 | tee "$FUZZ_LOG_DIR/$target.txt"
  else
    go test "$package" -run '^$' -fuzz "^${target}$" -fuzztime=30s -parallel="$workers" -timeout=90s
  fi
}
for target in FuzzJSON FuzzYAML FuzzTOML FuzzDotenv; do run ./internal/config "$target"; done
for target in FuzzPolicy FuzzDecisions; do run ./internal/gate "$target"; done
run ./cmd/stratum-gate FuzzWorkerResponse
