# Releasing Pica

A release is a `v<version>` tag on `main`. Pushing it runs
[`.github/workflows/release.yml`](../.github/workflows/release.yml), which builds, signs and
publishes the GitHub release; nothing is built or uploaded by hand.

## Cut a release

1. In a PR, set `version` in `nsgo.yaml` to the new version, move any `## [Unreleased]` notes into a
   new `## [<version>] - YYYY-MM-DD` section in [`CHANGELOG.md`](../CHANGELOG.md), and merge it.
   (Tests verify that `CHANGELOG.md` has a non-empty entry matching `nsgo.yaml`'s version, and
   merging to `main` automatically rebuilds and deploys `/changelog` and `/changelog/v<version>` on
   `pica.flintwright.com`.)
2. Tag the merged commit and push the tag:

   ```sh
   git fetch origin && git tag v0.2.0 origin/main && git push origin v0.2.0
   ```

3. The workflow checks that the tag matches `nsgo.yaml`'s version, extracts that version's section
   from `CHANGELOG.md` (`go run ./cmd/changelog extract`), vets and tests every package, builds with
   `-release-notes` (embedding the notes into all three platform appcasts for Sparkle, WinSparkle,
   and Linux update prompts), has Apple notarize the Mac's disk image, and publishes the GitHub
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
| `appcast-macos_arm64.xml`, `appcast-windows_x64.xml`, `appcast-linux_x64.xml` | The update feeds installed copies read, each item signed with the update key |
| `*.sha256` | Each file's checksum, which the install scripts check |

NSGo makes all of them with `go tool nsgo build`; the pinned NSGo's `docs/public/en/building.md`
(`go list -m -f '{{.Dir}}' github.com/nsgo-dev/nsgo`) has the details.

## Secrets

The workflow's signing secrets live in the repository's `release` environment (Settings →
Environments), whose deployment rule admits only `v*` tags, so neither branches nor pull requests can
read them. Each one's original is in 1Password.

| Secret | What |
| --- | --- |
| `MACOS_CERTIFICATE` | The `Developer ID Application: Flintwright LLC (8M74L9JS4B)` certificate and its private key, a `.p12` encoded with `base64` |
| `MACOS_CERTIFICATE_PASSWORD` | The `.p12`'s password |
| `NOTARY_KEY` | An App Store Connect Team API key's `.p8`, as text, which `notarytool` notarizes with |
| `NOTARY_KEY_ID`, `NOTARY_ISSUER` | That key's ID and its issuer's ID |
| `NSGO_UPDATES_KEY` | The secret half of `updates.key` in `nsgo.yaml` (`go tool nsgo keygen`), which signs the installers and appcasts |

A tag run without them fails before building. Pull requests that change the workflow run it without
them: the Mac's app is signed ad hoc, nothing is notarized or published, and the files are kept as the
run's `releases` artifact for a week.

## Updates

Installed copies read the latest release's appcast (`releases/latest/download/appcast-<target>.xml`)
and install only what `NSGO_UPDATES_KEY` signed, so every release must carry its appcasts; drafts
and prereleases never reach installed copies. Keep the secret key safe: installed copies accept
updates signed with it, so losing it strands them on their version.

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
(and fails the build if any of `macos_arm64`, `windows_x64`, or `linux_x64` is missing it).

Only cut a new `raw-ffi-v<version>` release when `native/pica-raw-ffi` changes:

1. Push a `raw-ffi-v<version>` tag (`git tag raw-ffi-v0.2.0 origin/main && git push origin raw-ffi-v0.2.0`).
2. [`.github/workflows/raw-ffi.yml`](../.github/workflows/raw-ffi.yml) builds all three targets and
   publishes a GitHub release with `--latest=false` (leaving Pica's `Latest` app release untouched)
   along with a generated `nsgo-natives.yaml`.
3. Update [`internal/rawengine/nsgo-natives.yaml`](../internal/rawengine/nsgo-natives.yaml) in a PR
   before cutting the next `v<version>` app release. See
   [`native/pica-raw-ffi/README.md`](../native/pica-raw-ffi/README.md) for local Rust builds and
   `PICA_RAW_LIB` overrides.
