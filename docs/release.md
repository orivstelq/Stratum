# Stratum v0.2.0 release verification

Stratum supports Linux amd64 and macOS arm64. Maintenance covers correctness, compatibility and dependency updates. No configuration migration is required for manifest version 1. See [installation](installation.md), [command examples](../README.md) and [machine output](json-output.md).

## Evidence and scope

The [candidate engineering record](rc1.md) describes the earlier local checkpoint. Its outstanding Linux gate applies to that checkpoint. The [native verification runs](https://github.com/orivstelq/Stratum/actions/workflows/verify.yml) and [tagged builds](https://github.com/orivstelq/Stratum/actions/workflows/release.yml) are the release record. Match the commit shown by `stratum --version` to the commit referenced by [v0.2.0](https://github.com/orivstelq/Stratum/releases/tag/v0.2.0).

The stable promotion leaves the measured Go implementation, modules and synthetic fixtures unchanged. The [five alternating pairs](benchmarks/rc1.txt) compare v0.1.0 and the candidate on an Apple M2 with Go 1.27.5. Their results describe that workload. The historical Linux data used a different host. File-backed resolution took 26.67 ms at the median, above the exploratory 15 ms goal. CLI startup rose 1.2%, flat TOML allocations rose 2.4% and the candidate executable grew by 128 bytes. The original macOS coverage profile measured 90.3%.

## Release checks

The verification workflow checks formatting, whitespace, module consistency, vet, uncached tests, race tests, builds and known Go advisories on both platforms. Linux also runs the bounded parser fuzz targets. Pull requests and main builds exercise source installation and native archive installation. The tag workflow compares two independent package builds. Both native smoke jobs rebuild and check their archive digests against that result before installation. Publication requires matching digests again. Jobs exchange a checksum of the archive manifest without retaining intermediate Actions artifacts.

The public archives contain the CLI, examples, project license, dependency notices and documentation. SHA-256 checksums detect byte changes when obtained from a trusted source. The release does not provide cryptographic signatures.

## Operational boundaries

Only trusted files, schemas and commands should be used. Input limits do not bound schema evaluation time. File reads follow symlinks. No terminal foreground handoff is performed and descendants can leave the supervised process group. Redaction tracks declared file references, including overridden references. Plain strings, host mappings, child output and privileged process inspection can reveal values. Stratum provides no process containment or memory-erasure guarantee. See [security boundaries](../SECURITY.md).
