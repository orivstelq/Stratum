#!/usr/bin/env bash
# Phase 3 native upgrade/rollback rehearsal in a disposable installation prefix.
set -euo pipefail
[[ $# == 3 ]] || { echo 'usage: qualify-rollback.sh VERSION COMMIT PACKAGE_DIRECTORY' >&2; exit 2; }
version=$1 commit=$2
root=$(cd "$(dirname "$0")/.." && pwd -P)
packages=$(cd "$3" && pwd -P)
case "$(uname -s):$(uname -m)" in
  Linux:x86_64) target=linux-amd64; baseline_digest=bd4d18ad6c64e80c7a0e45e6de882b2b8cc17cf5d1c7cf1c6b3b5068b6cede79 ;;
  Darwin:arm64) target=darwin-arm64; baseline_digest=d53eaf111a9a0932b68a148d04781153f65e996e0c85860cd45c87068c9fac20 ;;
  *) echo 'native release platform required' >&2; exit 2 ;;
esac
baseline_name=stratum-v0.2.0-$target
candidate_name=stratum-$version-$target
scratch=$(mktemp -d "${TMPDIR:-/tmp}/stratum rollback.XXXXXX")
trap 'rm -rf "$scratch"' EXIT
mkdir "$scratch/bin"
# This is the previously verified public baseline archive, downloaded outside
# the isolated review runtime. The pinned digest precedes any extraction.
curl --fail --location --silent --show-error --retry 2 --max-time 90 \
  "https://github.com/orivstelq/Stratum/releases/download/v0.2.0/$baseline_name.tar.gz" \
  --output "$scratch/baseline.tar.gz"
printf '%s  baseline.tar.gz\n' "$baseline_digest" > "$scratch/baseline.sha256"
(cd "$scratch"; shasum -a 256 -c baseline.sha256)
(cd "$packages"; shasum -a 256 -c SHA256SUMS)
go run "$root/scripts/archive.go" --verify "$packages/$candidate_name.tar.gz" "$candidate_name" "$root/scripts/release-inventory.txt"
tar -xOzf "$scratch/baseline.tar.gz" "$baseline_name/stratum" > "$scratch/previous"
chmod 0755 "$scratch/previous"
install -m 0755 "$scratch/previous" "$scratch/bin/stratum"
printf 'unrelated installation data\n' > "$scratch/bin/sentinel"
cp "$scratch/bin/sentinel" "$scratch/sentinel.expected"
legacy_version=$(env -i "$scratch/bin/stratum" --version)
[[ $legacy_version == 'stratum v0.2.0 (commit 43c1b1b2a4ce1caa6a01d361868db070d6ea9263)' ]]
legacy_result=$(env -i "$scratch/bin/stratum" --manifest "$root/examples/quickstart/stratum.toml" verify --env production --json)
[[ $legacy_result == '{"status":"ok","schema":"validated"}' ]]
for executable in stratum stratum-gate gate-summary; do
  tar -xOzf "$packages/$candidate_name.tar.gz" "$candidate_name/$executable" > "$scratch/$executable"
  install -m 0755 "$scratch/$executable" "$scratch/bin/$executable"
done
[[ $(env -i "$scratch/bin/stratum" --version) == "stratum $version (commit $commit)" ]]
[[ $(env -i "$scratch/bin/stratum-gate" --version) == "stratum-gate $version (commit $commit; policy/report v1)" ]]
[[ $(env -i "$scratch/bin/stratum" --manifest "$root/examples/quickstart/stratum.toml" verify --env production --json) == "$legacy_result" ]]
install -m 0755 "$scratch/previous" "$scratch/bin/stratum"
rm "$scratch/bin/stratum-gate" "$scratch/bin/gate-summary"
cmp "$scratch/previous" "$scratch/bin/stratum"
cmp "$scratch/sentinel.expected" "$scratch/bin/sentinel"
[[ ! -e "$scratch/bin/stratum-gate" && ! -e "$scratch/bin/gate-summary" ]]
[[ $(env -i "$scratch/bin/stratum" --version) == "$legacy_version" ]]
[[ $(env -i "$scratch/bin/stratum" --manifest "$root/examples/quickstart/stratum.toml" verify --env production --json) == "$legacy_result" ]]
printf 'Native upgrade and byte-identical v0.2.0 rollback passed (%s); companions removed, unrelated data preserved\n' "$target"
