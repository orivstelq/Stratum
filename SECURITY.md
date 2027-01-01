# Security

## Reporting a vulnerability

Use the repository's private vulnerability reporting mechanism if enabled, or contact a maintainer through an established private channel. Include the affected version, platform, impact, and a minimal reproduction with synthetic data. Keep real secrets and private configuration out of reports.

## Security boundaries

Stratum is designed for trusted manifests, schemas, layer files, and executables. It follows filesystem links and runs children with the user's privileges. Input-size, depth, and node limits bound parsing. Schema evaluation has no independent work budget and should use trusted schemas. Schema references are restricted to the loaded document and the compiler uses embedded standard metaschemas for dialects.

Inspection redacts values at paths tainted by recognized file-layer secret references. Ordinary strings and host mappings do not imply sensitivity. Only `run` resolves winning secret references from the host environment. It passes selected values to the child without persisting them. This provides no memory-erasure guarantee. Child output and privileged inspection can disclose child data. Avoid putting sensitive material in keys, filenames, or ordinary configuration values.

Process groups support signal forwarding and escalation. They do not confine descendants that leave the group. Terminal descriptors pass through without foreground job control. See the [audit and verification record](docs/m6-audit.md).

## Gate candidate boundary

The optional Gate companion accepts trusted local snapshots and a separately trusted policy. It never resolves secret references or runs configured commands. The supervised worker uses a deadline, bounded protocol and value-free report, but a Go soft memory target and separate worktrees do not establish hard resource limits or input-origin confinement. Do not use the trusted-fixture example with arbitrary fork or externally supplied configuration. Independent filesystem, network, CPU, memory and authority qualification is required first. See [Gate adoption](docs/gate-adoption.md).

The corrective candidate also prepares a confined synthetic evaluation path. Role-bound descriptor opens and vetted immutable staging address input-origin selection, while separate Linux host controls cover operating-system containment. That path requires qualified staging, runtime and independent authority evidence on the exact revision. The local trusted-fixture boundary remains in force during corrective qualification.
