# pica-raw-ffi

Thin C-ABI shared library wrapping [`rawmakase-core`](https://github.com/pch/rawmakase) for Pica's progressive RAW rendering via `purego` and NSGo's `nsgo-natives.yaml` (no cgo).

## Local build

```sh
# macOS (Apple Silicon, Metal GPU)
cargo build --release --features gpu-metal

# Windows (x64, DirectX 12 GPU)
cargo build --release --features gpu-dx12

# Linux (x64, Vulkan GPU)
cargo build --release --features gpu-vulkan
```

During local development, `internal/rawengine` automatically finds `native/pica-raw-ffi/target/release/libpica_raw.dylib` (or the path in `PICA_RAW_LIB`).

## Publishing prebuilt binaries

Push a `raw-ffi-v<version>` tag or trigger `.github/workflows/raw-ffi.yml` manually to build macOS arm64, Windows x64, and Linux x64 binaries, compute their SHA-256 digests, and publish a GitHub Release that `internal/rawengine/nsgo-natives.yaml` can reference.
