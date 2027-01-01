#!/usr/bin/env bash
# Run from the repository root on Linux or macOS.
set -euo pipefail
export LC_ALL=C TZ=UTC GOTOOLCHAIN=local GOENV=off GOFLAGS= GOEXPERIMENT= GOTELEMETRY=off
unset TAR_OPTIONS GZIP

if [[ $# != 3 || ! $1 =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-rc\.[1-9][0-9]*)?$ || ! $2 =~ ^[0-9a-f]{40}(-dirty)?$ ]]; then
  printf '%s\n' 'Usage: scripts/package-release.sh VERSION COMMIT EMPTY_OUTPUT_DIRECTORY' >&2
  exit 2
fi
version=$1 commit=$2 output=$3
# Use actual checkout identity. Dirty local candidates must be labeled, and
# a clean release must not be reconstructed from uncommitted source.
head=$(git rev-parse --verify HEAD)
if [[ -n $(git status --porcelain --untracked-files=normal) ]]; then head="$head-dirty"; fi
if [[ $commit != "$head" ]]; then
  printf '%s\n' 'Commit metadata must match the current checkout and dirty status' >&2
  exit 2
fi
expected_go=$(awk '$1 == "go" { print "go" $2; exit }' go.mod)
if [[ $(go env GOVERSION) != "$expected_go" ]]; then
  printf 'Release build requires %s\n' "$expected_go" >&2
  exit 2
fi
mkdir -p "$output"
output=$(cd "$output" && pwd -P)
if [[ -n $(find "$output" -mindepth 1 -maxdepth 1 -print -quit) ]]; then
  printf '%s\n' 'Release output directory must be empty' >&2
  exit 2
fi
scratch=$(mktemp -d "${TMPDIR:-/tmp}/stratum-release.XXXXXX")
trap 'rm -rf "$scratch"' EXIT
archives=()
go build -trimpath -buildvcs=false -o "$scratch/archive" ./scripts/archive.go

for target in linux-amd64 darwin-arm64; do
  name=stratum-$version-$target
  root=$scratch/$name
  mkdir -p "$root/docs" "$root/examples" "$root/scripts" "$root/cmd/stratum-gate/testdata" "$root/site"
  cp README.md CHANGELOG.md SECURITY.md THIRD_PARTY_NOTICES.md SPEC.md ARCHITECTURE.md "$root/"
  cp docs/{installation,json-output,m6-audit,rc1,release,gate-contract,gate-phase-1,gate-phase-2,gate-phase-3,gate-adoption}.md "$root/docs/"
  cp -R docs/benchmarks "$root/docs/"
  cp -R licenses "$root/"
  cp -R examples/quickstart examples/gate "$root/examples/"
  cp scripts/gate-review.sh scripts/release-inventory.txt "$root/scripts/"
  cp site/{index.html,style.css,demo.js,cases.js} "$root/site/"
  cp cmd/stratum-gate/testdata/* "$root/cmd/stratum-gate/testdata/"
  cp LICENSE "$root/"
  GOOS=${target%-*} GOARCH=${target#*-} CGO_ENABLED=0 GOAMD64=v1 GOARM64=v8.0 \
    go build -trimpath -buildvcs=false \
    -ldflags "-s -w -buildid= -X main.buildVersion=$version -X main.buildCommit=$commit" \
    -o "$root/stratum" ./cmd/stratum
  GOOS=${target%-*} GOARCH=${target#*-} CGO_ENABLED=0 GOAMD64=v1 GOARM64=v8.0 \
    go build -tags=stratum_confined -trimpath -buildvcs=false \
    -ldflags "-s -w -buildid= -X main.buildVersion=$version -X main.buildCommit=$commit" \
    -o "$root/stratum-gate" ./cmd/stratum-gate
  GOOS=${target%-*} GOARCH=${target#*-} CGO_ENABLED=0 GOAMD64=v1 GOARM64=v8.0 \
    go build -trimpath -buildvcs=false -ldflags "-s -w -buildid=" \
    -o "$root/gate-summary" ./scripts/gate-summary
  find "$root" -type d -exec chmod 0755 {} +
  find "$root" -type f -exec chmod 0644 {} +
  chmod 0755 "$root/stratum" "$root/stratum-gate" "$root/gate-summary"
  archive=$name.tar.gz
  (cd "$scratch" && ./archive "$name") >"$output/$archive"
  "$scratch/archive" --verify "$output/$archive" "$name" "$PWD/scripts/release-inventory.txt"
  gzip -t "$output/$archive"
  unpacked=$(mktemp -d "$scratch/unpack.XXXXXX")
  tar -xzf "$output/$archive" -C "$unpacked"
  diff -r "$root" "$unpacked/$name"
  test -x "$unpacked/$name/stratum"
  test -x "$unpacked/$name/stratum-gate"
  test -x "$unpacked/$name/gate-summary"
  archives+=("$archive")
done

cd "$output"
if command -v sha256sum >/dev/null; then
  sha256sum "${archives[@]}" >SHA256SUMS
  sha256sum -c SHA256SUMS
else
  shasum -a 256 "${archives[@]}" >SHA256SUMS
  shasum -a 256 -c SHA256SUMS
fi
