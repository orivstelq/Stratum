#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 3 ]]; then
  printf '%s\n' 'Usage: scripts/smoke-release.sh VERSION COMMIT PACKAGE_DIRECTORY' >&2
  exit 2
fi
version=$1 commit=$2
script_dir=$(cd "$(dirname "$0")" && pwd -P)
export GOTOOLCHAIN=local GOTELEMETRY=off
cd "$3"
case "$(uname -s):$(uname -m)" in
  Linux:x86_64) target=linux-amd64 ;;
  Darwin:arm64) target=darwin-arm64 ;;
  *) printf '%s\n' 'Unsupported native smoke-test platform' >&2; exit 2 ;;
esac
# Check the inventory before trusting a checksum manifest that could omit a file.
expected_linux="stratum-$version-linux-amd64.tar.gz"
expected_mac="stratum-$version-darwin-arm64.tar.gz"
awk -v linux="$expected_linux" -v mac="$expected_mac" '
  NF != 2 || length($1) != 64 || $1 !~ /^[0-9a-f]+$/ {exit 1}
  $2 == linux {l++; next} $2 == mac {m++; next} {exit 1}
  END {if (l != 1 || m != 1 || NR != 2) exit 1}' SHA256SUMS
if command -v sha256sum >/dev/null; then
  sha256sum -c SHA256SUMS
else
  shasum -a 256 -c SHA256SUMS
fi

name=stratum-$version-$target
for target_archive in "$expected_linux" "$expected_mac"; do
  go run "$script_dir/archive.go" --verify "$PWD/$target_archive" "${target_archive%.tar.gz}" "$script_dir/release-inventory.txt"
done
gzip -t "$name.tar.gz"
scratch=$(mktemp -d "${TMPDIR:-/tmp}/stratum release.XXXXXX")
scratch=$(cd "$scratch" && pwd -P)
trap 'rm -rf "$scratch"' EXIT
tar -xzf "$name.tar.gz" -C "$scratch"
root=$scratch/$name
for executable in stratum stratum-gate gate-summary; do test -x "$root/$executable"; done
for required in LICENSE THIRD_PARTY_NOTICES.md docs/gate-contract.md docs/gate-adoption.md docs/gate-phase-2.md scripts/gate-review.sh examples/gate/base/stratum.toml examples/gate/candidate/stratum.toml examples/gate/trusted/review.toml; do test -s "$root/$required"; done
description=$(file -b "$root/stratum")
printf '%s\n' "$description"
case "$target" in
  linux-amd64) [[ $description == *"ELF 64-bit"*x86-64* ]] ;;
  darwin-arm64) [[ $description == *Mach-O*arm64* ]] ;;
esac
mkdir "$scratch/bin"
for executable in stratum stratum-gate gate-summary; do install -m 0755 "$root/$executable" "$scratch/bin/$executable"; done
bin=$scratch/bin/stratum
cd "$root/examples/quickstart"
actual=$(env -i "$bin" --version)
printf '%s\n' "$actual"
[[ $actual == "stratum $version (commit $commit)" ]]
explanation=$(env -i "$bin" explain /service/workers --env production)
printf '%s\n' "$explanation"
[[ $explanation == '"/service/workers" int 4'$'\n'* ]]
change=$(env -i "$bin" diff base production)
printf '%s\n' "$change"
[[ $change == 'changed "/service/workers" old int 2 new int 4' ]]
verification=$(env -i "$bin" verify --env production --json)
printf '%s\n' "$verification"
[[ $verification == '{"status":"ok","schema":"validated"}' ]]
all=$(env -i "$bin" verify --all --json)
printf '%s\n' "$all"
[[ $all == '{"status":"ok","environments":[{"environment":"base","status":"ok","schema":"not_configured"},{"environment":"production","status":"ok","schema":"validated"}]}' ]]
status=0
ci_change=$(env -i "$bin" diff base production --fail-on-change) || status=$?
[[ $status == 1 && $ci_change == "$change" ]]
env -i "$bin" diff base base --fail-on-change
child=$(env -i "$bin" run --env production -- /usr/bin/printenv SERVICE_WORKERS)
printf '%s\n' "$child"
[[ $child == 4 ]]
gate_bin=$scratch/bin/stratum-gate
summary_bin=$scratch/bin/gate-summary
actual=$(env -i "$gate_bin" --version)
printf '%s\n' "$actual"
[[ $actual == "stratum-gate $version (commit $commit; policy/report v1)" ]]
examples=$root/examples/gate
goldens=$root/cmd/stratum-gate/testdata
for entry in 'production 0 allowed.json' 'outside 1 outside.json' 'logging_off 1 logging.json' 'sensitive 1 sensitive.json' 'schema_failed 2 schema-failed.err' 'incomplete 2 incomplete.err'; do
  read -r environment expected fixture <<<"$entry"
  result=0
  env -i PATH=/usr/bin:/bin bash "$root/scripts/gate-review.sh" "$gate_bin" "$summary_bin" "$examples/base/stratum.toml" production "$examples/candidate/stratum.toml" "$environment" "$examples/trusted/review.toml" "$scratch/review-$environment" || result=$?
  [[ $result == "$expected" ]]
  if [[ $result == 2 ]]; then
    test ! -s "$scratch/review-$environment/decision.json"
    cmp "$goldens/$fixture" "$scratch/review-$environment/diagnostic.txt"
  else
    cmp "$goldens/$fixture" "$scratch/review-$environment/decision.json"
    test ! -s "$scratch/review-$environment/diagnostic.txt"
  fi
  test -s "$scratch/review-$environment/review.md"
done
# Invalid option and unchanged examples from an empty environment.
result=0
env -i "$gate_bin" --timeout 1ms --base-manifest "$examples/base/stratum.toml" --base-env production --candidate-manifest "$examples/base/stratum.toml" --candidate-env production --policy "$examples/trusted/review.toml" --json >"$scratch/invalid.out" 2>"$scratch/invalid.err" || result=$?
[[ $result == 2 && ! -s "$scratch/invalid.out" && -s "$scratch/invalid.err" ]]
env -i PATH=/usr/bin:/bin bash "$root/scripts/gate-review.sh" "$gate_bin" "$summary_bin" "$examples/base/stratum.toml" production "$examples/base/stratum.toml" production "$examples/trusted/review.toml" "$scratch/review-same"
cmp "$goldens/same.json" "$scratch/review-same/decision.json"
# Exercise the shipped internal confined worker and wrapper on separate,
# maintainer-controlled local fixture roots. Linux host isolation is a distinct
# qualification; this native smoke validates the actual packed programs.
confined=$scratch/confined
mkdir -p "$confined"/{base,candidate,trusted}
cp "$examples/base/service.toml" "$confined/base/service.toml"
cp "$examples/candidate/allowed.toml" "$confined/candidate/service.toml"
for role in base candidate; do
  cp "$examples/$role/schema.json" "$confined/$role/schema.json"
  printf 'version=1\n[environments.production]\nlayers=["service.toml"]\nschema="schema.json"\n' > "$confined/$role/stratum.toml"
done
cp "$examples/trusted/review.toml" "$confined/trusted/review.toml"
env -i PATH=/usr/bin:/bin bash "$root/scripts/gate-review.sh" --confined "$confined/base" "$confined/candidate" "$confined/trusted" "$gate_bin" "$summary_bin" stratum.toml production stratum.toml production review.toml "$scratch/review-confined"
cmp "$goldens/allowed.json" "$scratch/review-confined/decision.json"
test ! -s "$scratch/review-confined/diagnostic.txt"
printf 'version=1\n[environments.production]\nlayers=["../base/service.toml"]\nschema="schema.json"\n' > "$confined/candidate/refused.toml"
result=0
env -i PATH=/usr/bin:/bin bash "$root/scripts/gate-review.sh" --confined "$confined/base" "$confined/candidate" "$confined/trusted" "$gate_bin" "$summary_bin" stratum.toml production refused.toml production review.toml "$scratch/review-confined-refused" || result=$?
[[ $result == 2 && ! -s "$scratch/review-confined-refused/decision.json" && -s "$scratch/review-confined-refused/diagnostic.txt" && -s "$scratch/review-confined-refused/review.md" ]]
for executable in stratum stratum-gate gate-summary; do
  rm "$scratch/bin/$executable"
  test ! -e "$scratch/bin/$executable"
done
