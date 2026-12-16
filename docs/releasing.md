# Releasing Pica

A release is a `v<version>` tag on `main`. Pushing it runs
[`.github/workflows/release.yml`](../.github/workflows/release.yml), which builds, signs and
publishes the GitHub release; nothing is built or uploaded by hand.

## Cut a release

1. In a PR, set `version` in `nsgo.yaml` to the new version, move any `## [Unreleased]` notes into a
   new `## [<version>] - YYYY-MM-DD` section in [`CHANGELOG.md`](../CHANGELOG.md), and merge it.
   (Tests verify that `CHANGELOG.md` has a non-empty entry matching `nsgo.yaml`'s version, and
   merging to `main` automatically rebuilds and deploys `/releases` and `/releases/v<version>` on
   `pica.flintwright.com`.)
2. Tag the merged commit and push the tag:

   ```sh
   git fetch origin && git tag v0.2.0 origin/main && git push origin v0.2.0
   ```

3. The workflow checks that the tag matches `nsgo.yaml`'s version, extracts that version's section
   from `CHANGELOG.md` (`go run ./cmd/changelog extract`), vets and tests every package, builds with
   `-release-notes` (embedding the notes into the update manifest and the appcasts that installed
   copies show before updating), has Apple notarize the Mac's disk image, and publishes the GitHub
   release with the curated release notes and install instructions. It takes about 7–10 minutes;
   follow it with `gh run watch`.

A failed run publishes nothing. Fix the cause on `main`, delete the tag (`git push origin :v0.2.0`
and `git tag -d v0.2.0`) and tag again.

## What a release holds

| File | What |
| --- | --- |
| `pica-<version>-macos-arm64.dmg` | The Mac app for Apple silicon, signed with Flintwright LLC's Developer ID, notarized and stapled, so it opens without Gatekeeper's warning |
| `pica-<version>-windows-x64-setup.exe` | The Windows installer: an untested preview (features and performance not fully tested), not code-signed, so SmartScreen asks before it runs |
| `pica-<version>-linux-x64.deb`, `pica-<version>-linux-x64.pkg.tar.gz`, `pica-<version>-linux-x64.AppImage` | Linux x64 packages (Debian/Ubuntu, Arch, and AppImage with `.zsync`): an untested preview (features and performance not fully tested) |
| `install.sh`, `install.ps1` | One-line installs from the latest release (`curl … \| sh` on macOS and Linux Debian/Ubuntu/Arch, `irm … \| iex` on Windows) |
| `nsgo-update.yaml` | The signed update manifest NSGo's updater reads on every target: each package's URL, size and checksum, and the release notes (long notes go in an `nsgo-update-notes-<version>.md` beside it) |
| `appcast-macos_arm64.xml`, `appcast-windows_x64.xml`, `appcast-linux_x64.xml` | The update feeds copies built with NSGo 0.6 read (Sparkle, WinSparkle), each item signed with the update key, written while `updates.legacy_appcasts` is on (NSGo's default) |
| `*.sha256` | Each file's checksum, which the install scripts check |

NSGo makes all of them with `go tool nsgo build`; the pinned NSGo's `docs/public/en/building.md`
(`go list -m -f '{{.Dir}}' github.com/nsgo-dev/nsgo`) has the details.

## Secrets

The workflow's signing secrets live in the repository's `release` environment (Settings →
Environments), whose deployment rule admits only `v*` tags and the `main` branch, so pull requests
and feature branches cannot read them. Each one's original is in 1Password.

| Secret | What |
| --- | --- |
| `MACOS_CERTIFICATE` | The `Developer ID Application: Flintwright LLC (8M74L9JS4B)` certificate and its private key, a `.p12` encoded with `base64` |
| `MACOS_CERTIFICATE_PASSWORD` | The `.p12`'s password |
| `NOTARY_KEY` | An App Store Connect Team API key's `.p8`, as text, which `notarytool` notarizes with |
| `NOTARY_KEY_ID`, `NOTARY_ISSUER` | That key's ID and its issuer's ID |
| `NSGO_UPDATES_KEY` | The secret half of `updates.key` in `nsgo.yaml` (`go tool nsgo keygen`), which signs the installers, the update manifest and the appcasts |

A tag run without them fails before building. Pull requests that change the workflow run it without
them: the Mac's app is signed ad hoc, nothing is notarized or published, and the files are kept as the
run's `releases` artifact for a week.

## Updates

Installed copies read the latest release's update manifest (`releases/latest/download/nsgo-update.yaml`;
copies built with NSGo 0.6 read `appcast-<target>.xml` through Sparkle and WinSparkle) and install
only what `NSGO_UPDATES_KEY` signed, so every release must carry its manifest and appcasts; drafts
and prereleases never reach installed copies. Keep the secret key safe: installed copies accept
updates signed with it, so losing it strands them on their version.

## Preview releases (rolling builds from `main`)

Every PR merged to `main` (excluding docs/site-only changes) automatically runs
[`.github/workflows/preview.yml`](../.github/workflows/preview.yml) (also triggerable via
`workflow_dispatch`) to build, sign, notarize, and publish **Pica Preview** for macOS (Apple
silicon) and Windows (x64) under the rolling GitHub prerelease tag `preview`
(`--prerelease --latest=false`, so stable `releases/latest` is never affected). The macOS runner
builds both; the Windows setup is an untested preview (features and performance not fully
tested), not code-signed, so SmartScreen asks before it runs.

- **Side-by-side app identity**: `Pica Preview.app` and, on Windows, `Pica Preview.exe` installed
  for the user (`com.flintwright.pica.preview`), using the
  mint-background preview icon ([`assets/AppIcon-preview.icns`](../assets/AppIcon-preview.icns) and
  [`assets/Icon-preview.png`](../assets/Icon-preview.png)). Preferences, update state, and window
  geometry (`window.json`) stay isolated from stable `Pica.app`.
- **Versioning**: `-version <base>-preview.<commitCount>` and `-build-number <commitCount>`
  (`git rev-list --count HEAD`), giving the updater a strictly monotonic `CFBundleVersion` on every
  merge.
- **Automatic background updates**: builds inject
  `updates.feed: https://github.com/jiaz/pica/releases/download/preview/` and
  `updates.automatic_downloads: true` into `nsgo.yaml` at build time via `cmd/previewrelease`, so
  installed copies silently download new builds (NSGo's updater reads `nsgo-update.yaml`; copies
  built with NSGo 0.6 read `appcast-macos_arm64.xml` through Sparkle and `appcast-windows_x64.xml`
  through WinSparkle) and update on restart (or immediately via
  **Pica Preview → Check for Updates…**). Each build's versioned DMG and Windows setup stay on the
  release for a day after a newer one replaces them, so a copy that read the previous manifest or
  appcast can still download what it lists.
- **One-line install**:
  `curl -fsSL https://github.com/jiaz/pica/releases/download/preview/install.sh | sh` on macOS,
  `irm https://github.com/jiaz/pica/releases/download/preview/install.ps1 | iex` in PowerShell on
  Windows (`cmd/previewrelease patch-install` points both at the `preview` tag).
- **Direct downloads**:
  `https://github.com/jiaz/pica/releases/download/preview/pica-preview-macos-arm64.dmg` and
  `https://github.com/jiaz/pica/releases/download/preview/pica-preview-windows-x64-setup.exe`
- **Signing secrets**: reuses the repository's `release` environment (whose deployment rule admits
  `v*` tags and `main`, keeping secrets inaccessible to pull requests).

## Build a release by hand

On a Mac with the Developer ID in its keychain, the notary key on disk and the update key:

```sh
NSGO_UPDATES_KEY=<secret key> NSGO_NOTARY_KEY=<path to .p8> NSGO_NOTARY_KEY_ID=<key ID> \
  NSGO_NOTARY_ISSUER=<issuer ID> \
  go tool nsgo build -target macos_arm64,windows_x64,linux_x64 \
  -sign "Developer ID Application: Flintwright LLC (8M74L9JS4B)"
```

The files land in `dist/releases`; `gh release create v<version> dist/releases/*.*` publishes them.

## Updating the RAW FFI library

Every app release automatically downloads, verifies, signs, and bundles the prebuilt `libpica_raw`
shared libraries pinned in [`internal/rawengine/nsgo-natives.yaml`](../internal/rawengine/nsgo-natives.yaml)
(and fails the build if any of `macos_arm64`, `windows_x64`, or `linux_x64` is missing it, or if
`nsgo-natives.yaml`'s `# source-hash:` is out of sync with `native/pica-raw-ffi`).

Building and publishing `libpica_raw` is automatic in CI ([`.github/workflows/ci.yml`](../.github/workflows/ci.yml)
calling [`.github/workflows/raw-ffi-build.yml`](../.github/workflows/raw-ffi-build.yml) via
[`scripts/raw-ffi.sh`](../scripts/raw-ffi.sh)):

1. **Pull requests** that change `native/pica-raw-ffi` (detected via its content hash against
   `nsgo-natives.yaml`) automatically compile all three targets (`macos_arm64`, `windows_x64`,
   `linux_x64`) with Cargo caching, run Rust unit tests on macOS, and run `go tool nsgo test` and
   macOS target tests against the freshly built `libpica_raw.dylib`. PRs that do not touch
   `native/pica-raw-ffi` skip the Rust build completely.
2. **Merging to `main`** automatically publishes an immutable GitHub Release
   `raw-ffi-<source-hash>` (`--latest=false`, leaving Pica's `Latest` app release untouched),
   commits the updated [`internal/rawengine/nsgo-natives.yaml`](../internal/rawengine/nsgo-natives.yaml)
   to `main`, and dispatches [`.github/workflows/preview.yml`](../.github/workflows/preview.yml) so
   Pica Preview ships with the new FFI library.
3. **Manual rebuilds** remain available via `workflow_dispatch` on
   [`.github/workflows/raw-ffi.yml`](../.github/workflows/raw-ffi.yml) or an explicit `raw-ffi-v*`
   tag. See [`native/pica-raw-ffi/README.md`](../native/pica-raw-ffi/README.md) for local Rust
   builds and `PICA_RAW_LIB` overrides.
