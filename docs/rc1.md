# Stratum v0.2.0-rc.1 engineering report

## 1. Recommendation

**NOT READY for official release.** Native Linux amd64 execution and installation remain mandatory. The candidate is intended for local evaluation. File-backed resolution met both relative improvement goals on the Apple M2. Its median remains above the exploratory 15 ms target.

## 2. Baseline and candidate

GitHub reported [v0.1.0](https://github.com/orivstelq/Stratum/releases/tag/v0.1.0) as latest, published 2026-12-03 UTC. The remote annotated tag `b11f33fa0852f2ea2836a1549b3d57589de92861` peeled to `e38e1608eab75ac331da6a85f878367b5385bd4f`. Remote HEAD, local main and its tracking branch agreed. The original worktree was clean and the only checkout at the start. A new linked worktree on `release/v0.2.0-rc.1` preserved that state.

The paired run used candidate `97e5c14826ab7a350fc55ec97da01edf947e6295`. Subsequent edits are tests, documentation, evidence and archive contents. The packaged executable identifies the exact source revision with `stratum --version`. The release directory carries checksums separately to avoid embedding a self-referential digest.

Host on 2026-12-30 UTC: Apple M2, macOS 27.3 (26C62), darwin/arm64, Go 1.27.5. Storage started at 57.70 GB free, below the preferred 80 GB.

## 3. Findings register

| Area and finding | Impact | Evidence | Correction | Regression or check | Disposition |
| --- | --- | --- | --- | --- | --- |
| Flat TOML sibling tracking | High latency | `SeenTracker.find` had 31.74% cumulative CPU in the mixed profile | Batch independent expressions and check names across batches | `TestTOMLBatchBoundaries` compares with the full decoder, including Unicode, equivalent names, multiline values, dotted keys, arrays, numeric and node limits | Implemented |
| Merge and reference pass | High allocation cost | Escape analysis moved local child and previous values to the heap. The profile attributes 14.95% and 14.26% flat sampled bytes to marking and merge | Pass containers by value, separate map recursion and avoid irrelevant sort work | `TestResolveDiamond`, `TestEmptyMapProvenance`, expansion, host and cumulative limit suites | Implemented |
| History payload aliases | Correctness | The old slice copy retained maps and array backing storage | Copy mutable payloads when exposing history | `TestHistoryOwnsContainers` mutates 128 returned revisions and an empty map | Fixed |
| Terminal sorting moved whole values | Medium CPU and memory cost | Baseline diff allocated 2.93 MB/op for a 10% change rate | Sort key pairs and shorten flat pointer construction | Traversal, structural diff, pointer and golden tests | Implemented |
| Batch verification and drift status absent | CI usability | v0.1.0 required a loop and returned 0 on changes | Add explicit switches with ordered reports and strict argument validation | `TestVerifyAll`, `TestVerifyAllLimit`, `TestInspectionSwitches`, executable and golden tests | Implemented |
| Schema evaluation has no work counter | Resource limitation | v6.0.3 exposes synchronous `Schema.Validate`. Compiler loader and regexp hooks cannot meter all evaluation | Keep input budgets, deny external loads, document trusted schema requirement | Draft, local resource, recursive progress, precision and sanitized error tests | Documented |
| Release build assumed GNU tar and stable versions | Packaging portability | The host supplies BSD tar. The old version check excluded RC suffixes | Normalize USTAR and gzip via Go, allow RC versions, guard automatic publication | `TestArchive`, clean double build, native smoke | Implemented |

## 4. Implementation and compatibility

- JSON token decoding still checks duplicate keys, UTF-8 and surrogate pairs before accepting normalized values. Integer and finite binary64 handling remain separate. YAML retains node positions, explicit syntax restrictions and strict numeric recognition. Dotenv retains literal quoting, empty values, line positions and CRLF handling. TOML still runs lexical depth and underflow checks and the stable decoder. Batches contain up to 128 top-level assignments. Tables and dotted keys keep whole-document decoding. Large sibling sets inside tables may still be expensive.
- Import order, repeated visits, cycle checks, host precedence, node and byte charges are unchanged. Trees are freshly parsed. No cross-resolution cache or concurrency was added. Map merge order is unobservable because conflicts identify the same incoming file and discard partial results. Reference errors retain sorted priority. Type conflicts, atomic arrays and empty-map transitions keep their v1 meaning.
- History growth still contributes significant work. No blanket preallocation was adopted. A trial packing the value fields more tightly increased measured merge allocation to 29.52 MB/op because slice capacity growth changed. That layout was discarded. Copying returned mutable history costs additional work for large arrays. The flat provenance workload exercises scalar histories only.
- Diff still compares typed payloads and reference identities independently of source, distinguishes absence, null and numeric kinds, redacts both sides when needed, and emits escaped pointers in lexical order. No change to existing inspection JSON, manifest version, default statuses or runtime reference semantics.
- Schemas support drafts 4, 6, 7, 2019-09 and 2020-12 (default). Local anchors, embedded resources and in-document references remain supported. The offline loader, exact integer conversion and sanitized paths remain in place. Medium verification includes schema loading and compilation on each check. Avoiding repeated compilation would require a file consistency policy and separate accounting.
- Runtime explicitly selects allowlisted variables, overlays scalar exports, counts the final environment including separators and NUL, and searches only the child PATH or an absolute command. No shell or implicit inheritance. Pending shutdown, direct child reaping and group escalation retain the existing Unix implementation, including Darwin's zombie-only group check.
- The build minimum and CI pin move from Go 1.27.4 to 1.27.5. The runtime module graph is unchanged. Normalized archive generation now works with the standard Go toolchain on either supported host. The binary metadata format is unchanged.

## 5. Developer workflows

`verify --all` matches the existing selector model. It is mutually exclusive with `--env`. Up to 32 environments run sequentially in lexical order with independent budgets. Larger manifests fail preflight and can use individual verification. This bounds aggregate expansion while keeping failures independent. The worst-case input accounting is 32 × 64 MiB including repeated inputs. This does not limit schema evaluation time. A schema plus remaining references gives incomplete even when a variable is available. Failures outrank incomplete checks and either exits 2. Invalid manifests yield no report.

`diff base production --fail-on-change` emits the existing diff and returns 1 for changes, 0 for equality and 2 for configuration or output failures. Use these codes only for diff because run propagates child status. See [README](../README.md) and [machine output](json-output.md).

## 6. Paired measurements

[Raw samples](benchmarks/rc1.txt) · [initial baseline](benchmarks/initial.txt) · [profile workload](benchmarks/profile.txt) · [CPU](benchmarks/cpu.txt) · [allocation space](benchmarks/mem.txt) · [historical M6 Linux results](m6-audit.md)

Run `scripts/compare.sh > /tmp/stratum-pairs.txt` from the checkout with the baseline tag present. It exports both Git trees to scratch, adds only the scenario test file to the baseline, and builds test binaries once. The M6 benchmarks are unchanged. Both use Go 1.27.5, CGO disabled, GOMAXPROCS=2, GOGC=100 and the default memory limit. After 150 ms warm-ups per workload, five pairs alternate starting sides with 500 ms benchmark targets. Fixtures are generated outside the timers. OS file caches remain warm. No outliers were removed. Values are independent sample medians and min–max ranges. Percentages compare medians. Small shifts within overlapping ranges may be noise.

| Workload | Median ms/op, baseline → RC | Time Δ | Range ms/op, baseline → RC | Median B/op | Bytes Δ | Median allocs/op |
| --- | ---: | ---: | --- | ---: | ---: | ---: |
| Parse5000Keys/json | 1.5659 → 1.5307 | -2.2% | 1.5251–1.5833 → 1.5257–1.5349 | 1,765,318 → 1,765,318 | 0.0% | 30,054 → 30,054 |
| Parse5000Keys/toml | 28.6869 → 2.6871 | -90.6% | 28.4401–33.1501 → 2.6792–2.7093 | 2,554,160 → 2,151,013 | -15.8% | 16,100 → 16,481 |
| Parse5000Keys/yaml | 6.5498 → 6.4519 | -1.5% | 6.4781–6.8418 → 6.3973–6.6589 | 4,150,169 → 4,151,764 | 0.0% | 54,858 → 54,858 |
| Parse5000Keys/env | 1.5795 → 1.5505 | -1.8% | 1.5621–1.6307 → 1.5422–1.5795 | 1,590,741 → 1,590,738 | 0.0% | 10,053 → 10,053 |
| Merge10Layers5000Keys | 15.0281 → 9.8908 | -34.2% | 14.9617–16.1841 → 9.7497–10.1950 | 27,120,444 → 16,320,000 | -39.8% | 65,162 → 20,000 |
| ResolveFileBacked10Layers5000Keys | 40.3751 → 26.6662 | -34.0% | 39.5423–49.6948 → 25.8787–39.9264 | 58,758,560 → 35,957,515 | -38.8% | 416,248 → 320,906 |
| Provenance10Layers5000Keys | 3.9170 → 2.6377 | -32.7% | 3.8871–4.0822 → 2.5907–2.6891 | 11,360,427 → 10,483,869 | -7.7% | 10,001 → 10,001 |
| Scenario/Small | 0.0521 → 0.0494 | -5.1% | 0.0500–0.0536 → 0.0492–0.0508 | 30,813 → 28,671 | -7.0% | 211 → 177 |
| Scenario/Nested | 2.3726 → 1.6151 | -31.9% | 2.3641–2.3994 → 1.5890–1.6282 | 3,280,994 → 2,132,575 | -35.0% | 37,031 → 19,484 |
| Scenario/Repeated | 0.4616 → 0.4467 | -3.2% | 0.4570–0.4803 → 0.4412–0.4485 | 136,390 → 105,086 | -23.0% | 1,050 → 609 |
| Scenario/History | 1.7487 → 1.7150 | -1.9% | 1.7427–1.8489 → 1.7071–1.8209 | 515,760 → 446,451 | -13.4% | 4,296 → 3,021 |
| Scenario/MediumVerify | 4.6907 → 3.5391 | -24.6% | 4.6789–4.7516 → 3.4774–3.8894 | 5,173,438 → 3,525,398 | -31.9% | 73,175 → 68,989 |
| CLI/Version | 5.2725 → 5.3368 | +1.2% | 5.1640–5.3018 → 5.1895–5.4203 | — | — | — |
| CLI/Resolve | 47.9207 → 35.0171 | -26.9% | 47.0722–57.6924 → 34.4317–35.6531 | — | — | — |
| StructuralDiff5000Keys | 5.4925 → 3.3920 | -38.2% | 5.4504–5.5752 → 3.3655–3.4305 | 2,929,649 → 1,176,522 | -59.8% | 15,966 → 15,966 |
| CLI/All | 9.2502 | — | 9.0865–9.4626 | — | — | — |

The shared-key workload overlays ten 5,000-key JSON files. File-backed timing includes manifest, reads, parsing and provenance. In-memory merge excludes initial root cloning and applies nine overlays. Provenance materializes every pointer and history. Diff compares 5,000 pre-parsed atomic arrays with 10% changed. Small loads a TOML service and YAML override. Nested uses three layers of 250 services with array and map children. Repeated imports the same dotenv environment 32 times. History loads one key 128 times and reads every revision. MediumVerify resolves and schema-checks eight environments with 500 keys in one manifest, using the same loop for both revisions.

Throughput inferred from file-backed medians rose from 24.77 to 37.50 sequential resolutions/s. The 34.0% time reduction and 38.8% byte reduction exceed the 25% goals. The slowest RC sample was 39.93 ms. The 15 ms goal remains open. TOML allocation count rose 2.4% despite a 15.8% drop in bytes. YAML bytes rose by 1,595 per operation (0.04%). No claim of a significant speedup for unchanged parsers or production capacity follows from these synthetic samples.

Real CLI rows include child creation, command and exit. Version uses `--version`, Resolve uses `verify --env base` without a schema on the ten-file workload, and All runs `verify --all --json` on the eight-environment fixture. v0.1.0 has no equivalent All command. Parent harness allocations are excluded from the table. Median sample maxima of macOS child `ru_maxrss` were 8,044,544 → 8,077,312 bytes for Version, 35,487,744 → 34,144,256 for Resolve and 11,517,952 for All. Maxima reflect different iteration counts. Startup rose 1.2% with overlapping ranges. Stripped native executables were 4,511,458 → 4,511,586 bytes (+128 bytes).

To repeat the mixed profile in a disposable baseline checkout, use a fresh scratch directory for the output files.

```sh
scratch=$(mktemp -d)
GOMAXPROCS=2 go test ./internal/config -o "$scratch/config.test" -run '^$' \
  -bench 'ResolveFile|Parse5000Keys/toml' -benchtime=2s \
  -cpuprofile="$scratch/cpu" -memprofile="$scratch/mem"
go tool pprof -top -nodecount=15 "$scratch/config.test" "$scratch/cpu"
go tool pprof -top -nodecount=15 "$scratch/config.test" "$scratch/mem"
```

## 7. Tests and platform qualification

The baseline passed uncached tests. On the candidate, formatting, diff whitespace checks, module verification, tidy consistency, vet, build, uncached tests, race tests and three consecutive `TestExecutableRun` runs passed on macOS. Statement coverage was **90.3%** overall (CLI 86.8%, config 94.4%, inspect 87.0%, process 65.4%, packaging 70.0%). M6 measured 82.7% with a different source set. Separate child binaries do not contribute to the profile. A new closed-output test initially supplied an incompatible manifest option to help. Correcting the fixture exercised the intended write failure. No existing assertions were dropped.

The golden fixture in `cmd/stratum/testdata/compat` uses all four formats, repeated imports, escaped pointers, sticky reference redaction, null, empty maps, typed arrays, a large integer, a local schema and scalar export. v0.1.0 produced the expected streams, with the absolute fixture directory normalized to `DIR`. Candidate tests compare text and JSON, incomplete diagnostics, exit codes and child output byte for byte. Additional tests cover mixed batch results, ordering, host-present unresolved references, exact and over-limit batches, flag incompatibility and output failure.

Two-worker 30-second parser fuzz runs passed with a 768 MiB Go soft memory limit. Final execution counts were JSON 59,512, YAML 424,083, TOML 31,792 and dotenv 70,810. Some reporting intervals showed zero new executions. The counts are observations for these bounded runs, not evidence of exhaustive input coverage.

Native macOS source installation and the archive smoke test exercise the quickstart. Both targets compile the application and test binaries with CGO disabled. **Linux amd64 runtime, race, signal, source installation and package smoke checks remain unverified for this candidate.** Historical CI does not qualify new code.

The five runtime modules retain their [pinned versions and licenses](../THIRD_PARTY_NOTICES.md). License and notice files for the modules matched their cached sources. The Go license matched the installed distribution. The graph also contains the test and tooling modules listed in [M6](m6-audit.md#dependency-review). The workflow-pinned govulncheck v1.10.0 reported no known matches for both target source graphs with tests or the native CLI module scan against the live Go database on 2026-12-30 UTC. These results are time-specific.

### Repeat the local gates

```sh
set -e
test -z "$(gofmt -l cmd internal scripts)"
git diff --check
go mod tidy -diff
go mod verify
go vet ./...
go build ./...
go test -count=1 -timeout=5m ./...
go test -race -count=1 -timeout=5m ./...
go test -count=3 -timeout=2m ./cmd/stratum -run '^TestExecutableRun$'
go test -count=1 -covermode=atomic -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
for target in FuzzJSON FuzzYAML FuzzTOML FuzzDotenv; do
  GOMAXPROCS=2 GOMEMLIMIT=768MiB go test ./internal/config -run '^$' \
    -fuzz "^$target$" -fuzztime=30s -parallel=2 -timeout=90s
done
tools=$(mktemp -d)
GOBIN="$tools" go install golang.org/x/vuln/cmd/govulncheck@v1.10.0
GOOS=darwin GOARCH=arm64 "$tools/govulncheck" -show verbose -test ./...
GOOS=linux GOARCH=amd64 "$tools/govulncheck" -show verbose -test ./...
"$tools/govulncheck" -C cmd/stratum -scan module -show verbose
```

## 8. Candidate artifacts

The [packaging and installation instructions](installation.md#release-preparation) produce `stratum-v0.2.0-rc.1-darwin-arm64.tar.gz` and `stratum-v0.2.0-rc.1-linux-amd64.tar.gz` in `dist/`. Each contains the executable, quickstart, license, notices, documentation and benchmark evidence. Use the adjacent `SHA256SUMS` for the exact build. Rebuild into another empty directory with the same commit and run `diff -r` on the two package directories before adding local evidence. Inspect the extracted executables with `file` and `go version -m`. Run the smoke script on each native host.

## 9. Cost and storage

Additional external expenditure was **$0.00**. All qualification ran locally on synthetic data. No CI jobs, remote writes, paid services, new runtimes or container environments were used. The dedicated temporary Go build cache, profiles and reconstruction directories were session-local. Shared caches and historical evidence were preserved. Free space remained above 56 GB during observed qualification checks.

## 10. Portfolio

Stratum is a single-binary Go CLI that records the source and history of typed configuration values, compares environments, validates local schemas and executes trusted subprocesses with explicit environment variables.

### Résumé bullets

- Reduced median resolution time 34.0% and allocated bytes 38.8% on a ten-layer, 5,000-key local workload, measured across five alternating pairs on an Apple M2.
- Reduced flat 5,000-key TOML parse latency 90.6% by batching independent definitions and checking cross-batch duplicates against stable decoder behavior.
- Added deterministic batch verification and CI drift statuses, protected v0.1.0 behavior with golden tests and measured 90.3% statement coverage on macOS.

### Interview discussion

Explain why only independent TOML assignments can be batched, why map iteration can be unordered in merge but must be ordered for diagnostics, how earlier secret references affect later literal overrides, and why cross-compilation cannot validate signal delivery. Discuss the trade-off between history ownership and copying mutable payloads, and why parser limits cannot bound schema evaluation.

## 11. Remaining gates

1. Obtain separate authorization for any remote branch or CI activity. Use an authorized native Linux amd64 host and macOS arm64 host. Run the complete verification workflow on the proposed source, including Linux fuzzing, and repeat source installation, package builds and native smoke tests. Confirm child statuses, cancellation and checksum verification.
2. Retain the trust boundaries. Schema evaluation and individual I/O calls have no hard deadline. Terminal readers may need redirected stdin. Process groups cannot contain escaped descendants. Filesystem links are followed. Ordinary literals, child output and privileged inspection can expose data.
3. Review results, fix any failures and rerun affected gates. Finalize stable release notes, version references and checksums. Obtain explicit merge and publication approval. Review and merge the exact approved changes, then create a fresh `v0.2.0` tag on the approved commit only after confirming the name is unused. Pushing the stable tag triggers the release workflow, including publication after its gates.
4. Verify the workflow's two builds agree, both native smoke jobs pass and the published archives and SHA-256 manifest match. Never reuse RC checksums for a stable build with different metadata.
