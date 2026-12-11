# pica-raw-ffi

Thin C-ABI shared library wrapping [`rawmakase-core`](https://github.com/pch/rawmakase) for Pica's progressive GPU-accelerated RAW rendering via `purego` and NSGo's [`internal/rawengine/nsgo-natives.yaml`](../../internal/rawengine/nsgo-natives.yaml) (no cgo).

It also reads what a photo's file says without developing it ([`src/file_facts.rs`](src/file_facts.rs)): a photo's camera EXIF (`pica_raw_photo_exif`, any format RAWmakase reads EXIF from, with a RAW header's lens and ISO where the EXIF lacks them) and a RAW's embedded previews (`pica_raw_embedded_preview`, read in pieces without the sensor data). Both read only the parts of the file they need.

## Default consumption (no Rust required)

Ordinary Pica builds do **not** require Rust. [`internal/rawengine/nsgo-natives.yaml`](../../internal/rawengine/nsgo-natives.yaml) pins prebuilt `libpica_raw` binaries from GitHub Releases (`raw-ffi-*`) for `macos_arm64`, `windows_x64`, and `linux_x64`. On every `go tool nsgo dev`, `go tool nsgo build`, and `go tool nsgo test -target ...`, NSGo automatically:

1. Downloads and caches the library under the OS user-cache directory (`nsgo/natives`).
2. Verifies its SHA-256 checksum, OS/architecture, and license files (`internal/rawengine/licenses/`).
3. Bundles and signs it (`Pica.app/Contents/Frameworks/libpica_raw.dylib` on macOS, or beside the executable on Windows and Linux).

If a library cannot be fetched, fails checksum verification, or is omitted from `nsgo-natives.yaml`, builds and tests fail fast:

- NSGo fails `nsgo dev` / `nsgo build` / `nsgo test -target ...` on missing or mismatched native libraries.
- `TestNativesManifestDeclaresReleaseTargets` (`internal/rawengine/rawengine_test.go`) fails headless tests and CI if any of `macos_arm64`, `windows_x64`, or `linux_x64` drops its `libpica_raw` declaration.
- `TestRawLibraryBundledOnMac` (`target_test.go`) fails macOS target tests if `Contents/Frameworks/libpica_raw.dylib` is not bundled or fails to load with a matching ABI.
- `.github/workflows/release.yml` fails the release if any of the three target build directories is missing its `libpica_raw` binary.

## Building locally from Rust source

Only needed when modifying `native/pica-raw-ffi` or upgrading `rawmakase-core`. Install the stable Rust toolchain (`rustup` / `cargo`), then build from this directory:

```sh
cd native/pica-raw-ffi

# macOS (Apple Silicon, Metal GPU) -> target/release/libpica_raw.dylib
cargo build --release --features gpu-metal

# Windows (x64, DirectX 12 GPU) -> target/release/pica_raw.dll
cargo build --release --features gpu-dx12

# Linux (x64, Vulkan GPU) -> target/release/libpica_raw.so
cargo build --release --features gpu-vulkan
```

On macOS, if you are copying the library into an `.app` bundle manually, also fix its install name and ad-hoc sign it (CI does this automatically):

```sh
install_name_tool -id "@rpath/libpica_raw.dylib" target/release/libpica_raw.dylib
codesign --force --sign - target/release/libpica_raw.dylib
```

### Testing a local build

`internal/rawengine` resolves the shared library in this order:

1. `PICA_RAW_LIB` environment variable (explicit override — use this to test a local Rust build ahead of the bundled `nsgo-natives.yaml` binary).
2. Bundled path (`Contents/Frameworks/libpica_raw.dylib` on macOS; beside the executable on Windows/Linux).
3. Local Cargo release output (`native/pica-raw-ffi/target/release/<lib>`).

Headless tests (`go tool nsgo test`) have no bundle. A package whose tests read photos through the library starts them with [`rawenginetest.Main`](../../internal/rawengine/rawenginetest/rawenginetest.go): unless `PICA_RAW_LIB` is set, it takes the `macos_arm64` library `nsgo-natives.yaml` names, as the app bundles it, rather than a Cargo build, which may be stale. That is a file CI staged beside the manifest, or the release download, fetched once into the user-cache directory (`pica/raw-ffi`) and checked against its SHA-256. Tests that need the library (`rawenginetest.Require`) skip without it, and fail on CI.

To run Pica or the native smoke test against your local build:

```sh
# Run Pica in dev mode with your locally compiled library
PICA_RAW_LIB="$PWD/native/pica-raw-ffi/target/release/libpica_raw.dylib" go tool nsgo dev .

# Read the EXIF and embedded previews of a folder of real RAW files
PICA_RAW_LIB="$PWD/native/pica-raw-ffi/target/release/libpica_raw.dylib" \
  PICA_RAW_TEST_DIR=/path/to/raws \
  go tool nsgo test ./internal/rawengine -run TestFactsOfRealRAWs -- -v

# Smoke-test rendering a real RAW file
PICA_RAW_LIB="$PWD/native/pica-raw-ffi/target/release/libpica_raw.dylib" \
  PICA_RAW_TEST_FILE=/path/to/photo.arw \
  go tool nsgo test -run TestNativeEngineOptionalSmoke -- -v
```

## Automatic CI builds & publishing

Whenever `native/pica-raw-ffi` build inputs change (anything except `*.md`), CI detects the content-hash mismatch against [`internal/rawengine/nsgo-natives.yaml`](../../internal/rawengine/nsgo-natives.yaml) via [`scripts/raw-ffi.sh`](../../scripts/raw-ffi.sh) and handles the build automatically (if the C ABI changes, update `ABI_VERSION` in `src/lib.rs` and `minABIVersion`/`maxABIVersion` in `internal/rawengine/native.go` in the same PR):

1. **On pull requests**: [`.github/workflows/ci.yml`](../../.github/workflows/ci.yml) invokes [`.github/workflows/raw-ffi-build.yml`](../../.github/workflows/raw-ffi-build.yml) to compile `macos_arm64` (Metal), `windows_x64` (DX12), and `linux_x64` (Vulkan) with Cargo caching, runs Rust unit tests on macOS, stages the freshly built `libpica_raw.dylib` locally, and runs `go tool nsgo check`, headless tests, and macOS target tests against it. PRs that do not change `native/pica-raw-ffi` skip the Rust build completely.
2. **On merge to `main`**: once all builds and tests pass, CI publishes an immutable GitHub Release `raw-ffi-<source-hash>` with `--latest=false` (never overriding Pica's `Latest` app release), commits the updated [`internal/rawengine/nsgo-natives.yaml`](../../internal/rawengine/nsgo-natives.yaml) (with `# source-hash: <source-hash>`) to `main`, and dispatches [`.github/workflows/preview.yml`](../../.github/workflows/preview.yml) so Pica Preview builds with the new library.
3. **On `v*` app releases**: [`.github/workflows/release.yml`](../../.github/workflows/release.yml) runs `./scripts/raw-ffi.sh check-sync` so a release cannot accidentally ship a stale `libpica_raw`.

Manual builds remain supported via `workflow_dispatch` on [`.github/workflows/raw-ffi.yml`](../../.github/workflows/raw-ffi.yml) (with optional `tag` and `publish` inputs) or by pushing an explicit `raw-ffi-v<version>` tag.
