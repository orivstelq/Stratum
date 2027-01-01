# Stratum v0.3.0 release verification

Stratum supports Linux amd64 and macOS arm64. Maintenance covers correctness, compatibility and dependency updates. No configuration migration is required for manifest version 1. See [installation](installation.md), [command examples](../README.md) and [machine output](json-output.md).

## Evidence and scope

The [candidate engineering record](rc1.md) describes the earlier local checkpoint. Its outstanding Linux gate applies to that checkpoint. The [native verification runs](https://github.com/orivstelq/Stratum/actions/workflows/verify.yml) and [tagged builds](https://github.com/orivstelq/Stratum/actions/workflows/release.yml) are the release record. Match the commit shown by `stratum --version` to the commit referenced by [v0.3.0](https://github.com/orivstelq/Stratum/releases/tag/v0.3.0).

The measurements in the earlier candidate record are historical v0.2.0 evidence. See [Phase 3](gate-phase-3.md) for the Gate qualification history.

## Release checks

The verification workflow checks formatting, whitespace, module consistency, vet, uncached tests, race tests, builds and known Go advisories on both platforms. Linux also runs the bounded parser fuzz targets. Pull requests and main builds exercise source installation and native archive installation. The tag workflow compares two independent package builds. Both native smoke jobs rebuild and check their archive digests against that result before installation. Publication requires matching digests again. Jobs exchange a checksum of the archive manifest without retaining intermediate Actions artifacts.

The public archives contain the CLI, examples, project license, dependency notices and documentation. SHA-256 checksums detect byte changes when obtained from a trusted source. The release does not provide cryptographic signatures.

## Operational boundaries

Only trusted files, schemas and commands should be used. Input limits do not bound schema evaluation time. File reads follow symlinks. No terminal foreground handoff is performed and descendants can leave the supervised process group. Redaction tracks declared file references, including overridden references. Plain strings, host mappings, child output and privileged process inspection can reveal values. Stratum provides no process containment or memory-erasure guarantee. See [security boundaries](../SECURITY.md).

## Supported use in v0.3.0

The supported workflow uses reviewed local configurations and a separately trusted policy. Both archives include Stratum, stratum-gate, gate-summary, examples and documentation. The recorded demo lives in the source tree. To roll back, restore the verified [v0.2.0 bundle](https://github.com/orivstelq/Stratum/releases/tag/v0.2.0) and remove the optional tools.

The owner limited this release to trusted inputs after the [corrective qualification](https://github.com/orivstelq/Stratum/actions/runs/53090290455). The historical hold on external-input enforcement remains in effect. Synthetic confinement results apply to the tested fixtures and environment. No independent human approval or protected evaluator is claimed. Do not use the companion as an approval authority for untrusted contributions. See [adoption](gate-adoption.md) and [security boundaries](../SECURITY.md).
