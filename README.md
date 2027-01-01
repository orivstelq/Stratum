# Stratum

Why does production start four workers when the base file says two? Stratum replays local configuration layers in a defined order and shows which file won. Compare environments by typed values, check the result against an offline JSON Schema, then run a command with an explicit environment. All four operations use the same Go binary and manifest.

**[Download v0.3.0](https://github.com/orivstelq/Stratum/releases/tag/v0.3.0)** · [Installation and checksums](docs/installation.md) · [Release verification](docs/release.md)

**Trusted inputs only.** Use configurations, schemas and policies you have reviewed. Gate does not provide independent enforcement for external submissions. See [security boundaries](SECURITY.md).

## Install

Supported release targets are **Linux amd64** and **macOS arm64**. Build from a checkout with Go 1.27.5 or later:

```sh
go install ./cmd/stratum
stratum --version
```

Add the Go install directory to your `PATH` if needed. See [installation](docs/installation.md) for binary installation, checksums, uninstall, and versioned `go install` access requirements.

## Quickstart

From a checkout or extracted archive, run:

```sh
cd examples/quickstart
stratum explain /service/workers --env production
stratum diff base production
stratum verify --env production --json
stratum run --env production -- /usr/bin/printenv SERVICE_WORKERS
```

```text
"/service/workers" int 4
winner file "/…/examples/quickstart/production.yaml":2:12
history int 2 file "/…/examples/quickstart/base.toml"
history int 4 file "/…/examples/quickstart/production.yaml":2:12
changed "/service/workers" old int 2 new int 4
{"status":"ok","schema":"validated"}
4
```

The first history line shows the original value. The second records the override at line 2 of the YAML file. Diff reports this one change regardless of file format or source location. Absolute paths above are abbreviated.

The example manifest imports the base environment, overrides the worker count, validates it, and exports it to the child:

```toml
version = 1

[environments.base]
layers = ["base.toml"]

[environments.production]
imports = ["base"]
layers = ["production.yaml"]
schema = "schema.json"
exports = { SERVICE_WORKERS = "/service/workers" }
```

Imports expand depth first in declaration order. Each environment applies its file layers and then its host mappings. Maps merge recursively, arrays replace as a whole, and scalar overrides must retain their type. Relative paths resolve from the manifest directory. See [the manifest contract](ARCHITECTURE.md#manifest).

## Commands and output

| Command | Result |
| --- | --- |
| `explain /POINTER --env NAME` | A terminal value, its winning source, and ordered revisions. |
| `diff OLD NEW` | Added, removed, or changed terminal paths in pointer order. An empty text diff is silent. |
| `verify --env NAME` | Configuration and reference syntax checks, plus schema validation when configured. |
| `verify --all` | Check all declared environments in name order, up to 32 per manifest. |
| `diff OLD NEW --fail-on-change` | Emit the ordinary diff and exit 1 for changes. |
| `run --env NAME -- COMMAND [ARGS...]` | Resolve runtime secrets, validate actual values, and launch the command directly. |

All four commands accept `--manifest PATH`, which defaults to `./stratum.toml`. The three inspection commands accept `--json`. See the [JSON output contract](docs/json-output.md). Diagnostics go to stderr.

| Exit | Meaning |
| --- | --- |
| 0 | Successful inspection, including a nonempty default diff. |
| 1 | Differences found with `diff --fail-on-change`. |
| 2 | Usage, configuration, or schema error, including incomplete schema validation. |
| 3 | Runtime secret resolution failed. |
| 4 | Child launch or supervision failed. |
| Child status | `run` returns the child's ordinary exit status or 128 plus its terminating signal. |

## CI checks

From `examples/quickstart`, check every environment, then review drift. A CI step can fail on the final command when these environments are expected to match. In the example they deliberately differ.

```console
$ stratum verify --all
base ok (schema not_configured)
production ok (schema validated)
overall ok
$ stratum diff base production --fail-on-change
changed "/service/workers" old int 2 new int 4
$ echo $?
1
```

Use `--json` for automation. Batch verification continues after an individual error. Any failure makes the aggregate `failed`, otherwise an incomplete check makes it `incomplete`. Both exit 2. Each environment gets the normal resolution budget. Use `--env NAME` for larger manifests or to check one environment.

## Formats and security boundaries

Layers support TOML, YAML, JSON, and a [literal dotenv subset](ARCHITECTURE.md#typed-tree-and-parsing). Inputs require valid UTF-8 and unique keys. Each format has restrictions, including no TOML timestamps and no YAML aliases, anchors, or explicit tags. Values retain their types, including the distinction between int64 and binary64 float. Dotenv and explicit host mappings produce strings.

Use trusted configuration and executables. Stratum follows symlinks, runs with the user's privileges, and does not confine filesystem access. It recognizes exact `secret://env/NAME` file-layer references and applies sticky redaction to inspection history. Inspection never resolves these references. With a schema configured, `verify` can report incomplete validation. `run` obtains only winning secrets before validating actual values. Ordinary strings and host mappings carry no automatic secret classification. Child output and privileged process inspection are outside the redaction guarantee.

A child receives only present allowlisted variables and explicit scalar exports, with exports taking precedence. Use an absolute executable path or supply a child `PATH` containing only nonempty absolute entries. Stratum forwards SIGINT and SIGTERM to the child group, escalates after one second, and reaps the direct child. Descendants can escape the group. Terminal descriptors pass through without foreground-group handoff, so terminal readers may stop. Use redirected input for those commands.

Schemas are local JSON files with in-document references. The compiler uses embedded standard metaschemas and has no filesystem or network loader. Drafts 4, 6, 7, 2019-09, and 2020-12 are supported, with 2020-12 the default. Validation preserves integer precision and uses JSON Schema numeric equality. It does not insert defaults or coerce strings. Schema parsing has input limits, while evaluation has no independent work budget. See the [audit and limits](docs/m6-audit.md).

## Performance

On an Apple M2 with Go 1.27.5, the local median for loading and resolving ten JSON layers with 5,000 shared keys fell from **40.38 to 26.67 ms**. Allocated bytes fell from **58.76 to 35.96 MB** per resolution. The comparison used five alternating pairs against v0.1.0, warm filesystem caches and two Go scheduler threads. The 15 ms target remains open. See [workloads, ranges and trade-offs](docs/rc1.md#6-paired-measurements) and [historical Linux measurements](docs/m6-audit.md#benchmark-methodology-and-measurements).

## Development

From a source checkout, run `go test -count=1 ./...` and `go vet ./...`. The [qualification report](docs/rc1.md#repeat-the-local-gates) includes race, coverage, fuzz and dependency checks. To reproduce the comparison, use `scripts/compare.sh` from a checkout with the v0.1.0 tag available.

## Optional typed change review

The separate local `stratum-gate` companion evaluates effective configuration changes between two manifests or environments using an explicit trusted TOML policy. It verifies both configurations, denies sensitive changes, and reports value-free typed decisions. See the [Gate v1 contract](docs/gate-contract.md) for the local build, runnable examples, exit statuses and limitations.

The companion runs reviews in a supervised worker with a deadline. Use `gate-summary` to convert a completed JSON decision into a Markdown summary. The [adoption guide](docs/gate-adoption.md) covers setup, exit codes and troubleshooting.

Explore five [recorded examples online](https://orivstelq.github.io/Stratum/) or use a source checkout. Open `site/index.html` in a browser and compare the JSON, Markdown and reasons for allowed, denied, sensitive, invalid and unchanged configurations. See [release scope](docs/release.md) for supported use and the [Phase 3 record](docs/gate-phase-3.md) for historical measurements.


### Try the included review

From the root of an extracted v0.3.0 archive, compare the two production snapshots against the included policy.

```sh
./stratum-gate --base-manifest examples/gate/base/stratum.toml --base-env production \
  --candidate-manifest examples/gate/candidate/stratum.toml --candidate-env production \
  --policy examples/gate/trusted/review.toml --json
```

Expect an allowed decision and exit code 0. A completed denial returns 1. An incomplete review returns 2. Require both a successful exit and a complete, valid allowed report before accepting a change.
