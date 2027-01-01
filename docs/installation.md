# Installation and release verification

Stratum supports Linux amd64 and macOS arm64.

## Prebuilt binary

Download the archive for your platform and [SHA256SUMS](https://github.com/orivstelq/Stratum/releases/download/v0.2.0/SHA256SUMS) from the [v0.2.0 release](https://github.com/orivstelq/Stratum/releases/tag/v0.2.0).

- [Linux x86-64](https://github.com/orivstelq/Stratum/releases/download/v0.2.0/stratum-v0.2.0-linux-amd64.tar.gz)
- [macOS Apple silicon](https://github.com/orivstelq/Stratum/releases/download/v0.2.0/stratum-v0.2.0-darwin-arm64.tar.gz)

From the download directory, set `target` to the appropriate value and run:

```sh
(
  set -e
  target=linux-amd64               # Use darwin-arm64 on Apple silicon.
  version=v0.2.0
  name="stratum-$version-$target"
  archive="$name.tar.gz"
  awk -v file="$archive" '$2 == file { print; n++ } END { if (n != 1) exit 1 }' \
    SHA256SUMS > "$archive.sha256"
  if command -v sha256sum >/dev/null; then
    sha256sum -c "$archive.sha256"
  else
    shasum -a 256 -c "$archive.sha256"
  fi
  gzip -t "$archive"
  tar -xzf "$archive"
  mkdir -p "$HOME/.local/bin"
  install -m 0755 "$name/stratum" "$HOME/.local/bin/stratum"
  "$HOME/.local/bin/stratum" --version
)
```

Use a new download directory to avoid overwriting an earlier extraction. Add `$HOME/.local/bin` to `PATH` if needed. Checksums detect corruption and rely on obtaining `SHA256SUMS` from the trusted release. The archive also includes the quickstart and third-party notices.

For an upgrade, preserve the previous executable or verified bundle first. Test the new executable in the extracted directory with `--version` and `--manifest "$name/examples/quickstart/stratum.toml" verify --all` before replacing the installed copy. Restore the earlier executable to roll back. Existing v1 manifests need no migration. The two new switches require v0.2.0 or later.

To uninstall, remove the binary from the location you chose. The example command is `rm "$HOME/.local/bin/stratum"`. Remove the extracted bundle separately if desired. Your manifests and layer files are independent of the installation.

## Go source installation

Use Go 1.27.5 or later. From a checkout of the desired revision:

```sh
go install -trimpath ./cmd/stratum
```

The binary is written to `GOBIN` if configured, or the first Go workspace entry's `bin` directory. Remove that installed binary to uninstall.

Given an existing tag, use the module path and version:

```sh
go install github.com/orivstelq/stratum/cmd/stratum@v0.2.0
```

`--version` prints the build version and commit when available. Source builds can show `devel`, a `-dirty` commit suffix, or `unknown` when the build has no commit metadata.

## Release preparation

On macOS or Linux with Go 1.27.5, Bash, tar, gzip and a clean checkout of the release tag, use a fresh output directory.

```sh
scripts/package-release.sh v0.2.0 "$(git rev-parse HEAD)" dist
scripts/smoke-release.sh v0.2.0 "$(git rev-parse HEAD)" dist
```

The packaging script requires an empty output directory. It builds both targets with CGO disabled and trimmed paths, normalizes archive metadata, checks the gzip stream, verifies extracted contents, and writes and checks `SHA256SUMS`. Rebuilding with the same inputs and tools produces the same archive bytes. The smoke script exercises the binary matching the native platform.

Only stable version tags can publish. The tag-only publication workflow reruns native verification and checks each archived binary on its matching OS before publishing. Both archives must include the approved [project license](../LICENSE) before publication.

## Optional Gate candidate (v0.3.0 development)

The candidate archives include `stratum`, `stratum-gate`, `gate-summary`, the Gate examples, contract and notices. Keep the same installation directory for `stratum` and install the other executables alongside it only when desired. Published v0.2.0 archives contain the original CLI only. Use a fresh output directory and the documented `VERSION COMMIT OUTPUT` packaging invocation; for a dirty local development candidate supply the real revision with `-dirty` and a candidate version such as `v0.3.0-rc.1`.

```sh
GOTOOLCHAIN=local GOTELEMETRY=off GOBIN="$PWD/bin" go install -trimpath ./cmd/stratum ./scripts/gate-summary
GOTOOLCHAIN=local GOTELEMETRY=off GOBIN="$PWD/bin" go install -tags=stratum_confined -trimpath ./cmd/stratum-gate
bin/stratum --version
bin/stratum-gate --version
```

Keep a copy of any installed prior `stratum` executable before replacing it. To roll back, restore the verified prior executable and remove the added Gate and summary binaries if unused. Configuration files, policies and reports are independent local files. See [Gate adoption](gate-adoption.md) and the [candidate report](gate-phase-2.md).

### Prepared v0.3.0 archive rehearsal

Local stable-version rehearsal archives are stamped with the real dirty revision and are not public downloads. The latest verified public download instructions remain v0.2.0. The trusted candidate smoke script verifies exact archive inventory, root, normalized header metadata, size bounds and checksums before extraction; `scripts/release-inventory.txt` is the independent trusted list. The three executable locations at archive root are `stratum`, `stratum-gate` and `gate-summary`. The `site/` directory contains the local recorded demonstration and does not need a runtime service or external resources.

The SHA256SUMS file must come from an authenticated trusted publisher or a previously qualified digest. Archive structure and matching checksums alone cannot authenticate a publisher. For a local rehearsal use `scripts/smoke-release.sh VERSION COMMIT DIRECTORY` from trusted source with the pinned Go version. Preserve the v0.2.0 executable before upgrading and explicitly remove optional Gate binaries during rollback.
