# Gate Phase 1 engineering record

Baseline is `43c1b1b2a4ce1caa6a01d361868db070d6ea9263` (`v0.2.0`), clean main, local origin matching the requested repository. The separate RC worktree is untouched. Work is on `feature/typed-review-gate`. Go 1.27.5 darwin/arm64, local toolchain and telemetry off. No dependency changes.

## Requirement evidence plan

| Requirement | Implementation and verification |
| --- | --- |
| Frozen CLI and parsers | Existing `cmd/stratum`, `internal/config`, `internal/inspect` and repository compatibility tests |
| Strict bounded policy | `internal/gate/policy.go`, parser tests and fuzz target |
| Typed decisions and sensitivity | `internal/gate/evaluate.go`, comparison tests and reference oracle |
| Independent resolution/schema checks | `internal/gate/review.go`, binary-level samples and schema tests |
| CLI and stable reports | `cmd/stratum-gate`, `internal/gate/report.go`, binary goldens |
| Examples and performance | `examples/gate`, gate benchmarks and contract documentation |

Design: keep the frozen resolver and diff entry points. Merge the existing diff stream with a sensitivity-only metadata stream. Index exact grants and segment-based subtree denials in a trie. Resolve and verify both inputs before evaluating changes. Render a bounded complete report before writing to stdout.

Pre-change checks passed: `gofmt -l cmd internal scripts` (empty), `git diff --check`, `go mod tidy -diff`, `go mod verify`, `go vet ./...`, and `go test -count=1 -timeout=5m ./...` (all five packages, including CLI compatibility). All Go commands use `GOTOOLCHAIN=local GOTELEMETRY=off GOPROXY=off GOMAXPROCS=2`.

## Implementation and algorithmic costs

All production additions are in `cmd/stratum-gate/main.go` and `internal/gate/{policy,evaluate,review,report}.go`. The frozen `cmd/stratum`, config resolver/schema/runtime, inspection and process packages, `SPEC.md`, `ARCHITECTURE.md`, module graph, workflows, release scripts and existing golden fixtures are unchanged. The only edit to an existing file is a link in `README.md`. The companion uses the existing pinned TOML parser through `config.Parse`, including its depth, duplicate definition and exact numeric checks, and adds a bounded regular-file reader for the policy and explicit host snapshot. No new dependencies or licenses are required.

Rule indexing is proportional to the total decoded rule segment count. The evaluator first bounds escaped path lengths without copying ancestry, then merges two existing sorted diff streams: ordinary value differences and a separate streaming sensitivity-classification comparison. The latter uses ordered terminal traversal on each tree, so a winning literal with newly sticky sensitivity is detected without changing `inspect.Diff`. Each traversal sorts sibling pointer segments (sum of sibling sort costs) and materializes terminal paths one at a time. Comparison includes the payload cost of atomic arrays. Rule lookup takes one trie step per decoded segment and sorts only matching IDs. Structural classification walks map segments on the opposite tree when a terminal is absent. Decisions retain only paths, kinds, rule IDs, status and reason. Exact JSON sizing bounds accumulated decision bytes and complete rendering makes resource-limit failures precede output. Resolver and schema library allocations remain subject to the v1 trust model and do not have a hard heap or execution-time bound.

The policy syntax, truth table, stable reason codes, trust model and error stream contract are in [gate-contract.md](gate-contract.md). The fixture policy is independent of both manifest roots in `examples/gate/trusted`. The binary examples give independent production snapshots with schema validation, worker caps, a subtree deny, an unreviewed path, equal effective settings, and an incomplete reference. An import with a subsequent literal override demonstrates an ordinary empty diff that Gate denies on sensitivity classification.

## Local verification commands

```sh
export GOTOOLCHAIN=local GOTELEMETRY=off GOPROXY=off GOMAXPROCS=2

gofmt -l cmd internal scripts
git diff --check
go mod tidy -diff
go mod verify
go vet ./...
go test -p 1 -count=1 -timeout=5m ./...
go test -p 1 -race -count=1 -timeout=5m ./...
go build -p 1 ./...
go build -trimpath -o bin/stratum-gate ./cmd/stratum-gate
go build -trimpath -o bin/stratum ./cmd/stratum
for target in FuzzPolicy FuzzDecisions; do
  go test ./internal/gate -run '^$' -fuzz "^${target}$" -fuzztime=5s -parallel=1 -timeout=60s
done
```

Tests cover strict policy parsing, duplicate definitions and rule IDs, bounds and resource exhaustion, exact int64 endpoints and values beyond binary64 precision, input ordering, explicit null, empty maps, structural changes, arrays, changed/unchanged references, sticky sensitivity, decoded escapes, Unicode, empty keys, redaction, host snapshot isolation, schema prerequisites, operational precedence, output errors and a closed stdout pipe. The binary suite builds a fresh executable and compares exact stdout, stderr and status. A linear segment matcher serves as the trie oracle across policy permutations, and a separate fixture-based evaluator verifies typed decisions and reasons across generated pairs. Fuzz targets constrain execution while probing malformed TOML and exact integer decisions. The original CLI compatibility suite remains part of the full test run.

## Timing methodology

Apple M2 (Mac14,15), 8 GiB RAM, macOS 27.3 arm64, Go 1.27.5. `BenchmarkGate` constructs independent ten-layer snapshots with 5,000 keys in every layer, 500 changed keys in the candidate's final layer, offline integer schemas and a 100-rule policy. Fixture creation is outside timed sub-benchmarks. Separate resolution measurements include manifest load, layer reads, parsing and merging. Schema measurements include loading, compiling and validating one already-resolved tree. Typed comparison includes the sensitivity merge, rule evaluation and decision byte accounting. Report rendering measures existing decisions separately. The complete review includes both resolutions, both schema checks and typed comparison with policy already parsed, excluding CLI startup and rendering.

```sh
GOMAXPROCS=2 go test -run '^$' -bench '^BenchmarkGate$' -benchmem -benchtime=200ms -count=3 -cpu=2 ./internal/gate
```

The 15 ms aspiration in the original architecture is exploratory for the original resolution workload. A complete two-manifest review includes inherently distinct resolution and validation operations. Qualification measurements are local, synthetic, and cache-warm, with allocations reported as traffic per operation, not peak RSS.

Three final samples reported `PASS`. No Traceweld or Logmantle process was visible before the final benchmark and profiling commands. An earlier run also passed; the final run below follows the last production changes.

| Phase | Median ms/op | Range ms/op | Median B/op | Median allocations/op |
| --- | ---: | ---: | ---: | ---: |
| `resolve_base` | 26.385 | 26.025–26.533 | 35,297,682 | 320,892 |
| `resolve_candidate` | 26.782 | 26.514–26.888 | 35,297,682 | 320,893 |
| `schema_base` | 2.471 | 2.465–2.477 | 1,991,733 | 55,054 |
| `schema_candidate` | 2.454 | 2.445–2.476 | 1,991,750 | 55,055 |
| `policy_parse` | 0.261 | 0.259–0.263 | 339,114 | 3,755 |
| `typed_comparison` | 5.509 | 5.507–5.793 | 1,222,448 | 25,214 |
| `render_json` | 0.152 | 0.152–0.161 | 74,022 | 3 |
| `render_text` | 0.150 | 0.149–0.164 | 315,366 | 3,629 |
| `complete_review` | 65.845 | 65.750–68.341 | 75,815,904 | 777,148 |

The complete review median is about 65.85 ms, with independent resolution accounting for about 26 ms per side. The separate comparison median is about 5.51 ms. The underlying two-resolution workload exceeds the exploratory 15 ms aspiration already, before schema or review evaluation.

The complete review CPU and sampled allocation profile was collected with:

```sh
GOMAXPROCS=2 go test -run '^$' -bench '^BenchmarkGate/complete_review$' \
  -benchtime=1s -count=1 -cpu=2 -cpuprofile "$PWD/bin/gate-cpu.pprof" \
  -memprofile "$PWD/bin/gate-mem.pprof" -o "$PWD/bin/gate-profile.test" ./internal/gate
go tool pprof -top -nodecount=10 bin/gate-profile.test bin/gate-cpu.pprof
go tool pprof -top -alloc_space -nodecount=10 bin/gate-profile.test bin/gate-mem.pprof
```

The profiled sample completed 18 operations at 64.017 ms/op. CPU flat samples were dominated by `runtime.madvise` (36.55%), `syscall.rawsyscalln` (22.07%) and `runtime.pthread_kill` (13.79%). Sampled allocation space was dominated by the existing `config.override` (42.23%) and `config.(*jsonParser).value` (36.30%). `Value.WalkTerminalsUntil` accounted for 1.46% flat. These are short-run sampled profiles; generated fixtures and setup contribute to profile totals. Raw results and profiles are retained only under the ignored local `bin/` directory.

## Final test evidence

On the native macOS arm64 host, the final uncached ordinary and race suites returned zero for all seven packages (`cmd/stratum`, `cmd/stratum-gate`, `internal/config`, `internal/gate`, `internal/inspect`, `internal/process`, `scripts`). Module verification reported `all modules verified`, and local vet and formatting checks were clean. The targeted coverage run measured 84.4% of statements in `internal/gate` and 91.9% in `cmd/stratum-gate`. The subprocess executions in the binary golden test do not contribute to the in-process coverage profile.

| Bounded fuzz target | Duration requested | Executions | Result |
| --- | ---: | ---: | --- |
| `FuzzPolicy` | 5 s | 43,547 | PASS |
| `FuzzDecisions` | 5 s | 51,492 | PASS |
| `FuzzJSON` | 3 s | 23,140 | PASS |
| `FuzzYAML` | 3 s | 31,892 | PASS |
| `FuzzTOML` | 3 s | 12,245 | PASS |
| `FuzzDotenv` | 3 s | 64,283 | PASS |

Existing parser fuzz regressions were run locally at a shorter duration than the release workflow's native Linux 30-second qualification. The exact reproduction for these runs is:

```sh
for target in FuzzJSON FuzzYAML FuzzTOML FuzzDotenv; do
  go test ./internal/config -run '^$' -fuzz "^${target}$" -fuzztime=3s -parallel=1 -timeout=60s
done
go test -p 1 -cover ./internal/gate ./cmd/stratum-gate
```

Final local builds completed with `go build -p 1 ./...` and `-trimpath` builds of both CLIs into the ignored `bin/` directory. `bin/stratum-gate --version` reports `stratum-gate v0.3.0-dev (policy/report v1)`. The macOS build is a Mach-O arm64 executable; the Linux amd64 build is a statically linked ELF x86-64 executable, cross-compiled with:

```sh
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -p 1 -trimpath \
  -o bin/stratum-gate-linux-amd64 ./cmd/stratum-gate
```

The installed local Gate binary matched all seven sample JSON outputs or error streams and their specified exit statuses byte for byte. The ordinary Stratum binary returned exit 1 for the allowed workers change, and exit 0 with `[]` for the denied sensitivity-only change. The golden test also checks the exact allowed text output and closed-pipe behavior. No earlier existing assertion was changed or disabled.

Two intermediate command wrappers encountered zsh's reserved read-only variable `status` after Go finished. The raw logs still contained all seven passing race packages and the nine passing three-sample benchmark phases, respectively. Race verification was rerun directly with a confirmed successful process exit, and a separate complete-review profiling benchmark also finished successfully. No source failures occurred during the verification runs.

## Phase 2 handoff

Phase 1 is ready for local review and Phase 2 engineering on this branch. No official contract approval or release qualification is claimed. Native Linux runtime, race and integration tests and full-duration Linux fuzz runs remain outstanding. The cross-compiled binary is build evidence only. Phase 2 also owns process-level cancellation and timeout enforcement (including schema execution), CI wiring, packaging, native installation qualification, and a current advisory scan prior to distribution. The existing schema compiler is synchronous and has no hard work limit. File reads and input paths retain the trusted-local assumptions of manifest v1. There is no protection against a candidate-controlled filesystem or concurrent file mutation. The report cannot authorize edits outside its effective-value and sensitivity scope.

The checkout started at the exact v0.2.0 commit and tag with no local tracked or untracked work. The configured origin is the specified GitHub repository, with local tracking refs agreeing at the baseline. No remote read or write was needed. The RC worktree and existing deployment/release artifacts are preserved. Final source changes consist of the README link and the new Gate command, internal package, examples, goldens and documentation. No commits, tags, pushes, publication, external API calls, new dependencies or global tool changes were performed. Expenditure: $0. Disk space was below the user's 80 GB warning threshold (about 49 GB at start; 47 GiB available at final check), above the 40 GB stop threshold. Benchmarks were scheduled after visible competing workloads ended. Raw benchmark and profile outputs, test binaries and both CLI executables are ignored local artifacts under `bin/`.
