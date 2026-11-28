# Pica

[![CI](https://github.com/jiaz/pica/actions/workflows/ci.yml/badge.svg)](https://github.com/jiaz/pica/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

Pica is a small, fast native photo viewer written in Go with [NSGo](https://github.com/nsgo-dev/nsgo). Double-click a photo and it appears on screen at once; arrow keys move through the folder, and nothing else gets in the way. It shows pictures and never edits them.

> **Platform status:** Pica v1 is built and tested for **macOS**. Windows and Linux targets are kept compiling in CI, but are not yet tested or feature-complete.

## Features

- **Instant viewing & lookahead decoding** — Opens directly from Finder, Dock, drag-and-drop, or `open -a Pica photo.jpg`. Neighbors on each side decode ahead so stepping through a folder shows no blank frame, with near-zero idle CPU.
- **Native decoding & color management** — Uses macOS ImageIO for hardware-accelerated decoding, EXIF orientation, and embedded ICC color profiles (Display P3, Adobe RGB, ProPhoto/ROMM RGB).
- **Camera RAW previews** — Opens RAW files (`CR2`, `CR3`, `NEF`, `ARW`, `RAF`, `ORF`, `RW2`, `DNG`, and more) instantly using their embedded camera JPEG previews or ImageIO.
- **Sharp zoom & pan** — Fit-to-window (`0`), actual size 100% (`1`), double-click toggle, trackpad pinch, `⌘`+scroll, and re-decoding at the displayed resolution so zoomed-in pixels stay sharp.
- **Folder browsing, filmstrip & grid** — Collapsible left **Folders** sidebar (`B`) with Places, parent, siblings, and subfolders; bottom thumbnail **Filmstrip** (`T`); and lazy-loaded **All Photos** grid (`G`).
- **Floating HUD & Settings** — Auto-hiding Liquid Glass floating navigation and photo action pills (can be pinned visible), right-click context menu, and a dedicated **Settings** window (`⌘,`) for startup folder and interface defaults.
- **Photo info panel** — Slide-over inspector (`I`) showing file details, pixel dimensions, color profile, camera/lens EXIF, capture date with time zone, and GPS coordinates.
- **Non-destructive actions** — Rotate view (`[` / `]`), full screen (`F`), Copy image + file (`⌘C`), Show in Finder, and Move to Trash (`⌘⌫`).

## Supported Formats (macOS)

| Format | Support |
| --- | --- |
| JPEG, PNG, GIF, WebP | Yes |
| Animated GIF, Animated WebP, APNG | Plays |
| HEIC / HEIF, AVIF | Yes |
| TIFF, BMP, JPEG 2000, PSD | Yes |
| Camera RAW (`DNG`, `CR2`, `CR3`, `NEF`, `ARW`, `RAF`, `ORF`, `RW2`, `PEF`, `RWL`, `SRW`, `3FR`, `FFF`, `IIQ`) | Yes (embedded preview / ImageIO) |
| SVG | Yes |

Windows and Linux decode JPEG, PNG, GIF, WebP, and SVG in Go.

## Keyboard Shortcuts

| Action | Shortcut |
| --- | --- |
| Next / Previous photo | `→` / `←` or `Space` / `Shift+Space` |
| First / Last photo | `Home` / `End` |
| Zoom to Fit / Actual Size (100%) | `0` / `1` (or double-click) |
| Zoom In / Out | `+` / `-` (or `⌘+` / `⌘-`, pinch, `⌘`+scroll) |
| Rotate Left / Right (view only) | `[` / `]` |
| Toggle Folders sidebar | `B` or `⌘B` |
| Parent / Sibling folder | `⌘↑` / `⌘⌥←` / `⌘⌥→` |
| Toggle All Photos grid | `G` (`Esc` to return) |
| Toggle Filmstrip | `T` |
| Toggle Info panel | `I` |
| Full Screen | `F` (`Esc` to exit) |
| Copy photo | `⌘C` |
| Move to Trash | `⌘⌫` |
| Settings | `⌘,` |

## Performance

See [docs/requirements.md](docs/requirements.md#performance-targets) for the full performance targets and measured benchmarks on Apple silicon (cold launch, lookahead stepping, jumps, idle CPU, memory footprint, and bundle size).

## Building from Source

### Prerequisites

- **Go 1.27.3** or later
- **macOS** with **Xcode** (required to build and run native macOS bundles)

### Commands

Always run build, check, and test commands through `go tool nsgo` rather than invoking `go build` or `go test` directly so localization catalogs and platform build tags are handled properly:

```sh
# Run with hot reload
go tool nsgo dev .

# Format check
gofmt -l $(git ls-files '*.go')

# Vet all desktop targets (macOS, Windows, Linux)
go tool nsgo check -target macos_arm64,windows_x64,linux_x64

# Run headless test suite
go tool nsgo test

# Run tests in real macOS windows (does not steal desktop focus)
go tool nsgo test -target macos

# Run macOS performance benchmark test (~30 s)
go tool nsgo test -target macos -run TestPerformanceOnMac

# Build dist/Pica.app and installers in dist/releases/
go tool nsgo build
```

## Documentation

- [docs/requirements.md](docs/requirements.md) — Product specification, supported formats, v1 scope, performance targets, and v2 roadmap.
- [AGENTS.md](AGENTS.md) — Codebase layout, NSGo guidelines, and architecture notes.
- [CONTRIBUTING.md](CONTRIBUTING.md) — How to report issues, set up development, and submit pull requests.

## Contributing

Contributions are welcome! Please read [CONTRIBUTING.md](CONTRIBUTING.md) and our [Code of Conduct](CODE_OF_CONDUCT.md) before opening an issue or pull request.

## Security

To report a security vulnerability, please follow the instructions in [SECURITY.md](SECURITY.md).

## License

Pica is released under the [MIT License](LICENSE).
