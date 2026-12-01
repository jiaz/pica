# pica-raw-ffi

Thin C-ABI shared library wrapping [`rawmakase-core`](https://github.com/pch/rawmakase) for Pica's progressive GPU-accelerated RAW rendering via `purego` and NSGo's [`internal/rawengine/nsgo-natives.yaml`](../../internal/rawengine/nsgo-natives.yaml) (no cgo).

## Default consumption (no Rust required)

Ordinary Pica builds do **not** require Rust. [`internal/rawengine/nsgo-natives.yaml`](../../internal/rawengine/nsgo-natives.yaml) pins prebuilt `libpica_raw` binaries from GitHub Releases (`raw-ffi-v*`) for `macos_arm64`, `windows_x64`, and `linux_x64`. On every `go tool nsgo dev`, `go tool nsgo build`, and `go tool nsgo test -target ...`, NSGo automatically:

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

To run Pica or the native smoke test against your local build:

```sh
# Run Pica in dev mode with your locally compiled library
PICA_RAW_LIB="$PWD/native/pica-raw-ffi/target/release/libpica_raw.dylib" go tool nsgo dev .

# Smoke-test rendering a real RAW file
PICA_RAW_LIB="$PWD/native/pica-raw-ffi/target/release/libpica_raw.dylib" \
  PICA_RAW_TEST_FILE=/path/to/photo.arw \
  go tool nsgo test -run TestNativeEngineOptionalSmoke -- -v
```

## Publishing a new prebuilt release

Whenever `native/pica-raw-ffi` changes (if the C ABI changes, bump both `pica_raw_abi_version` in `src/lib.rs` and `expectedABIVersion` in `internal/rawengine/native.go`):

1. Merge the Rust changes to `main` (or push a commit on your branch if testing before merge).
2. Tag and push a `raw-ffi-v<version>` tag:

   ```sh
   git fetch origin && git tag raw-ffi-v0.2.0 origin/main && git push origin raw-ffi-v0.2.0
   ```

3. [`.github/workflows/raw-ffi.yml`](../../.github/workflows/raw-ffi.yml) builds `macos_arm64` (Metal), `windows_x64` (DX12), and `linux_x64` (Vulkan), computes SHA-256 digests, and publishes a GitHub Release with `--latest=false` (so it never overrides Pica's `Latest` app release), attaching the binaries and a generated `nsgo-natives.yaml`.
4. Copy the published `nsgo-natives.yaml` into [`internal/rawengine/nsgo-natives.yaml`](../../internal/rawengine/nsgo-natives.yaml) in a PR and verify:

   ```sh
   go tool nsgo check -target macos_arm64,windows_x64,linux_x64
   go tool nsgo test
   go tool nsgo test -target macos -run TestRawLibraryBundledOnMac
   go tool nsgo build -target macos_arm64,windows_x64,linux_x64 -skip-installers=macos,windows,linux
   ```
