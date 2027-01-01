#!/usr/bin/env bash
# Trusted fixtures or separately isolated snapshots only. Use trusted binaries
# and this script from the trusted baseline, never the candidate directory.
set -eu
if [[ $# != 8 ]]; then
  echo 'Usage: gate-review.sh GATE SUMMARY BASE_MANIFEST BASE_ENV CANDIDATE_MANIFEST CANDIDATE_ENV POLICY NEW_OUTPUT_DIRECTORY' >&2
  exit 2
fi
gate_bin=$1 summary_bin=$2 base_manifest=$3 base_env=$4 candidate_manifest=$5 candidate_env=$6 policy=$7 output=$8
if ! mkdir "$output"; then exit 2; fi
review_exit=0
"$gate_bin" --base-manifest "$base_manifest" --base-env "$base_env" \
  --candidate-manifest "$candidate_manifest" --candidate-env "$candidate_env" \
  --policy "$policy" --timeout 30s --json >"$output/decision.json" 2>"$output/diagnostic.txt" || review_exit=$?
printf '%s\n' "$review_exit" >"$output/exit-status" || exit 2
# Completed Gate decisions require empty stderr and a full report. Preserve
# the real process code in exit-status even when transport is inconsistent.
summary_input=$review_exit
if [[ ( $review_exit == 0 || $review_exit == 1 ) && -s "$output/diagnostic.txt" ]]; then summary_input=2; fi
summary_exit=0
"$summary_bin" "$summary_input" "$output/decision.json" >"$output/review.md" || summary_exit=$?
if [[ ! -s "$output/review.md" ]]; then exit 2; fi
if [[ $summary_input == 0 && $summary_exit == 0 ]]; then exit 0; fi
if [[ $summary_input == 1 && $summary_exit == 1 ]]; then exit 1; fi
exit 2
