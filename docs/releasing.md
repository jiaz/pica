# Releasing Pica

A release is a `v<version>` tag on `main`. Pushing it runs
[`.github/workflows/release.yml`](../.github/workflows/release.yml), which builds, signs and
publishes the GitHub release; nothing is built or uploaded by hand.

## Cut a release

1. In a PR, set `version` in `nsgo.yaml` to the new version and merge it.
2. Tag the merged commit and push the tag:

   ```sh
   git fetch origin && git tag v0.2.0 origin/main && git push origin v0.2.0
   ```

3. The workflow checks that the tag matches `nsgo.yaml`'s version, vets and tests every package,
   builds, has Apple notarize the Mac's disk image, and publishes the release with notes generated
   from the merged PRs. It takes about 10 minutes; follow it with `gh run watch`.

A failed run publishes nothing. Fix the cause on `main`, delete the tag (`git push origin :v0.2.0`
and `git tag -d v0.2.0`) and tag again.

## What a release holds

| File | What |
| --- | --- |
| `pica-<version>-macos-arm64.dmg` | The Mac app for Apple silicon, signed with Flintwright LLC's Developer ID, notarized and stapled, so it opens without Gatekeeper's warning |
| `pica-<version>-windows-x64-setup.exe` | The Windows installer: an untested preview, not code-signed, so SmartScreen asks before it runs |
| `install.sh`, `install.ps1` | One-line installs from the latest release (`curl … \| sh` on macOS, `irm … \| iex` on Windows) |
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

A tag run without them fails before building. Pull requests that change the workflow run it without
them: the Mac's app is signed ad hoc, nothing is notarized or published, and the files are kept as the
run's `releases` artifact for a week.

## Build a release by hand

On a Mac with the Developer ID in its keychain and the notary key on disk:

```sh
NSGO_NOTARY_KEY=<path to .p8> NSGO_NOTARY_KEY_ID=<key ID> NSGO_NOTARY_ISSUER=<issuer ID> \
  go tool nsgo build -target macos_arm64,windows_x64 \
  -sign "Developer ID Application: Flintwright LLC (8M74L9JS4B)"
```

The files land in `dist/releases`; `gh release create v<version> dist/releases/*.*` publishes them.
