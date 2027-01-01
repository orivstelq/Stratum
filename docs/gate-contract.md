# Stratum Gate policy and report version 1

`stratum-gate` is an opt-in local companion. Policy and report versions are independent of the manifest version and Stratum release.

## Policy schema

An explicit trusted TOML file contains `version = 1`, optional `require_schemas` (boolean, default true), and optional arrays of `[[grant]]` and `[[deny]]` tables. An empty policy denies all effective changes. A grant has required `id`, `path`, `changes` (nonempty unique subset of `added`, `removed`, `changed`) and `kind` (`null`, `map`, `array`, `string`, `bool`, `int`, `float`). The kind refers to the new terminal, or the old terminal for removal. `map` refers to an empty map. Grant paths are non-root terminal pointers. One grant per path. Optional `from_kind` explicitly permits a kind flip from that kind to `kind`; this requires exactly `changes = ["changed"]` and a different kind. Optional `structural = true` authorizes additions/removals that cross a terminal/nonterminal boundary; it requires only addition/removal kinds. Without it, structural changes are denied. Optional inclusive `min`/`max` are exact TOML int64 values and apply only to new integers; removal cannot be included when bounds are set. A deny has required `id`, `path` and `scope` (`exact` or `subtree`). Root is a valid deny path. IDs contain 1–64 ASCII letters, digits, underscores or hyphens, and are unique across all rules. Duplicate deny path/scope pairs are rejected. Overlapping denies and grants are evaluated with deny precedence.

Limits: policy and explicit host snapshot each 256 KiB, up to 256 total rules, pointers at most 4,096 bytes with at most 63 decoded segments, 4,096 decisions, and 4 MiB rendered report. Existing resolution and schema limits apply independently per side. Inputs beyond limits fail closed.

Decision precedence (first applicable reason): `sensitive_change`, `explicit_deny`, `root_change`, `unmatched_change`, `change_not_granted`, `kind_mismatch`, `type_flip`, `structural_change`, `integer_out_of_bounds`, `granted`. Metadata-only changes use `sensitivity_changed` as their change label and always deny. No changes permit approval after both prerequisite checks pass. An operational failure exits 2 and suppresses approval.

## Invocation and trust

```sh
stratum-gate --base-manifest old/stratum.toml --base-env production \
  --candidate-manifest new/stratum.toml --candidate-env production \
  --policy trusted/review.toml --json
```

All five named options are required. `--json` selects machine output. Options accept `--option VALUE` and `--option=VALUE`. `--help` (or `-h`) and `--version` work alone. The version line includes the build version, real commit with dirty suffix when available, and `policy/report v1`, followed by a newline. Positional arguments, repeated options, unknown options and mixtures of help/version with review options fail usage validation. Both manifests may name the same file with two different environments, or two independent files with the same environment name. Each is loaded and resolved once from its own manifest directory. The companion never invokes Git, a checkout, a child process, or a network client. No policy is discovered from either manifest.

The default host snapshot is empty. For explicit ordinary host mappings, `--host-snapshot PATH` reads a trusted local TOML file with top-level environment variable names mapped to strings (for example `REGION = "west"`). Both sides receive the same read-only snapshot. The process environment is ignored for resolution. Required missing mappings fail closed. Do not put secret material in the snapshot. References in layer files remain unresolved, even when the snapshot contains their names.

Review scope is effective resolved terminal values and winning sensitivity classification. Source-only changes, schema edits, exports, environment inheritance, child invocation and provenance changes with equal values and sensitivity are outside the comparison. Reference identity changes are sensitive changes. An unchanged reference offers no evidence about external rotation. Sensitive literals and declared secret names never appear in the report, and no value is hashed. Keys, environment names and trusted rule IDs are identifiers visible to reviewers and must not contain confidential material. Ordinary literals and host mappings are not automatically classified as sensitive, but the companion omits all value payloads from its output.

Validation uses each side's configured schema, including offline compilation and existing Stratum input accounting. Both schemas are required by default. `require_schemas = false` permits an absent schema, never an incomplete or failed configured schema. Candidate schema validation is supplemental and candidate-controlled; the authorization rules must be provided independently by a trusted reviewer. The CLI has the same trusted-local-file assumptions as Stratum, including absolute layer paths and symlinks, and can read any regular file the current user can access when referenced by a manifest. Use stable snapshots and a trusted policy outside the candidate's control. The worker deadline bounds the complete review, including schema compilation and evaluation. Filesystem isolation and a hard native heap cap require an independently qualified boundary. See [adoption](gate-adoption.md).

## Structural decisions

An added terminal has `old_kind: null`, a removed terminal has `new_kind: null`. A present null has kind `"null"`. Arrays are single terminals, and rule pointers cannot address their indices. An empty map has kind `map`. Nonempty maps are branches. A change from a terminal to a branch or the reverse produces separate sorted removal/addition decisions. Each needs its own exact grant with `structural = true`. A grant resolving to only a nonterminal or a descendant of a scalar or array terminal in the two snapshots is invalid; an absent path on both sides may be retained for future additions when neither side has a scalar or array ancestor. Denials may cover nonterminal subtrees. A path beneath an array can be evaluated only when it addresses a real map terminal or (for a deny) a map branch on the other side. This never indexes the array. A root terminal change denies because root grants are forbidden. Exact type flips are denied unless the grant names the precise prior kind using `from_kind`.

## Exit and stream contract

| Exit | stdout | stderr |
| --- | --- | --- |
| 0 | One complete allowed v1 JSON document and newline with `--json`, or the equivalent text report. Help and version also exit 0. | Empty |
| 1 | One complete denied v1 JSON document and newline, or text report. | Empty |
| 2 | Empty for usage, input, schema, policy, evaluation or render failures. A write failure may leave a partial report. | One safe diagnostic with `stratum-gate: ` prefix and newline |

Consumers must require the exit status, a complete report, and (for JSON) understood version and status before accepting a decision. Partial or failed writes never produce exit 0. If SIGPIPE occurs when writing a broken stdout pipe, the command handles the write failure and returns 2. SIGINT and SIGTERM request cancellation and produce exit 2 after the worker is reaped. Uncatchable termination can produce an OS signal status.

The JSON object fields are `version` (1), `status` (`allowed` or `denied`), `base`, `candidate`, `decisions`, and `summary`. Each side has `environment` and `schema` (`validated` or `not_configured` for completed reports). Decisions appear in lexical escaped pointer order. Each has `path`, `change` (`added`, `removed`, `changed`, `sensitivity_changed`), `old_kind`, `new_kind`, `structural`, lexically sorted `rule_ids`, `allowed`, and `reason`. Summary has `changes`, `allowed` and `denied` counts. Arrays are present even when empty. All matching deny and grant IDs appear, including a grant failing its constraints. A sensitivity change alongside an ordinary change is represented once with the ordinary change label and reason `sensitive_change`.

Usage errors describe the invalid option category without echoing its contents. Policy/snapshot errors use a safe input label and reason. The parent returns a stable operational diagnostic for timeout (`review timed out`), interruption (`review interrupted`), an invalid or oversized request (`invalid or oversized worker request`), worker start or exit failure (`cannot start worker`, `worker failed`), excess response (`worker output limit exceeded`), malformed response or unexpected worker stderr (`invalid worker response`), or blocked/failed output (`cannot write output`). On prerequisite failure the diagnostic records both sides' schema status (`not_checked`, `not_configured`, `validated`, `incomplete`, `failed`) followed by `ok`, `configuration_failed`, `schema_required`, `schema_incomplete`, or `schema_failed`. A failure on either side prevents all policy decisions, including when the other side would have a violation. Parser errors and resolved schema details are suppressed to prevent disclosure of filenames, host identifiers, values or unsafe excerpts. Resource/evaluation errors use safe diagnostics. JSON and text contain no raw values, source filenames or timestamps. Text quotes environment names and paths using Go string literal quoting, and reports a final aggregate line with counts.

## Runnable examples

From the repository root, build using Go 1.27.5 and run the examples below. Golden files contain the exact stdout and stderr including final newlines and are checked against the executable by `TestBinaryGoldens`.

```sh
GOTOOLCHAIN=local GOTELEMETRY=off go build -o bin/stratum-gate ./cmd/stratum-gate
review() {
  bin/stratum-gate --base-manifest examples/gate/base/stratum.toml --base-env production \
    --candidate-manifest examples/gate/candidate/stratum.toml --candidate-env "$1" \
    --policy examples/gate/trusted/review.toml --json
}
review production  # 0, workers 2 to 4
review outside     # 1, workers above cap
review logging_off # 1, subtree deny
review unreviewed  # 1, unmatched addition
review incomplete  # 2, unresolved reference
review sensitive   # 1, sensitive path added after an overridden reference
review schema_failed # 2, schema failure
```

| Example | Exit | Exact stdout | Exact stderr |
| --- | --- | --- | --- |
| Workers 2 to 4 | 0 | [allowed.json](../cmd/stratum-gate/testdata/allowed.json) | Empty |
| Cap exceeded | 1 | [outside.json](../cmd/stratum-gate/testdata/outside.json) | Empty |
| Logging disabled | 1 | [logging.json](../cmd/stratum-gate/testdata/logging.json) | Empty |
| Unreviewed path | 1 | [unreviewed.json](../cmd/stratum-gate/testdata/unreviewed.json) | Empty |
| Same manifest/environment (command below) | 0 | [same.json](../cmd/stratum-gate/testdata/same.json) | Empty |
| Incomplete | 2 | Empty | [incomplete.err](../cmd/stratum-gate/testdata/incomplete.err) |
| Sensitive addition | 1 | [sensitive.json](../cmd/stratum-gate/testdata/sensitive.json) | Empty |
| Failed schema | 2 | Empty | [schema-failed.err](../cmd/stratum-gate/testdata/schema-failed.err) |
| Sensitivity metadata only (command below) | 1 | [metadata.json](../cmd/stratum-gate/testdata/metadata.json) | Empty |
| Allowed, text (remove `--json` from first example) | 0 | [allowed.txt](../cmd/stratum-gate/testdata/allowed.txt) | Empty |

```sh
bin/stratum-gate --base-manifest examples/gate/base/stratum.toml --base-env production \
  --candidate-manifest examples/gate/base/stratum.toml --candidate-env production \
  --policy examples/gate/trusted/review.toml --json
GOTOOLCHAIN=local GOTELEMETRY=off go build -o bin/stratum ./cmd/stratum
bin/stratum --manifest examples/gate/candidate/stratum.toml diff base production --fail-on-change
# Exit 1, ordinary change: changed "/service/workers" old int 2 new int 4
bin/stratum --manifest examples/gate/candidate/stratum.toml diff literal metadata --fail-on-change --json
# Exit 0, stdout: []
bin/stratum-gate --base-manifest examples/gate/candidate/stratum.toml --base-env literal \
  --candidate-manifest examples/gate/candidate/stratum.toml --candidate-env metadata \
  --policy examples/gate/trusted/review.toml --json
# Exit 1, sensitivity_changed
```

## Supervised execution and limits

Phase 2 runs the entire review in a short-lived instance of the same trusted executable. The parent sends a private canonical protocol v1 request over stdin (64 KiB maximum) with only explicit input locators and environment identifiers. Worker argv contains only the private mode selector. The worker resolves both manifests, verifies both schemas and evaluates the trusted policy on those trees without reloading them for the decision. Worker output is one private canonical response of at most 4 MiB plus 1 KiB; any stderr output is a protocol failure and is discarded. Safe diagnostics within valid responses are at most 1 KiB. The worker receives exactly `GOMAXPROCS=2`, `GOMEMLIMIT=512MiB`, `GOTRACEBACK=none`, `GOTELEMETRY=off`, `LC_ALL=C`, and `TZ=UTC`. The Go memory target is soft. The worker never launches a configured command, and no worker recursion occurs. It has no credentials or ambient mappings from the parent environment.

The parent requires successful worker transport exit, exact canonical format, matching environment IDs, valid version, report fields, sorted decisions and rule IDs, consistent counts and decision status. It renders the final report only after this exchange. The private worker mode produces a protocol envelope rather than a public decision. Consumers must invoke the documented review interface and require complete output and the actual public exit status.

`--timeout DURATION` accepts Go durations from `10ms` through `2m`, default `30s`. The supervisor terminates and reaps the worker on expiry or SIGINT/SIGTERM. An additional one-second pipe wait bound covers stuck pipe cleanup. Parent output to pipes and terminals uses nonblocking writes with a two-second deadline per stream, restoring descriptor flags. Short or failed writes exit 2; a partial report must be discarded. Ordinary kernel file I/O and process creation remain subject to OS behavior. The deadline begins before starting the worker, not before CLI process startup. A distinct outer CI timeout should cover startup, parent output, and any kernel-level delays. Native hard heap limits and external-candidate filesystem isolation are outside the companion's capabilities; see the adoption guide for the required external boundary.

Handled timeout and interrupt paths reap the worker. An uncatchable kill of the supervisor itself can bypass cleanup and leave an orphan until the worker exits; use the independent job/process-group timeout for that case. The worker executable's path and all local inputs must be controlled or isolated by the operator.

### Phase 3 transport qualification

Canonical transport validation rejects unknown, duplicate, missing, trailing and inconsistent fields. The parent bounds raw request bytes before encoding, bounds the response envelope while reading, and decodes one decision at a time after checking encoded decision size and total cardinality. Each reason must be consistent with its observable rule IDs, change and kind fields, and aggregate counts must match. The parent checks the worker deadline again after decoding. This is validation of the protocol and public invariants, not a second independent policy evaluation. The trusted worker remains responsible for actual decisions.

Output uses the inherited descriptor without changing its initial blocking state during lookup; nonblocking state is restored after bounded pipe/terminal writes. A retained pipe after worker exit is an operational failure after the Go wait-delay bound. The production worker cannot launch configured commands or descendants; the controlled test pipe holder has a finite lifetime. Worker timeout, output deadline, outer command/job timeout, Go soft memory target, and an external hard resource boundary are distinct controls. Uncatchable supervisor termination remains outside handled cleanup.
