# Changelog

## v0.2.0-rc.1 (local candidate)

- Check up to 32 environments with `verify --all` and opt into exit 1 on structural drift with `diff --fail-on-change`.
- Reduce resolution and diff allocations. Batch independent TOML assignments while retaining duplicate and numeric checks.
- Isolate nested arrays and maps in returned history entries.
- Build normalized archives on macOS and Linux with Go 1.27.5. Keep prerelease tags out of automatic publication.
- Retain manifest version 1, all existing inspection formats and default exit statuses. See the [qualification report](docs/rc1.md).

## v0.1.0

- Resolve typed configuration from TOML, YAML, JSON, and dotenv layers with ordered imports and provenance.
- Inspect configuration with `explain`, compare environments with `diff`, and validate local schemas with `verify`.
- Launch trusted commands with explicit environment exports, winning runtime secrets, and Unix process-group cleanup.
- Provide version reporting, a runnable quickstart, and checksum-verified archives for Linux amd64 and macOS arm64.
