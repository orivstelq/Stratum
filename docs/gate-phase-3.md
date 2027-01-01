# Stratum v0.3.0 qualification record

The local pre-PR record below preserves the incoming and final dirty-source evidence. The authorized continuation is [PR #10](https://github.com/orivstelq/Stratum/pull/10), whose Verify runs report native Linux amd64 and macOS arm64 qualification, two independent native archive builds, and the separate synthetic host-control job. Exact run identities, archive digests, interrupted performance observations and final dispositions remain outside the measured source in the evidence ledger. The host-control rehearsal confirmed containment on a disposable rootless Linux runner and reproduced the cross-root origin limitation. Native verification includes a disposable upgrade and byte-identical rollback to the pinned public v0.2.0 archive. Independent authority, input-origin confinement, and the ten-pair performance result remain separate gates. No release has been promoted.

## Local pre-PR record

Phase 3 continues the intact local, uncommitted Phase 1–2 candidate on `feature/typed-review-gate`. The frozen v0.2.0 baseline and remote main both resolve to `43c1b1b2a4ce1caa6a01d361868db070d6ea9263`. The annotated v0.2.0 tag object is `7f7bfdd1d44edc94ac4b26b7e87d2a577c717936`. The incoming private snapshot inventory SHA-256 is `ec8901472c1bab0dc643864f87d9be75046649cf1e562c0a0469caf05ac7696d`, 159 source entries with original modes and index state. Independent reconstruction from HEAD plus patches and intended untracked source matched every entry. Incoming v0.3.0-rc.1 archives and SHA256SUMS were verified and reproduced byte-for-byte. No changes were made to that evidence.

The public repository is `orivstelq/Stratum`, main default, latest published release v0.2.0, no open PR and no returned v0.3.0 tag. Actions read-only settings were enabled with allowed actions all. The protection API reported main unprotected and the Pages API returned 404, so independent workflow authority and hosting are not established. Remote operations were read-only. No publication authority or hosted-cost verification exists.

## Local implementation and verification

The independently written expected-decision table precedes Phase 3 tests in the local evidence directory. An independent flattened JSON oracle uses its own segment escaping, types/values, set union and linear rule scan, and compares complete ordered decisions for mixed grants, denials, structural boundaries, type changes, exact int64 bounds, Unicode, empty and escaped segments, null, arrays and renamed paths. Independent fixture families resolve two separate roots with repeated imports, explicit host maps and sticky referenced-value overrides. They reject missing host, base or candidate schema failure, cycles and missing manifests. The binary integration uses paths with spaces, a separate invocation directory and synthetic ambient canaries; it requires exact repeated value-free output. Existing example goldens remain byte-for-byte. The resource tests cover the 4,096 decision boundary and one over, and the 256 KiB policy boundary and one over.

The worker decoder now prechecks the request fields and size, bounds the response by envelope size, decodes each decision with an encoded-size bound before its typed array fields, rejects inconsistent reason/count/status metadata, and confirms canonical encoding. The parent rechecks the deadline after decoding. The output writer accesses the descriptor using SyscallConn, preserves nonblocking state, checks restoration errors, and verifies writable status flags. A Darwin regression test initially observed kernel-added pipe status bit 0x10000; the test checks the user-modifiable blocking, append, async and access bits, which are restored.

Controlled tests established a 200 ms stalled-input deadline with approximately 203 ms cleanup; a helper retaining an inherited pipe after worker exit was rejected after about 1.010 s, and both the leader and finite test descendant were absent afterward. Four synchronized cancelled workers were reaped in about 84 ms with goroutines 2 to 2 and descriptors 6 to 6. Native normal and race runs passed the new supervisor tests, including malformed/truncated/trailing/oversized documents, partial allow followed by nonzero exit, mismatched fields, pre-spawn/early cancellation, repeated cancellation, two real interrupt signals, closed/blocked/short output, minimal worker environment and preserved descriptor state. The production worker does not spawn descendants; the retained-pipe test intentionally uses a finite test-only child. A parent killed uncatchably still requires independent process-group/job cleanup.

Native ordinary and race runs passed all eight tested incoming packages; the new recorder and isolation probe also build. The probe's later pure staging and local endpoint tests passed without claiming Linux enforcement. The later wrapper test verified that an apparent exit-0 allow with unexpected stderr is treated as unavailable and the original process status is captured. Coverage in the same package scopes is internal/gate 87.7% versus Phase 1 84.4%, cmd/stratum-gate 74.4% versus 91.9% (new worker code and subprocess bodies do not contribute to parent coverage), and gate-summary 87.0%. No assertions or minimum budgets were reduced.

All seven fuzz targets were discovered at runtime and run independently for the full 30 seconds, with one worker, Go soft memory target 768 MiB, and 90-second per-target timeout. The seed corpora were replayed locally.

| Target | Executions | Result |
| --- | ---: | --- |
| `FuzzJSON` | 179,622 | PASS |
| `FuzzYAML` | 17,723 | PASS |
| `FuzzTOML` | 15,408 | PASS |
| `FuzzDotenv` | 196,266 | PASS |
| `FuzzPolicy` | 21,307 | PASS |
| `FuzzDecisions` | 309,622 | PASS |
| `FuzzWorkerResponse` | 538,231 | PASS |

```sh
export GOTOOLCHAIN=local GOTELEMETRY=off GOPROXY=off GOMAXPROCS=2 GOMEMLIMIT=768MiB
gofmt -l cmd internal scripts
git diff --check
go mod tidy -diff
go mod verify
go vet ./...
go test -p 1 -count=1 -timeout=5m ./...
go test -p 1 -race -count=1 -timeout=5m ./...
go build -p 1 ./...
go test -p 1 -cover -count=1 ./cmd/stratum-gate ./internal/gate ./scripts/gate-summary
FUZZ_LOG_DIR="$PWD/bin/phase3-evidence/fuzz" FUZZ_PARALLEL=1 bash scripts/fuzz-all.sh
```

Raw native and fuzz logs are in `bin/phase3-evidence/native-verification.txt` and `bin/phase3-evidence/fuzz/`. The final replay separately checks the entire final source.

## Independent isolation and authority

`AGENTS.md` prohibits enabling Docker without explicit approval and this native host is Darwin arm64. The offline synthetic rootless Podman harness is prepared in `scripts/qualify-isolation.sh` and `scripts/isolation-probe`, which are excluded from the distribution. Local preflight returned 2 (native Linux amd64 required), the probe cross-compiled for Linux amd64, and its pure fixture allowlist and host-local endpoint controls passed. No container was created or privileged host setting changed. A future disposable native Linux owner must use already available rootless Podman with cgroup v2. The harness builds a scratch image from already cached static binaries, mounts only maintainer-known synthetic fixtures read-only, uses network none, no proxy credentials, dropped capabilities, non-root identity, no new privileges, finite CPU/memory/swap/PIDs and outer timeouts. It records outsider inspect data and effective cgroup, route and mount observations, proves intended reads and blocked writes, tests a local positive connection versus an isolated negative, and exercises throttling, a bounded low-memory OOM control, cancellation, and trusted policy denial despite a forged candidate policy. It includes absolute, parent and symlink accesses to other intended mounted synthetic roots and withholds an external-candidate qualification claim. These are prepared controls, not observed Linux enforcement.

| Axis | Positive and negative observation required | Current disposition |
| --- | --- | --- |
| CPU | Effective quota/period, membership and increased throttling counter under bounded load | BLOCKED — no native Linux runtime |
| Memory | Effective hard maximum, zero swap, peak/events, bounded OOM and outsider OOM status | BLOCKED — no qualified cgroup |
| Filesystem | Intended reads, failed writes, outside marker unavailable and mount inventory; separate cross-root access test | BLOCKED — v1 permits cross-root references; no origin confinement |
| Network | Functioning host-local endpoint, isolated negative connect, routes and interfaces, offline allowed review | BLOCKED — no demonstrated namespace boundary |
| Authority/cleanup | Fixed trusted binaries/policy/revisions, no candidate authority, container removal and independent reviewer | BLOCKED — main unprotected, no independent approval or native observer |

The trusted fixture workflow remains manually opt-in and outside active workflows. Candidate workflow, binary and policy edits cannot establish independent approval. A worker deadline or Go heap target is not isolation. Native Linux, hosted jobs, authority and external candidate support remain binding release gates. The original manifest and CLI continue to permit trusted local paths, including absolute, parent and symlink traversal.

## Local interactive documentation

`site/` is an explicit four-file deployable allowlist: `index.html`, `style.css`, `demo.js`, `cases.js`. The generator invokes the actual local Gate and summary binaries for allowed, logging denial, sensitive denial, schema error and unchanged cases, compares JSON and diagnostics byte-for-byte with trusted goldens, captures text and Markdown and rejects synthetic canary disclosures in recorded output. The drift check passed. No network calls, dependencies or live execution occur in the demo. Current public links point to v0.2.0, and the future v0.3.0 links are staged outside the deployment files.

Native headless Chrome 159.0.8154.113 in a disposable profile passed 1280×900, 375×812 and 320×720 layouts, all recorded views, native keyboard activation, long pointer wrapping without page overflow, clipboard copy, status/code contrast (7.02 and 13.69 for the selected allowed/code surfaces), anchor navigation, no-script fallback and no observed console errors. The first keyboard harness incorrectly dispatched Enter; corrected the focus/Space event and retained the initial failure log. Screenshots and browser logs remain private in `bin/phase3-evidence`. No Pages site is verified. No deployment occurred.

```sh
go run ./scripts/record-demo bin/phase3-evidence/stratum-gate bin/phase3-evidence/gate-summary "$PWD" site/cases.js --check
node scripts/test-demo-browser.mjs '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome' "$PWD/bin/phase3-evidence"
```

## Advisory and archive preflight evidence

The previously built repository-pinned scanner from cached `golang.org/x/vuln@v1.10.0` was reused. The module checksum from the offline module cache is `h1:W/Im35AGknunDiqBysVe9VoMfaeTJE7lptrD+1s//aE=`; the source-built scanner's embedded version is `v0.0.0` because it was built from the module cache without VCS/version injection. The compiler is Go 1.27.5. The scanner reported the live public database `https://vuln.go.dev`, last updated 2026-12-16 21:59:06 UTC. Source scans including tests and shipped code for native darwin/arm64 and cross-target linux/amd64 both returned zero and reported no vulnerabilities on 2026-12-31 local time. Linux target source scanning is not native execution. The earlier public v0.2.0 Release and Verify runs (52654514197, 52653507178) are historical baseline observations and provide no Phase 3 qualification.

`archive.go --verify` validates a trusted explicit inventory before extraction. It requires the single expected root, lexical traversal, normalized USTAR headers, zero owners and timestamps, exact file/directory and executable modes, bounded compressed and expanded sizes, no unsafe, unexpected, duplicate or omitted members, valid gzip trailer and no appended stream. Checksum inventory and byte digests complement the member checks; a trusted independently obtained checksum is still required to authenticate archive bytes. Tests exercise duplicates, unsafe parent names, missing/extra members, links, altered modes/owners, oversized/truncated files and trailing bytes. The preliminary dirty stable-version v0.3.0 native archive smoke passed before final replay, including extracted binaries from a temporary path with spaces and a minimal environment. Stable-version rehearsal digests differ from the incoming RC digests; no stable tag or public release exists.

The release workflow retains its stable-tag automatic publication condition. Prepared post-publication validation is a read-only native macOS and Linux matrix that independently downloads the two archives and SHA256SUMS, matches the checksum-manifest digest from qualification and exercises native smoke. It is not enabled through any remote action in this session. The changelog's exact `## v0.3.0` heading extracts the prepared release notes; the preceding note and all website/download links preserve v0.2.0 as the latest published version.

## Performance disposition: BLOCKED — competing workloads

The private incoming source and final benchmarked Gate implementation are available, but no separate exact Phase 1 source tree exists. Do not reconstruct one from favorable assumptions. `scripts/compare.sh` is the historical v0.1.0 comparison; `scripts/compare-phase3.sh` instead materializes fresh v0.2.0, frozen incoming and final snapshots, holds compiler/flags/cores and benchmark source constant, and confirms original CLI binary equality with identical v0.2.0 metadata. The planned Phase 3 test uses ten independent paired AB/BA rounds, exact 10 × 5,000 workloads, prior small, no-drift, sparse, dense, near-limit, schema success/failure, incomplete and worker cases, plus a shared new test-only summary render/decode-render benchmark. First-run warmups are kept separately. True cold filesystem conditions cannot be guaranteed safely on this shared machine. The predefined primary material threshold is ≥15% median paired slowdown and ≥2 ms absolute median difference with 8 of 10 signs consistent; startup/small threshold is ≥20% and ≥1 ms. No meaningful tail estimate from ten samples.

The original byte-identical CLI build comparison succeeded. The first timing attempt completed one pair before a competing Logmantle workload was observed; the retry checked idleness before/after each subgroup, preserved the incomplete attempt, waited the predefined 180-second budget and returned BLOCKED because competition persisted. No complete ten-pair series was obtained. The partial observations below are explicitly inconclusive, not accepted regression evidence. All warmup, slow and interrupted samples remain in the raw logs (`paired-phase3-first-interrupted.txt`, `paired-phase3-retry.txt`). The earlier Phase 1/2 medians remain historical, and process startup cannot explain an in-process difference.

| Partial round observation | Baseline/incoming ms | Final ms |
| --- | ---: | ---: |
| Original 10-layer resolution | 25.890 | 28.830 |
| Original CLI resolve | 34.997 | 34.627 |
| Original structural diff | 3.443 | 3.433 |
| In-process Gate review | 68.020 | 70.014 |
| Typed comparison | 5.616 | 5.827 |
| Worker startup | 5.631 | 5.696 |
| Small allow (startup outlier) | 40.222 | 77.770 |
| Small deny | 11.325 | 11.336 |
| Large no drift | 82.137 | 83.612 |
| Large sparse | 80.191 | 81.078 |
| Large dense | 94.134 | 98.126 |
| Large at 4,096-decision limit | 95.015 | 99.744 |
| 500-entry Markdown render only | 0.416 | 0.422 |
| 500-entry canonical decode and Markdown render | 0.970 | 1.499 |

One pair cannot establish a repeatable material regression or performance qualification. The stricter bounded canonical decode does additional validation work; profiles and ten qualified pairs are required before attributing any material regression. No favorable sample was selected or used for tuning. Reproduce with a genuinely idle host:

```sh
bash scripts/compare-phase3.sh bin/phase3-private/incoming/source > bin/phase3-evidence/paired-phase3-complete.txt
```

## Coverage review

Full native coverage replay returned original Stratum 86.8%, config 94.4%, inspect 87.0%, process 65.4%, Gate command 74.4%, internal Gate 87.7%, archive scripts 64.9%, summary 87.0%. The coverage report identified the private worker body as excluded by process-boundary instrumentation, so additional in-process transport tests exercise successful/failing evaluation, missing policy/snapshot, incomplete schema, malformed input, read failure and short output. Additional reason/cardinality and archive file preflight tests cover direct validation failure branches. Browser and isolation-probe integration evidence is distinct from unit coverage. Remaining uninstrumented branches include rare OS descriptor/launch failures and true Linux enforcement paths. Synthetic canaries remain limited to intended fixture inputs; reports, diagnostics, summary and site output expose no protected payload.

## Preflight ledger

| Binding area | Disposition | Qualification evidence |
| --- | --- | --- |
| Incoming source preservation | PASS | Private index/patch snapshot and byte-verified reconstruction |
| Original compatibility | PASS locally | Unchanged source/dependencies, identical binary with matching metadata, original tests and golden streams |
| Deterministic typed decisions and supervisor | PASS locally | Independent oracle, real fixture family, canonical bounded protocol, cancellation/reaping and output tests |
| Native macOS | PASS locally | Unit, race, coverage, seven full-duration fuzz targets, source/packaged behavior, scanner |
| Native Linux amd64 | BLOCKED | Cross-build/source scan only; no native qualifying host available |
| Hosted verification | BLOCKED | No authorization or verified incremental hosted cost for new jobs; baseline public runs prove only baseline |
| Independent isolation and authority | BLOCKED | Rootless Linux harness prepared; no demonstrated containment, origin confinement, protected authority or independent reviewer |
| Trusted fixture local use | PASS locally | Actual wrapper, renderer, examples and schema failure cases |
| Arbitrary external candidate use | BLOCKED | Binding isolation and review open |
| Performance ten-pair qualification | BLOCKED | Attempts interrupted by independently observed competing workload |
| Dirty stable-version distribution rehearsal | PASS preliminary | Strict preflight, native smoke; final independent pair evidence outside this source report |
| Static site and docs | PASS locally | Recorded binary fixture drift check; native browser checks and private screenshots |
| Publication and deployment | BLOCKED | No binding full qualification or remote mutation authorization; v0.2.0 remains current |
| Cost and storage | PASS observed local spending / warning | $0 additional observed expenditure, no hosted billing data verified; disk under 80 GB warning and above 40 GB stop threshold |

## Prepared handoff

The proposed PR body, exact stable notes extraction, staged site links and scoped promotion commands are private under `bin/phase3-evidence`. No independent human approval is represented by self-review. Before any remote action the user must explicitly approve the exact reviewed content and automatic effects of a commit, branch push and PR, verify zero hosted incremental cost and provide a qualifying native Linux host/runner and independent isolation/authority review. Merge, stable tag publication and deployment need separate approval and final clean-source qualification. Do not change branch protection, billing, visibility, permissions or Pages settings in this milestone.

Local source and generated evidence remain private and uncommitted. Final source identity, final independent replay, exact stable-stamped **dirty** archive digests, and any final package test outcomes are recorded outside this measured source in `bin/phase3-evidence/final-source-identity.txt`, `final-replay.txt`, `stable-final-A/SHA256SUMS`, and `final-package-qa.txt`, avoiding circular artifact hashes. The archive contains this report and verified synthetic site data, never the evidence or snapshot directories. No paid activity or model calls were made. Preserve the verified v0.2.0 archive and use the disposable-prefix rollback procedure from installation guidance if qualification fails.

## Corrective qualification continuation

The corrective candidate retains the original source checkpoint, historic host-only results and previous performance observations. The new confined reader, immutable staging, separate synthetic authority rehearsal, kernel file-open observer, native verification workflow and paired comparison preparation are separate qualifications. A result from an earlier source identity is historical evidence. Record actual final commit, tree, run IDs, coverage, archive digests, performance and reviewer dispositions in the qualification ledger after execution. The ten-pair benchmark from the original plan must complete on the guarded original checkpoint; after corrective code is verified and committed, repeat the binding comparison on that final tree and run the incremental checkpoint and matched confined-reader measurements. No interrupted rounds may be pooled. The original CLI binary comparison uses identical version and commit metadata and checks every original source file byte for byte; additive confined code must still pass the actual binary comparison. Publication remains withheld pending every binding gate.

The original guarded series completed all ten paired observations at checkpoint `25945ba7b4e1451b546a67b33f8c47106aa8143d` after the competing campaign stopped. It excluded the warmup and all earlier interrupted samples. Median original resolution was 26.764 → 26.406 ms, complete Gate review 65.336 → 65.406 ms, worker startup 5.561 → 5.588 ms, and dense supervised review 91.795 → 96.188 ms (median paired change +4.8%). Canonical summary decode/render of 500 entries increased 0.942 → 1.435 ms (+52.3% paired, +0.492 ms paired delta). None met all predeclared material-regression criteria. The small-allow samples had wide dispersion, so no causal performance claim follows. These results are historical for the checkpoint, and the corrected source requires separate final and incremental comparisons.

The corrective compatibility check first detected a changed original binary from compiling the additive confined adapter into the shared configuration package. The explicit `stratum_confined` Gate build tag isolates the additional code from the ordinary Stratum build. The original binary then matched byte for byte with both sides built at identical version and commit metadata. Native CI repeats that comparison and runs the default legacy suite and the confined variant suite. A legacy-build confined request refuses operationally; the packaged Gate and the full-featured source-install command select the confined variant. This isolates the capability without changing the original CLI or trusting candidate-selected execution mode.
