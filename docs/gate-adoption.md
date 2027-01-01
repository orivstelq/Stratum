# Adopting Stratum Gate

Use an explicit trusted policy from the reviewer and independently supplied manifest snapshots. The deterministic decision contains effective terminal changes, kinds, rules and reasons. Record the source revision identifiers separately. Govern the policy, binary, renderer and workflow through protected ownership independent of candidate edits.

```mermaid
flowchart LR
  A[Trusted baseline snapshot] --> G[Trusted Gate supervisor]
  P[Independent trusted policy] --> G
  C[Candidate snapshot] --> G
  G --> W[Bounded local worker]
  W --> G
  G --> R[Canonical decision and exit status]
  R --> S[Trusted Markdown renderer]
  S --> H[Reviewer / required check]
```

## Local example

```sh
mkdir -p bin
export GOTOOLCHAIN=local GOTELEMETRY=off
go build -o bin/stratum-gate ./cmd/stratum-gate
go build -o bin/gate-summary ./scripts/gate-summary
bash scripts/gate-review.sh bin/stratum-gate bin/gate-summary \
  examples/gate/base/stratum.toml production examples/gate/candidate/stratum.toml production \
  examples/gate/trusted/review.toml bin/review-allowed
cat bin/review-allowed/review.md
```

Use a fresh output directory for each run. The wrapper captures Gate's status before formatting and produces `decision.json`, `diagnostic.txt`, `exit-status`, and `review.md`. The summary treats missing, malformed, inconsistent, incomplete or noncanonical reports as operational failures. It escapes identifiers and never includes values or a full diff. The wrapper exits 0 only for a complete allowed report and successful rendering. Denial exits 1 and operational failures exit 2. Replacing the fourth argument is a baseline environment change; replace the sixth argument to exercise `outside`, `logging_off`, `sensitive`, `schema_failed`, `incomplete`, `unreviewed` or `base` candidate environments. The last is equal effective values and succeeds when its referenced base fixture is present.

For text without Markdown run the same Gate flags without `--json`. Exact outputs are the [binary fixtures](../cmd/stratum-gate/testdata). The [contract](gate-contract.md) lists every stable reason and limit.

## Policy cookbook

| Goal | Rule or practice |
| --- | --- |
| Scale within a cap | Grant exact `/service/workers`, `changes = ["changed"]`, `kind = "int"`, `min = 1`, `max = 8` |
| Protect a whole subtree | Deny `/logging` with `scope = "subtree"` |
| Add a nullable terminal | Grant exact path, `changes = ["added"]`, `kind = "null"` |
| Type transition | Grant `changed`, expected `kind` and exact `from_kind` |
| Terminal/branch transition | Explicit grants for each added and removed terminal with `structural = true` |
| Require schemas | Keep `require_schemas = true`; review schema changes separately |
| Sensitive values | Every sensitive change denies, including classification-only and reference identity changes |

The `gate-summary` renderer maps reason codes to the next review action. To diagnose exit 2, check the safe side/schema statuses, explicitly supplied host mappings, policy syntax, timeout, input and report limits. Consult the ordinary trusted Stratum `verify` and `explain` commands privately when deeper source evidence is needed. A failed or incomplete check cannot authorize a change.

## Choose the appropriate check

| Tool | Use |
| --- | --- |
| `stratum diff --fail-on-change` | Fast deterministic drift status with ordinary typed diff semantics |
| `stratum verify` | Schema and resolution checks on a selected environment |
| `stratum-gate` | External exact typed grants/denies and sensitivity-aware authorization across snapshots |
| General policy tool | Cross-resource relationships, source-level policy, arbitrary predicates or controls outside Gate's strictly typed rules |

Review exports, child commands, schemas, source provenance, execution behavior and unchanged reference rotation separately. Gate does not confer signing authority or validate changes to those areas. Policy authors must keep identifiers and pointer keys free of confidential data.

## CI authority and boundary

The [manual workflow example](../examples/gate/workflow/trusted-review.yml) is deliberately outside `.github/workflows`. It uses immutable reviewed 40-character commit IDs, read-only permissions, pinned actions, no persisted checkout credentials, and separate materialized revision directories. The baseline builds the gate, summary and wrapper, and supplies the policy. The candidate supplies only configuration fixtures. Dependencies are fetched and verified during the trusted build; evaluation performs no dependency fetch. CI output records both commit IDs outside the decision. An outer job timeout and outer command timeout are distinct from the worker deadline.

The shown workflow is suitable only for operator-reviewed trusted fixtures. The original manifest permits absolute paths, parent traversal and symlinks. Separate snapshots and removed write bits do not constrain reads to those directories. No hard job memory cap, network isolation or adversarial-path confinement is qualified for this hosted example. A Go heap target is soft. The runner's Linux cgroup memory and CPU controls must be independently verified before relying on them. The native macOS worker has no equivalent hard heap cap.

Before accepting externally supplied candidate content, independently implement and verify a read-only, network-disabled isolated evaluator with only intended input mounts and minimal runtime, no credentials or Docker socket, explicit CPU, memory and time limits, and isolated temporary storage. Even that boundary does not constitute path confinement within the mounted files. Do not enable the example on arbitrary fork content. Required check ownership and protected branches or an externally owned workflow must prevent candidate changes from changing the gate, policy, renderer, required status, or workflow. A normal candidate-modifiable workflow is not independent enforcement. No repository settings have been changed.

## Compatibility and qualification

| Surface | Phase 2 |
| --- | --- |
| Manifest v1, existing CLI, JSON and process behavior | Existing Stratum contract preserved |
| Gate policy/report v1 | Existing decisions, exit statuses and deterministic JSON preserved; supervised review adds deadline and safe operational diagnostics |
| macOS arm64 | Native local qualification in the candidate report |
| Linux amd64 | Native qualification requires an authorized Linux host; cross-build is build evidence |
| Installation | Separate `stratum`, `stratum-gate` and `gate-summary` in the candidate archive; existing Stratum path preserved |

## Phase 3 qualification and demonstration

Open the [recorded-output interactive demo](../site/index.html) from a local checkout or extracted candidate archive. It contains actual synthetic binary and summary output, no live evaluation or external assets. The generator compares recorded decision streams with checked-in goldens and supports `--check` to detect drift.

The opt-in isolation harness `scripts/qualify-isolation.sh` is deliberately outside distributable archives. It requires a disposable native Linux amd64 host with an existing rootless Podman installation and cgroup v2, and fails preflight elsewhere. Its helper is synthetic-only. The planned observations include effective cgroup values, bounded CPU throttling and low-cap memory failure, read-only mounts, an outside marker, local network positive/negative controls, independent trusted policy, cleanup and absolute/parent/symlink cross-root cases. Its source is prepared for independent qualification; this Mac cannot establish native Linux enforcement. The harness intentionally exits non-approval until independent review and origin confinement are verified. Host containment alone would still allow candidate references to other mounted roots. No external-candidate enforcement is enabled.

The same-repository Phase 3 qualification PR has a separate `synthetic-isolation-host-only` job. It runs the harness with `--host-controls` on a disposable standard Linux runner, recording enforcement observations and the three cross-root results in job logs. The status covers synthetic host controls only. The default harness still exits with a blocked qualification disposition, and the PR job cannot serve as independent authority for external input.
