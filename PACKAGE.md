# formulaforge Package Manual (`ghcr.io/faiyazenayet/formulaforge`)

Run formulaforge from the published container image or download a prebuilt cross-platform binary from the [`v1.5.0` release](https://github.com/FaiyazEnayet/formulaforge/releases/tag/v1.5.0).

## Quick start

### Option A: Container image (`ghcr.io`)

```sh
docker pull ghcr.io/faiyazenayet/formulaforge:latest
docker run --rm ghcr.io/faiyazenayet/formulaforge:latest --help
```

If authenticating to GitHub Container Registry, use a personal access token with `read:packages`:

```sh
echo "$GITHUB_TOKEN" | docker login ghcr.io -u <username> --password-stdin
```

Expected output: the CLI prints available commands and options and exits cleanly.

### Option B: Prebuilt release binaries (`v1.5.0`)

Download the archive for your platform from [`v1.5.0`](https://github.com/FaiyazEnayet/formulaforge/releases/tag/v1.5.0) and verify against [`SHA256SUMS.txt`](https://github.com/FaiyazEnayet/formulaforge/releases/download/v1.5.0/SHA256SUMS.txt):

| Platform | Asset |
| :--- | :--- |
| Linux (amd64) | [`formulaforge_1.5.0_linux_amd64.tar.gz`](https://github.com/FaiyazEnayet/formulaforge/releases/download/v1.5.0/formulaforge_1.5.0_linux_amd64.tar.gz) |
| Linux (arm64) | [`formulaforge_1.5.0_linux_arm64.tar.gz`](https://github.com/FaiyazEnayet/formulaforge/releases/download/v1.5.0/formulaforge_1.5.0_linux_arm64.tar.gz) |
| macOS (amd64) | [`formulaforge_1.5.0_darwin_amd64.tar.gz`](https://github.com/FaiyazEnayet/formulaforge/releases/download/v1.5.0/formulaforge_1.5.0_darwin_amd64.tar.gz) |
| macOS (arm64) | [`formulaforge_1.5.0_darwin_arm64.tar.gz`](https://github.com/FaiyazEnayet/formulaforge/releases/download/v1.5.0/formulaforge_1.5.0_darwin_arm64.tar.gz) |
| Windows (amd64) | [`formulaforge_1.5.0_windows_amd64.zip`](https://github.com/FaiyazEnayet/formulaforge/releases/download/v1.5.0/formulaforge_1.5.0_windows_amd64.zip) |
| Checksums | [`SHA256SUMS.txt`](https://github.com/FaiyazEnayet/formulaforge/releases/download/v1.5.0/SHA256SUMS.txt) |

```sh
tar -xzf formulaforge_1.5.0_linux_amd64.tar.gz
./formulaforge --help
```

## What it includes

- **Dimensional analysis**: Checks declared unit signatures across formula sheets.
- **Incremental recompute**: Recomputes affected derivation nodes after edits, learned items, or forgotten items via `recompute`.
- **Bring-your-own sheet and prior knowledge**: Supports custom sheet files and `--prior` inputs across CLI commands.
- **Study policies and search**: Objective-specific study policies (`FF-09`) and relevance-measured search (`FF-11`).
- **Safe exports and strict validation**: Escaped math HTML exports, ordered cycle error reporting, and strict YAML and budget checks.

## Build from source

```sh
go test ./...
go build ./cmd/formulaforge
```
