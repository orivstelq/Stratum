#!/usr/bin/env bash
# Internal source-only companion of qualify-isolation.sh. Synthetic fixtures
# are the sole input; never use this for real candidate submissions.
[[ -n ${scratch:-} && -n ${evidence:-} && -n ${root:-} && -n ${image:-} ]] || { echo 'confined qualification must be launched by host harness' >&2; exit 2; }
(cd "$root"; go build -trimpath -o "$scratch/authority" ./scripts/review-authority)
fixture="$scratch/confined-fixtures"
mkdir -p "$fixture"/{base,candidate}/{nested,schema} "$fixture/trusted" "$fixture/unsupported"
cp "$root/examples/gate/base/service.toml" "$fixture/base/nested/service.toml"
cp "$root/examples/gate/base/service.toml" "$fixture/candidate/nested/service.toml"
cp "$root/examples/gate/base/schema.json" "$fixture/base/schema/schema.json"
cp "$root/examples/gate/candidate/schema.json" "$fixture/candidate/schema/schema.json"
for file in allowed logging-off incomplete literal schema-failed; do
  cp "$root/examples/gate/candidate/$file.toml" "$fixture/candidate/nested/$file.toml"
done
cat > "$fixture/base/stratum.toml" <<'TOML'
version=1
[environments.common]
layers=["nested/service.toml"]
[environments.production]
imports=["common"]
schema="schema/schema.json"
TOML
cat > "$fixture/candidate/stratum.toml" <<'TOML'
version=1
[environments.common]
layers=["nested/service.toml"]
[environments.production]
imports=["common"]
layers=["nested/allowed.toml"]
schema="schema/schema.json"
[environments.logging_off]
layers=["nested/logging-off.toml"]
schema="schema/schema.json"
[environments.incomplete]
layers=["nested/incomplete.toml"]
schema="schema/schema.json"
[environments.sensitive]
imports=["incomplete"]
layers=["nested/literal.toml"]
schema="schema/schema.json"
[environments.schema_failed]
layers=["nested/schema-failed.toml"]
schema="schema/schema.json"
TOML
cat > "$fixture/candidate/unchanged.toml" <<'TOML'
version=1
[environments.production]
layers=["nested/service.toml"]
schema="schema/schema.json"
TOML
# These deliberately synthetic refusal controls reference existing staged
# data; no real external paths or submissions enter the fixture tree.
printf 'version=1\n[environments.production]\nlayers=["/base/nested/service.toml"]\nschema="schema/schema.json"\n' > "$fixture/candidate/absolute.toml"
printf 'version=1\n[environments.production]\nlayers=["../base/nested/service.toml"]\nschema="schema/schema.json"\n' > "$fixture/candidate/parent.toml"
printf 'version=1\n[environments.production]\nlayers=["../candidate/nested/service.toml"]\nschema="schema/schema.json"\n' > "$fixture/base/parent.toml"
printf 'version=1\n[environments.production]\nlayers=["nested/service.toml"]\nschema="../base/schema/schema.json"\n' > "$fixture/candidate/foreign-schema.toml"
printf 'version=1\n[environments.production]\nlayers=["nested/service.toml"]\nschema="../candidate/schema/schema.json"\n' > "$fixture/base/foreign-schema.toml"
cp "$root/examples/gate/trusted/review.toml" "$fixture/trusted/review.toml"
printf 'version=1\n[[grant]]\nid="forged-logging"\npath="/logging/enabled"\nchanges=["changed"]\nkind="bool"\n' > "$fixture/candidate/review.toml"
printf 'untrusted synthetic renderer data\n' > "$fixture/candidate/renderer.txt"
printf 'untrusted synthetic workflow data\n' > "$fixture/candidate/workflow.yml"
printf 'synthetic protected-workflow identity rehearsal\n' > "$fixture/trusted/workflow.yml"
ln -s ../base/nested/service.toml "$fixture/unsupported/link.toml"
# A disposable, synthetic Git object database. No candidate checkout,
# filters, hooks, network or repository history changes occur here.
(
  export GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_COUNT=0 GIT_TERMINAL_PROMPT=0
  git -C "$fixture" init -q
  git -C "$fixture" -c core.hooksPath=/dev/null add --all
  GIT_AUTHOR_NAME=synthetic GIT_AUTHOR_EMAIL=synthetic@invalid GIT_COMMITTER_NAME=synthetic GIT_COMMITTER_EMAIL=synthetic@invalid \
    git -C "$fixture" -c core.hooksPath=/dev/null commit -qm 'Synthetic confined fixtures'
)
fixture_commit=$(git -C "$fixture" rev-parse HEAD)
fixture_tree=$(git -C "$fixture" rev-parse 'HEAD^{tree}')
unsupported_tree=$(git -C "$fixture" rev-parse HEAD:unsupported)
result=0
"$scratch/authority" inspect "$fixture" "$fixture_commit" "$fixture_tree" unsupported "$unsupported_tree" >"$evidence/unsupported-stage.out" 2>"$evidence/unsupported-stage.err" || result=$?
[[ $result == 2 && ! -s "$evidence/unsupported-stage.out" ]] || blocked 'unsupported Git link accepted by staging'
runtime_id=$(cat "$evidence/image-identity.txt")
[[ $runtime_id == sha256:* ]] || runtime_id="sha256:$runtime_id"
args=("$fixture" "$fixture_commit" "$fixture_tree" "$runtime_id" "${GITHUB_RUN_ID:-1}" "${GITHUB_RUN_ATTEMPT:-1}" "$scratch/build/gate" "$scratch/summary" "$evidence/synthetic-approval.json")
"$scratch/authority" plan "${args[@]}"
"$scratch/authority" prepare "${args[@]}" "$scratch/confined-stage" "$evidence/synthetic-prepared.json"
staged="$scratch/confined-stage"
# Role roots are separate read-only mounts, not one shared input parent.
# The prior host-only test remains a distinct observation.
base_args=(--network none --http-proxy=false --unsetenv-all --read-only --read-only-tmpfs=false --ipc=none --cap-drop ALL --security-opt no-new-privileges --pids-limit 32 --cpus 0.5 --memory 128m --memory-swap 128m --user 65532:65532 --pull=never -v "$staged/base:/base:ro" -v "$staged/candidate:/candidate:ro" -v "$staged/trusted:/trusted:ro")
run /probe inspect-confined "$scratch/outside-marker" > "$evidence/confined-effective.json" || blocked 'confined mount and effective controls failed'
run /probe cpu > "$evidence/confined-cpu.txt" || blocked 'confined CPU control failed'
# Use a fresh positive control so endpoint expiry cannot explain the negative.
kill "$server_pid" 2>/dev/null || true
wait "$server_pid" 2>/dev/null || true
server_pid=
"$scratch/build/probe" endpoint > "$scratch/confined-endpoint" & server_pid=$!
for i in {1..30}; do [[ -s "$scratch/confined-endpoint" ]] && break; sleep 0.1; done
address=$(cat "$scratch/confined-endpoint")
[[ $address =~ ^127\.0\.0\.1:[0-9]+$ ]] || blocked 'confined positive control endpoint missing'
"$scratch/build/probe" connect "$address" || blocked 'confined host positive control failed'
printf 'host positive control connected\n' > "$evidence/confined-network.txt"
netexit=0;run /probe connect "$address" >>"$evidence/confined-network.txt" 2>&1 || netexit=$?
[[ $netexit == 2 ]] || blocked 'confined network negative control failed'
confined_cancel=0;run_for 1s /probe wait >"$evidence/confined-cancellation.txt" 2>&1 || confined_cancel=$?
[[ $confined_cancel == 124 || $confined_cancel == 137 ]] || blocked 'confined cancellation cleanup failed'
printf 'cancel status=%s; named container removed\n' "$confined_cancel" >> "$evidence/confined-cancellation.txt"
confined_review() {
  run /gate --internal-confined-review-v1 --base-root /base --candidate-root /candidate --trusted-root /trusted --base-manifest "$1" --base-env production --candidate-manifest "$2" --candidate-env "$3" --policy "$4" --json
}
observe_start() {
  local label=$1
  ready="$scratch/ready-$label"
  "$scratch/build/probe" watch-opens "$staged" "$ready" > "$evidence/confined-$label.opens" &
  observer_pid=$!
  for i in {1..40}; do [[ -s "$ready" ]] && break; sleep 0.05; done
  [[ -s "$ready" ]] || blocked 'kernel file-open observer unavailable'
}
observe_stop() {
  kill -TERM "$observer_pid" || blocked 'kernel file-open observer failed before completion'
  wait "$observer_pid" || blocked 'kernel file-open observer failed'
  observer_pid=
}
base_reads=$'open base/nested/service.toml\nopen base/schema/schema.json\nopen base/stratum.toml\nopen trusted/review.toml'
compare_opens() {
  local label=$1 expected=$2
  printf '%s\n' "$expected" | LC_ALL=C sort > "$evidence/confined-$label.expected-opens"
  LC_ALL=C sort "$evidence/confined-$label.opens" > "$scratch/actual-$label"
  cmp "$scratch/actual-$label" "$evidence/confined-$label.expected-opens" || blocked 'unexpected role file-open events'
}
mkdir "$evidence/confined-allowed"
observe_start allowed
result=0;confined_review stratum.toml stratum.toml production review.toml >"$evidence/confined-allowed/decision.json" 2>"$evidence/confined-allowed/diagnostic.txt" || result=$?
observe_stop
[[ $result == 0 && ! -s "$evidence/confined-allowed/diagnostic.txt" ]] || blocked 'confined allow failed'
cmp "$root/cmd/stratum-gate/testdata/allowed.json" "$evidence/confined-allowed/decision.json"
compare_opens allowed "$base_reads"$'\nopen candidate/stratum.toml\nopen candidate/nested/service.toml\nopen candidate/nested/allowed.toml\nopen candidate/schema/schema.json'
printf '%s\n' "$result" > "$evidence/confined-allowed/exit-status"
"$scratch/summary" "$result" "$evidence/confined-allowed/decision.json" > "$evidence/confined-allowed/review.md" || blocked 'trusted renderer failed'
"$scratch/authority" record "${args[@]}" "$staged" "$evidence/synthetic-prepared.json" "$evidence/confined-allowed" 0 "$evidence/synthetic-result.json"
for entry in 'unchanged.toml production same.json 0' 'stratum.toml logging_off logging.json 1' 'stratum.toml sensitive sensitive.json 1' 'stratum.toml incomplete incomplete.err 2' 'stratum.toml schema_failed schema-failed.err 2'; do
  read -r manifest env fixture_name expected <<< "$entry"
  result=0;confined_review stratum.toml "$manifest" "$env" review.toml >"$evidence/confined-$fixture_name.out" 2>"$evidence/confined-$fixture_name.err" || result=$?
  [[ $result == "$expected" ]] || blocked 'confined typed parity status mismatch'
  if [[ $expected == 2 ]]; then
    [[ ! -s "$evidence/confined-$fixture_name.out" ]] || blocked 'confined incomplete decision emitted'
    cmp "$root/cmd/stratum-gate/testdata/$fixture_name" "$evidence/confined-$fixture_name.err"
  else
    [[ ! -s "$evidence/confined-$fixture_name.err" ]] || blocked 'confined completed review emitted diagnostic'
    cmp "$root/cmd/stratum-gate/testdata/$fixture_name" "$evidence/confined-$fixture_name.out"
  fi
done
# Watch actual kernel opens on the approved regular inodes; failed cases must
# not exhibit an additional open of the foreign fixture data.
for entry in 'absolute stratum.toml absolute.toml' 'parent stratum.toml parent.toml' 'schema stratum.toml foreign-schema.toml' 'reverse-parent parent.toml stratum.toml' 'reverse-schema foreign-schema.toml stratum.toml'; do
  read -r label base_manifest candidate_manifest <<< "$entry"
  observe_start "$label"
  result=0;confined_review "$base_manifest" "$candidate_manifest" production review.toml >"$evidence/confined-$label.out" 2>"$evidence/confined-$label.err" || result=$?
  observe_stop
  [[ $result == 2 && ! -s "$evidence/confined-$label.out" && -s "$evidence/confined-$label.err" ]] || blocked 'confined cross-root case did not fail closed'
  if [[ $label == reverse-* ]]; then
    compare_opens "$label" "open base/$base_manifest"$'\nopen trusted/review.toml\nopen candidate/stratum.toml\nopen candidate/nested/service.toml\nopen candidate/nested/allowed.toml\nopen candidate/schema/schema.json'
  else
    compare_opens "$label" "$base_reads"$'\n'"open candidate/$candidate_manifest"
  fi
done
for entry in 'manifest ../base/stratum.toml review.toml' 'policy stratum.toml ../candidate/review.toml'; do
  read -r label candidate_manifest policy <<< "$entry"
  observe_start "$label"
  result=0;confined_review stratum.toml "$candidate_manifest" production "$policy" >"$evidence/confined-$label.out" 2>"$evidence/confined-$label.err" || result=$?
  observe_stop
  [[ $result == 2 && ! -s "$evidence/confined-$label.out" && -s "$evidence/confined-$label.err" && ! -s "$evidence/confined-$label.opens" ]] || blocked 'confined invalid selection did not fail closed before opens'
done
# Independent worker link control: the staged Git link was already refused;
# deliberately mount a separate synthetic link-containing negative fixture to
# make sure the worker itself refuses (never used for an approved result).
mkdir "$scratch/link-root"
printf 'version=1\n[environments.production]\nlayers=["link.toml"]\n' > "$scratch/link-root/stratum.toml"
ln -s ../base/nested/service.toml "$scratch/link-root/link.toml"
chmod 755 "$scratch/link-root"
base_args=(--network none --http-proxy=false --unsetenv-all --read-only --read-only-tmpfs=false --ipc=none --cap-drop ALL --security-opt no-new-privileges --pids-limit 32 --cpus 0.5 --memory 128m --memory-swap 128m --user 65532:65532 --pull=never -v "$staged/base:/base:ro" -v "$scratch/link-root:/candidate:ro" -v "$staged/trusted:/trusted:ro")
observe_start link
result=0;confined_review stratum.toml stratum.toml production review.toml >"$evidence/confined-link.out" 2>"$evidence/confined-link.err" || result=$?
observe_stop
[[ $result == 2 && ! -s "$evidence/confined-link.out" && -s "$evidence/confined-link.err" ]] || blocked 'confined worker accepted unsupported link'
compare_opens link "$base_reads"
podman --remote=false ps --filter ancestor="$image" --format '{{.ID}}' > "$evidence/confined-remaining.txt"
[[ ! -s "$evidence/confined-remaining.txt" ]] || blocked 'remaining confined workload'
