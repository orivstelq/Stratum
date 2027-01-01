# Gate Phase 2 candidate engineering record

Baseline `43c1b1b2a4ce1caa6a01d361868db070d6ea9263` (`v0.2.0`), configured origin matches the requested repository. The local branch `feature/typed-review-gate` contains the intact uncommitted Phase 1 implementation and documentation. The RC worktree remains separate. Go 1.27.5 darwin/arm64. No new dependencies.

| Requirement | Implementation and verification |
| --- | --- |
| Whole-review deadline, protocol and cleanup | `cmd/stratum-gate/worker.go`, `output.go`, controlled process tests and binary goldens |
| Complete validated report | `internal/gate/report.go`, canonical report validation, summary renderer and protocol tests |
| Trusted workflow | `examples/gate/workflow`, local review script and renderer, `docs/gate-adoption.md` |
| Native regression and performance | Existing tests and parser fuzz targets, new bounded fuzz cases, `scripts/compare-gate.sh`, ignored local evidence |
| Distribution | `scripts/archive.go`, `package-release.sh`, `smoke-release.sh`, workflow archive lists and installation docs |

Design: the supervising CLI owns a bounded request, deadline, small pipe buffers and final rendering. The same trusted executable in its private worker mode resolves, verifies and decides once. Worker exit and a canonical protocol document are prerequisites for any decision. The parent never loads candidate manifests or schemas. The original CLI uses its original entry points. The CI example is opt-in and limited to trusted fixtures until isolation can be independently verified.

## Input and execution limits

The original manifest resolution limits remain unchanged: 4 MiB each regular input, 64 MiB cumulative bytes per resolution including repeated imports and schemas, 100,000 normalized nodes, 64 levels of value/import depth, 128 expanded layers, and 1,024 expanded environment visits. Each independent side receives its own budget. Schema parsing applies the remaining byte and node budgets, exact lexical number limits, and the offline reference policy. TOML/YAML libraries may allocate before normalized accounting. The pinned jsonschema v6.0.3 public `Compiler.Compile(string)` and `Schema.Validate(any)` are synchronous without `context.Context` or a cancellable work budget; its `ValidatorContext` is a validation extension context. The worker process deadline covers parsing, compilation, evaluation and policy work together. A timer around a goroutine would leave the underlying computation running.

Gate retains Phase 1's 256 KiB policy and snapshot limits, 256 rules, 4,096-byte pointers, 4,096 decisions and 4 MiB reports. Parent request/response limits and deadline are documented in the contract. The parent captures no raw worker stderr and holds only bounded request/response data. The native worker's `GOMEMLIMIT` is a Go soft target. No macOS hard heap cap, arbitrary-file confinement or network isolation is claimed. The example CI job remains limited to reviewed trusted fixtures; a qualifying isolated Linux execution environment is an outstanding external prerequisite for untrusted content.

Pre-phase-2 checks passed: Go version, formatting, whitespace, module tidy/verification, vet and uncached tests in all seven Phase 1 packages. The first controlled blocked-output test exposed a repeated `os.File.Fd()` call resetting nonblocking mode on Darwin. The test hit its 60-second guard. Corrected output handling to fetch the descriptor once, restore its flags using the saved descriptor, and reran the controlled tests successfully including real parent interruption, full pipe deadline, worker timeout/cancellation and reaping. No assertions were weakened.

## Performance evidence

Apple M2, Mac14,15, 8 GiB RAM, macOS 27.3 arm64 (26C62), Go 1.27.5. The historical `scripts/compare.sh` compares v0.1.0 and a committed candidate; it cannot measure this dirty v0.2.0-based milestone. New `scripts/compare-gate.sh` materializes the exact v0.2.0 archive and the current working-tree source in fresh temporary directories on the same disk, verifies all original CLI and dependency sources byte-for-byte, and builds both identically with the same metadata. It preserves the historical script. One 100 ms warmup per side preceded five alternating paired 200 ms runs. Both original stripped CLI binaries were 4,511,586 bytes. No other Traceweld or Logmantle process was visible when the benchmarks began. The raw logs remain in ignored `bin/phase2-evidence/`.

| Existing workload | v0.2.0 median ms | Candidate median ms | Baseline range ms | Candidate range ms | Candidate median B/op | Candidate median allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `ResolveFileBacked10Layers5000Keys` | 31.524 | 29.001 | 24.125–34.281 | 24.004–43.885 | 35,957,864 | 320,907 |
| `Scenario/Small` | 0.059 | 0.057 | 0.053–0.060 | 0.053–0.070 | 28,735 | 177 |
| `Scenario/MediumVerify` | 3.970 | 3.932 | 3.440–7.062 | 3.458–5.890 | 3,525,405 | 68,988 |
| `CLI/Version` | 5.408 | 5.515 | 5.027–6.615 | 4.966–33.731 | 1,962 | 30 |
| `CLI/Resolve` | 34.415 | 42.757 | 32.142–49.298 | 32.426–75.672 | 2,016 | 30 |
| `StructuralDiff5000Keys` | 3.686 | 3.519 | 3.328–3.803 | 3.344–13.869 | 1,176,597 | 15,966 |

`BenchmarkCLI/Version` median reported child peak RSS: 8,044,544 B baseline, 8,060,928 B candidate. Go allocation counters for CLI rows measure parent harness allocation only.

`BenchmarkCLI/Resolve` median reported child peak RSS: 34,078,720 B baseline, 34,062,336 B candidate. Go allocation counters for CLI rows measure parent harness allocation only.

The original production sources and measured benchmark sources are byte-identical. The CLI Resolve median was higher in this short paired series, but the ranges overlap, and no changed code path can explain the difference. Retain all samples and investigate under a controlled idle run before interpreting the variation as a regression. Full samples, including slow startup observations, are retained. The 15 ms exploratory aspiration was not met by the existing file-backed workload.

### In-process Gate

| Workload | Median ms | Range ms | Operations/s | Median B/op | Median allocs/op | Reported peak RSS median B |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `Gate/resolve_base` | 45.502 | 36.028–46.151 | 21.98 | 35,300,290 | 320,898 | — |
| `Gate/resolve_candidate` | 28.715 | 26.211–29.824 | 34.83 | 35,300,276 | 320,898 | — |
| `Gate/schema_base` | 3.123 | 2.873–3.134 | 320.24 | 1,991,737 | 55,054 | — |
| `Gate/schema_candidate` | 2.535 | 2.509–2.656 | 394.48 | 1,991,745 | 55,055 | — |
| `Gate/policy_parse` | 0.267 | 0.262–0.281 | 3744.29 | 339,114 | 3,755 | — |
| `Gate/typed_comparison` | 6.014 | 5.933–6.051 | 166.29 | 1,222,526 | 25,214 | — |
| `Gate/render_json` | 0.165 | 0.162–0.514 | 6071.46 | 74,022 | 3 | — |
| `Gate/render_text` | 0.241 | 0.198–0.323 | 4149.29 | 315,370 | 3,629 | — |
| `Gate/complete_review` | 91.591 | 75.425–100.805 | 10.92 | 75,815,802 | 777,147 | — |

### Full-process Gate

| Workload | Median ms | Range ms | Operations/s | Median B/op | Median allocs/op | Reported peak RSS median B |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `WorkerStartup` | 16.605 | 8.458–37.712 | 60.22 | 72,461 | 85 | — |
| `GateProcess/version` | 5.627 | 5.448–77.195 | 177.71 | 1,584 | 27 | 8,683,520 |
| `GateProcess/small_allow` | 11.255 | 11.159–11.341 | 88.85 | 2,040 | 27 | 9,306,112 |
| `GateProcess/small_deny` | 11.325 | 11.287–11.490 | 88.30 | 2,112 | 29 | 9,306,112 |
| `GateProcess/incomplete` | 11.315 | 11.285–11.348 | 88.38 | 2,080 | 29 | 9,256,960 |
| `GateProcess/schema_failure` | 11.271 | 11.184–11.379 | 88.72 | 2,112 | 29 | 9,240,576 |
| `GateProcess/large_no_drift` | 81.408 | 79.677–83.329 | 12.28 | 2,232 | 27 | 50,659,328 |
| `GateProcess/large_sparse` | 81.839 | 79.544–81.885 | 12.22 | 2,272 | 29 | 49,741,824 |
| `GateProcess/large_dense` | 94.536 | 92.931–94.729 | 10.58 | 2,272 | 29 | 58,834,944 |
| `GateProcess/large_near_limit` | 93.687 | 91.691–98.810 | 10.67 | 2,272 | 29 | 58,638,336 |

The in-process comparison retains the Phase 1 benchmark with 500 changed terminals and 100 grants; full review excludes process startup and report transport. The full-process benchmark uses a native freshly built Gate binary and independent 10-layer 5,000-key snapshots (0, 50, 3,500 and 4,096 changed keys); all policy denials are complete. The 4,096-change case exercises the exact decision limit. Small cases use the checked-in example schema, allowed/denied cases and incomplete/failed schema results. `WorkerStartup` measures a controlled no-work protocol helper through the real supervisor. Its test executable differs from the packaged binary. Full process counters are measured by Go's parent harness; OS `wait4` peak RSS is the reported per-process maximum and does not represent simultaneous parent + worker RSS. Fixture generation and builds are outside sub-benchmark timers. No p99 is estimated from these samples. Initial startup and in-process samples varied substantially; all observations are retained, including the slow ones.

Reproduce with:

```sh
export GOTOOLCHAIN=local GOTELEMETRY=off GOPROXY=off GOMAXPROCS=2
bash scripts/compare-gate.sh
go test -run '^$' -bench '^BenchmarkGate$' -benchmem -benchtime=200ms -count=3 -cpu=2 ./internal/gate
go test -run '^$' -bench 'BenchmarkGateProcess|BenchmarkWorkerStartup' -benchmem -benchtime=150ms -count=3 -cpu=2 ./cmd/stratum-gate
```

An optional coverage run initially failed because Go's coverage-instrumented test subprocess emitted a `GOCOVERDIR` diagnostic on stderr. The production supervisor correctly rejected unexpected worker stderr. The test-only subprocess entrypoint now exits without coverage reporting when built with coverage, so the parent test profile remains valid without weakening protocol verification or adding coverage environment variables to production workers. The normal/race test entrypoints keep ordinary process exit behavior.

The three workflow YAML documents were parsed using the local Ruby YAML parser, and Bash syntax checks passed for the four changed/new scripts. This validates syntax only; no hosted workflow has been started.

The first native source install reported `v0.2.0+dirty` for the new Gate because Go inferred the version of the previous repository tag. The revision and dirty marker were correct, but Gate did not exist at that tag. The companion now preserves `v0.3.0-dev` for local VCS builds and accepts selected module version metadata only when local VCS identity is absent. Packaging supplies an explicit candidate version and commit. The frozen Stratum version behavior remains unchanged.

## Packaging and rollback checkpoint

Local candidate version `v0.3.0-rc.1`, real identity `43c1b1b2a4ce1caa6a01d361868db070d6ea9263-dirty`. `package-release.sh` validates checkout metadata and uses the pinned Go toolchain, separate staging directories and deterministic tar/gzip metadata. The distribution includes both Gate and its summary renderer with executable modes, the original `stratum` executable at its established root path, Gate docs, sample manifests and trusted policy, Markdown wrapper, exact expected outputs, licenses and notices. Both archives remain the existing target-specific filenames and checksum inventory. Existing verify/release workflow triggers remain unchanged.

The first paired independent package builds in `bin/phase2-evidence/package-A` and `package-B` matched byte-for-byte, including both archive checksums. Native Darwin extraction, version metadata, ordinary explain/diff/verify/verify-all/run, Gate allow/deny/errors, exact sample streams, summary generation and uninstall passed. The Linux Gate extracted as a statically linked x86-64 ELF executable; Linux runtime remains unqualified. Source installation to a separate `GOBIN` and exact allowed review passed. The Gate development version correction described above is included in the final source and final package pair.

Negative package verification used temporary copies of the generated packages. Appending bytes to an archive was rejected by checksum comparison (exit 1); missing checksum inventory entry was rejected (exit 1). Removing the required Gate executable from a repacked archive and regenerating its local checksums was rejected by the native smoke test (exit 1). Changing the synthetic allowed workers fixture to 9, repacking and regenerating checksums was rejected by the sample checks (exit 1). Passing a clean commit identity for the dirty local checkout was rejected before creating the requested package directory (exit 2). The independently stored v0.2.0 archive checksums passed. A temporary installation upgraded the old Stratum executable to the candidate, added Gate and summary, then restored the verified v0.2.0 executable byte-for-byte and removed the two added binaries. The restored version reported the original v0.2.0 revision. Existing installed binaries and the stable distribution were untouched.

```sh
export GOTOOLCHAIN=local GOTELEMETRY=off GOPROXY=off GOMAXPROCS=2
revision=$(git rev-parse HEAD)-dirty
version=v0.3.0-rc.1
# Use two fresh output directories located outside tracked source.
bash scripts/package-release.sh "$version" "$revision" bin/phase2-evidence/package-A
bash scripts/package-release.sh "$version" "$revision" bin/phase2-evidence/package-B
diff -r bin/phase2-evidence/package-A bin/phase2-evidence/package-B
bash scripts/smoke-release.sh "$version" "$revision" bin/phase2-evidence/package-A
GOBIN="$PWD/bin/phase2-evidence/source-install" go install -trimpath ./cmd/stratum ./cmd/stratum-gate ./scripts/gate-summary
```

To reproduce the negative checks, copy one package directory to a fresh temporary directory, corrupt one archive byte and run the smoke command on the copy. Test inventory rejection with one checksum entry omitted. For required-file and fixture rejection, extract a copy, remove `stratum-gate` or change `examples/gate/candidate/allowed.toml` to workers 9, repack the copied native archive, regenerate both local SHA-256 lines and run smoke on the copy. To reproduce rollback, verify and extract the trusted v0.2.0 native archive, install into a fresh temporary directory and back up its executable; install the candidate extracted binaries in that same directory, restore the byte-verified prior executable and uninstall the two companions. The raw results are in `packaging.txt`, `package-negative-rollback.txt` and the per-case logs under the evidence directory.

The wrapper requires a nonempty successfully written Markdown summary before propagating allow or deny. Status-file write failures and failed/missing summaries yield operational exit 2. The example workflow similarly treats failed summary writes as operational failure. This keeps a formatter or storage error from becoming an approval.

## Verification evidence

Source/fixture/script/workflow identity, excluding docs and generated artifacts, SHA-256 `23d4e9c97a3e70b4d638832c96ee5677d705d35e9888cdd96746dab0a522f629` (126 files). HEAD remains `43c1b1b2a4ce1caa6a01d361868db070d6ea9263`, dirty. The original CLI, resolver, inspector, process package, manifest specification, architecture and dependency graph have no source diff.

The full native ordinary and race runs passed across eight packages after the coverage-helper correction. All seven fuzz targets were executed one at a time for 30 seconds with the pinned Go toolchain, two GOMAXPROCS and one worker, bounded by the repository 90-second per-target timeout. The later source-version fix affects CLI version metadata only and was included in the final worker-response fuzz and the final regression run.

| Target | Executions | Result |
| --- | ---: | --- |
| `FuzzJSON` | 593,584 | PASS |
| `FuzzYAML` | 1,740 | PASS |
| `FuzzTOML` | 165,651 | PASS |
| `FuzzDotenv` | 565,591 | PASS |
| `FuzzPolicy` | 8,531 | PASS |
| `FuzzDecisions` | 280,343 | PASS |
| `FuzzWorkerResponse` | 550,641 | PASS |

```sh
export GOTOOLCHAIN=local GOTELEMETRY=off GOPROXY=off GOMAXPROCS=2 GOMEMLIMIT=768MiB
test -z "$(gofmt -l cmd internal scripts)"
git diff --check
go mod tidy -diff
go mod verify
go vet ./...
go test -p 1 -count=1 -timeout=5m ./...
go test -p 1 -race -count=1 -timeout=5m ./...
go build -p 1 ./...
go test -p 1 -cover -count=1 ./cmd/stratum-gate ./internal/gate ./scripts/gate-summary
for target in FuzzJSON FuzzYAML FuzzTOML FuzzDotenv; do
  go test ./internal/config -run '^$' -fuzz "^${target}$" -fuzztime=30s -parallel=1 -timeout=90s
done
for target in FuzzPolicy FuzzDecisions; do
  go test ./internal/gate -run '^$' -fuzz "^${target}$" -fuzztime=30s -parallel=1 -timeout=90s
done
go test ./cmd/stratum-gate -run '^$' -fuzz '^FuzzWorkerResponse$' -fuzztime=30s -parallel=1 -timeout=90s
```

The final native ordinary, race, module, vet, formatting and build checks returned zero. Coverage was 72.1% for `cmd/stratum-gate`, 74.4% for `internal/gate` and 87.0% for `scripts/gate-summary` (worker subprocesses do not contribute to the parent coverage profile). Controlled tests cover invalid/oversized transport, start/failure, secret-free worker environment, stderr suppression, exact report validation, timeout, early cancellation, PID reaping, short/full/closed pipes, SIGINT and SIGTERM, and malformed summary outcomes. A final source install reported `stratum v0.2.0+dirty` using its frozen version behavior and `stratum-gate v0.3.0-dev`, both with the real dirty revision; its allowed wrapper output matched the golden bytes. Linux amd64 test binaries for the Gate command, internal Gate and summary renderer were cross-compiled and inspected as statically linked x86-64 ELF files. Native Linux execution remains outstanding.

The repository-pinned `govulncheck` v1.10.0 installation initially attempted an uncached deprecation metadata lookup with `GOPROXY=off`. Building the identical pinned cached module source into the session-local `bin/phase2-evidence/tools` directory succeeded. Live public Go advisory database source scans with tests for darwin/arm64 and linux/amd64 both exited 0 and reported no vulnerabilities on 2026-12-31 local time. The Linux scan is source-graph evidence, not native execution evidence. The reports are retained in `govulncheck.txt` and `govulncheck-linux-source.txt`. These observations are time-specific.

### Profiling follow-up

A repeat in-process review run after competing workloads were absent measured 78.908, 73.128 and 74.159 ms/op (median 74.159 ms, 13.48 reviews/s). The Phase 1 median was 65.845 ms and the first Phase 2 series showed larger variance. Allocation traffic remains about 75.8 MB/op and 777,147 allocations/op. A one-second complete-review CPU and allocation profile measured 71.276 ms/op over 15 operations; flat allocation samples again concentrate in unchanged `config.override` (41.06%) and JSON parser `value` (37.97%), with `Value.WalkTerminalsUntil` at 1.03%. CPU samples were dominated by runtime memory/system activity (`runtime.madvise` 26.47%, `syscall.rawsyscalln` 21.32%, `runtime.pthread_kill` 10.29%). No evaluator change accounts for the initial variability, and the 15 ms original aspiration remains open. The controlled worker startup repeated five times at 5.753, 6.355, 5.966, 6.105 and 5.812 ms/op (median 5.966 ms); the earlier cold/variable startup observations remain in the raw log. No p99 or production throughput guarantee is inferred.

```sh
root="$PWD/bin/phase2-evidence"
GOMAXPROCS=2 go test -run '^$' -bench '^BenchmarkGate/complete_review$' -benchmem -benchtime=300ms -count=3 -cpu=2 ./internal/gate
GOMAXPROCS=2 go test -run '^$' -bench '^BenchmarkGate/complete_review$' -benchtime=1s -count=1 -cpu=2 \
  -cpuprofile "$root/cpu.pprof" -memprofile "$root/mem.pprof" -o "$root/profile.test" ./internal/gate
go tool pprof -top -nodecount=10 "$root/profile.test" "$root/cpu.pprof"
go tool pprof -top -alloc_space -nodecount=10 "$root/profile.test" "$root/mem.pprof"
GOMAXPROCS=2 go test -run '^$' -bench '^BenchmarkWorkerStartup$' -benchmem -benchtime=200ms -count=5 -cpu=2 ./cmd/stratum-gate
```

## Local candidate disposition

The candidate is locally qualified for operator review and trusted macOS evaluation. Official release remains pending native Linux execution/race/installation, hosted qualification, independently protected workflow authority and verified hard CPU, memory, filesystem and network isolation for arbitrary external candidates. The trusted fixture workflow is deliberately opt-in outside active workflows. There is no approval for arbitrary fork content, release publication or changes to the frozen manifest/CLI contract. Existing release triggers are retained and no tag has been created.

### Review/PR summary

- Gate policy and report v1 retain the Phase 1 typed and sensitivity-aware decisions while moving complete review into an explicitly isolated-from-ambient-environment supervised worker with bounded transport, deadline and output handling.
- Add a trusted local review wrapper, escaped deterministic Markdown summary, schema/sensitive failure samples, manual trusted workflow example and adoption/authority guidance.
- Extend deterministic release packages, exact checksum inventory, native smoke checks and source installation to include both Gate and its renderer. Preserve the original Stratum binary path, implementation and contracts.
- Include native macOS regression/race/fuzz, binary goldens, controlled cancellation/reaping, package tamper/uninstall/rollback, paired timing, repeat profiles, Linux cross-builds and advisory evidence.

All source additions and edits remain uncommitted on `feature/typed-review-gate`. No global tooling, new dependencies, paid CI, container runtime, remote settings, Git tags/commits/pushes/publication or other project files were changed. External expenditure is $0.00. Storage remains below the user's 80 GB warning threshold but above the 40 GB stop threshold. Local binaries, archived candidates and raw evidence are in ignored `bin/`. The final archive pair uses the dirty revision and this candidate report; the final archive verification log and checksums live outside the archives to avoid self-referential evidence/checksum dependencies.
