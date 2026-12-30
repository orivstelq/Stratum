# Changelog

## v0.2.0

- Run `stratum verify --all` to check up to 32 environments in name order. Failed and incomplete checks exit 2. Verification leaves secret references unresolved.
- Use `stratum diff base production --fail-on-change` for exit 1 on drift. Default output and exit codes are unchanged.
- Preserve manifest version 1 and existing inspection JSON. Returned history entries now own their nested arrays and maps.
- Reduce median resolution latency 34.0% and allocated bytes 38.8% on the [five-pair Apple M2 workload](https://github.com/orivstelq/Stratum/blob/v0.2.0/docs/rc1.md#6-paired-measurements). The 15 ms target remains open.
- Package with Go 1.27.5 for macOS arm64 and Linux amd64. See [installation and upgrade instructions](https://github.com/orivstelq/Stratum/blob/v0.2.0/docs/installation.md) and [release verification](https://github.com/orivstelq/Stratum/blob/v0.2.0/docs/release.md).

## v0.1.0

- Resolve typed configuration from TOML, YAML, JSON, and dotenv layers with ordered imports and provenance.
- Inspect configuration with `explain`, compare environments with `diff`, and validate local schemas with `verify`.
- Launch trusted commands with explicit environment exports, winning runtime secrets, and Unix process-group cleanup.
- Provide version reporting, a runnable quickstart, and checksum-verified archives for Linux amd64 and macOS arm64.
