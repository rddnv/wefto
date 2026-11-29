# Distribution and release guide

Wefto ships as a single static Go executable (`wefto` on macOS and Linux, `wefto.exe` on Windows) with no runtime daemon, database, or cloud account requirement.

## Toolchain and dependency provenance

- **Module path**: `github.com/rddnv/wefto`
- **Toolchain**: Go `1.24.3` or newer (`GOTOOLCHAIN=local`, `CGO_ENABLED=0`, `-trimpath -buildvcs=false`).
- **Build & verify commands**:
  - `wefto release build --version v0.1.0 --out dist/`
  - `wefto release verify --dir dist/`
- **Direct module dependencies** (pinned in [go.mod](../go.mod) and [go.sum](../go.sum)):
  - `go.yaml.in/yaml/v3` (strict plain YAML decoding)
  - `golang.org/x/sys` (native OS file/lock/handle primitives)

## Target matrix

| OS | Architectures | Archive format | Binary name | Native CI qualification |
|---|---|---|---|---|
| macOS (`darwin`) | `amd64`, `arm64` | `.tar.gz` | `wefto` | Native `darwin/arm64` (`macos-15`); `darwin/amd64` cross-compiled + smoke-tested via Rosetta |
| Linux (`linux`) | `amd64`, `arm64` | `.tar.gz` | `wefto` | Native `linux/amd64` (`ubuntu-24.04`); `linux/arm64` cross-compiled only (no native runner configured) |
| Windows (`windows`) | `amd64`, `arm64` | `.zip` | `wefto.exe` | Native `windows/amd64` (`windows-2025`) and `windows/arm64` (`windows-11-arm`) NTFS |

Each release directory contains the target archives, `SHA256SUMS.txt`, and `release-manifest.json` (`schema_version`, `version`, `go_version`, `license_status`, `publish_authorized`, and per-target archive digest and size).

## Install, verify, upgrade, and uninstall

Use a separate output directory for each release. Verification requires a nonempty manifest, one matching checksum per target, and exactly the listed ZIP or tar.gz archives. A single explicitly selected target is a valid release set.

### Verify checksums before installing

```sh
shasum -a 256 -c SHA256SUMS.txt   # macOS / Linux
```

```powershell
Get-FileHash wefto_VERSION_windows_amd64.zip -Algorithm SHA256
```

### Install

- **macOS / Linux**: extract `wefto` from the `.tar.gz` archive to a directory on your `PATH` (for example `~/.local/bin/wefto`) and run `wefto --version`.
- **Windows**: extract `wefto.exe` from the `.zip` archive to a directory on your `PATH` and run `wefto.exe --version`.

### Upgrade

1. Verify the new archive checksum and replace the `wefto` executable.
2. In each project workspace, preview changes with `wefto update` and apply with `wefto update --apply` (which validates ownership and migrates supported older workspace schemas safely).

### Uninstall

Remove the `wefto` binary from your `PATH`. Project `.wefto/` metadata and documentation remain intact as plain Markdown, JSON, and YAML files unless you explicitly delete them.

## Release governance

Licensing and publication status per [ADR-006](decisions.md#adr-006):

1. **License (ADR-006)**: **Accepted (Apache 2.0)** — [LICENSE](../LICENSE) is included at the repository root.
2. **Native target qualification**: run the uncached Go suite (including `internal/release`) natively on macOS, Linux, and Windows via [Storage acceptance](../.github/workflows/storage.yml) before claiming support for each published target.
3. **Publication authorization**: tag, push release tags, and upload release archives only after explicit owner approval. See [v0.1.0 release notes](release-notes-v0.1.0.md).
