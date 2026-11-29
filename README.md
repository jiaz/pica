<div align="center">
  <a href="https://pica.flintwright.com">
    <img src="assets/Icon.png" alt="Pica app icon" width="96" height="96" />
  </a>

  <h1>Pica</h1>

  <p>
    <strong>Zoom over your Photos.</strong><br />
    A small, fast, cross-platform native photo viewer built in Go with <a href="https://nsgo.dev">NSGo</a>.
  </p>

  <p>
    <a href="https://github.com/jiaz/pica/releases/latest">
      <img src="https://img.shields.io/github/v/release/jiaz/pica?style=flat&color=1d56c4&label=release" alt="Latest release" />
    </a>
    <img src="https://img.shields.io/badge/platforms-macOS%20%7C%20Windows%20%7C%20Linux-0e1629?style=flat" alt="Cross-platform: macOS, Windows, Linux" />
    <a href="https://github.com/jiaz/pica/actions/workflows/ci.yml">
      <img src="https://github.com/jiaz/pica/actions/workflows/ci.yml/badge.svg" alt="CI" />
    </a>
    <a href="LICENSE">
      <img src="https://img.shields.io/badge/license-MIT-1d56c4?style=flat" alt="License: MIT" />
    </a>
  </p>

  <p>
    <a href="https://pica.flintwright.com"><strong>Website &amp; Quick Start</strong></a>
    &nbsp;&middot;&nbsp;
    <a href="https://github.com/jiaz/pica/releases/latest">Download</a>
    &nbsp;&middot;&nbsp;
    <a href="#features">Features</a>
    &nbsp;&middot;&nbsp;
    <a href="#keyboard-shortcuts">Shortcuts</a>
    &nbsp;&middot;&nbsp;
    <a href="#performance">Benchmarks</a>
  </p>

  <br />

  <img src="docs/screenshots/pica-hero.webp" alt="Pica displaying an alpine lake photograph with floating Liquid Glass controls" width="920" />
</div>

---

## Why Pica?

Modern photo apps want to import your library, sync to the cloud, or spin up a 200 MB browser runtime just to open a single JPEG. **Pica opens your folders directly and gets out of the way.**

Written in Go with [NSGo](https://nsgo.dev), Pica renders with each platform's genuine native UI views and decodes through hardware-accelerated native decoders (Apple ImageIO on macOS) for crisp wide-gamut color management and instant responsiveness — all inside a ~6.4 MB disk image.

<br />

<table>
  <tr>
    <td width="50%" align="center">
      <img src="docs/screenshots/pica-sidebar-info.webp" alt="Folders sidebar and slide-over EXIF inspector" />
      <br />
      <sub><strong>Folders Sidebar &amp; Inspector</strong> — browse sibling folders and inspect EXIF, lens, GPS, and ICC color profiles.</sub>
    </td>
    <td width="50%" align="center">
      <img src="docs/screenshots/pica-grid.webp" alt="All Photos contact-sheet grid view" />
      <br />
      <sub><strong>All Photos Grid</strong> — press <code>G</code> to scan the whole folder with lazy-loaded thumbnails.</sub>
    </td>
  </tr>
  <tr>
    <td colspan="2" align="center">
      <img src="docs/screenshots/pica-filmstrip.webp" alt="Single-photo view with bottom filmstrip and floating HUD" width="760" />
      <br />
      <sub><strong>Filmstrip &amp; Auto-Hiding HUD</strong> — press <code>T</code> for quick thumbnail scrubbing; floating controls fade out while idle.</sub>
    </td>
  </tr>
</table>

---

## Install & Quick Start

> **Platform status:** Built in Go with native views for macOS, Windows, and Linux. **macOS (Apple silicon)** builds are signed, notarized, and thoroughly tested; each release also ships an unsigned **Windows x64** preview installer, and **Linux** builds are continuously vetted in CI.

### macOS (Apple silicon)

**Download the signed & notarized `.dmg`** from the [latest GitHub release](https://github.com/jiaz/pica/releases/latest) and drag **Pica.app** into **Applications**, or install in one line from Terminal:

```sh
curl -fsSL https://github.com/jiaz/pica/releases/latest/download/install.sh | sh
```

Installed copies automatically check for signed updates via Sparkle (`Pica → Check for Updates…`).

### Windows (preview)

Download `pica-*-windows-x64-setup.exe` from the [latest release](https://github.com/jiaz/pica/releases/latest) (not code-signed yet, so Windows SmartScreen prompts before running), or install in PowerShell:

```powershell
irm https://github.com/jiaz/pica/releases/latest/download/install.ps1 | iex
```

### Open photos right away

- **Double-click** any photo in Finder, drag a photo or folder onto Pica, or open from Terminal:
  ```sh
  open -a Pica photo.jpg
  open -a Pica ~/Pictures
  ```
- **Set Pica as your default viewer on macOS:** Right-click a photo in Finder → **Get Info (`⌘I`)** → **Open with: Pica** → **Change All…**

---

## Features

- **Instant viewing & lookahead decoding** — Opens directly from Finder, Dock, drag-and-drop, or CLI. Decodes two neighbors on each side ahead of time so stepping through a folder never flashes a blank frame.
- **Native decoding & wide color** — Uses native decoders (macOS ImageIO) for hardware acceleration, EXIF orientation, and embedded ICC color profiles (Display P3, Adobe RGB, ProPhoto/ROMM RGB).
- **Fast Camera RAW previews** — Opens `CR2`, `CR3`, `NEF`, `ARW`, `RAF`, `ORF`, `RW2`, `DNG`, and more immediately via embedded camera JPEG previews or native decoders.
- **Sharp zoom & pan** — Fit (`0`), actual size 100% (`1`), double-click toggle, trackpad pinch, and `⌘`+scroll up to 1600%, re-decoding at displayed resolution so pixels stay crisp.
- **Folder sidebar, Grid & Filmstrip** — Collapsible **Folders** sidebar (`B`) with Places, parent, siblings, and subfolders; **All Photos** contact grid (`G`); and bottom **Filmstrip** (`T`).
- **Auto-hiding floating HUD & Settings** — Floating navigation and photo action pills that fade away after 2 seconds of stillness (or stay pinned), right-click context menu, and a dedicated **Settings** window (`⌘,`).
- **Slide-over EXIF inspector** — Press `I` for dimensions, file size, ICC color profile, camera, lens, focal length, exposure settings, capture time with time zone, and GPS coordinates.
- **Quick actions** — Rotate view (`[` / `]`), Full Screen (`F`), Copy image + file (`⌘C`), Show in Finder, and Move to Trash (`⌘⌫`).

---

## Performance

Measured on Apple silicon with 24 MP JPEGs (`6016×4000`, `go tool nsgo test -target macos -run TestPerformanceOnMac`). See [docs/requirements.md](docs/requirements.md#performance-targets) for methodology and full benchmarks.

| Metric | Target | Measured |
| :--- | :--- | :--- |
| **Cold launch** (`open -a`, double-click to photo on screen) | ≤ 300 ms | **280 ms** median |
| **Next / previous photo** (lookahead cached) | ≤ 1 frame (16 ms) | **Instant** (decoded ahead) |
| **Uncached jump** (jumping across a folder) | ≤ 150 ms | **51–64 ms** |
| **Idle CPU** | ~0% | **0.02–0.04%** |
| **Memory** (stepping through large folders) | Flat | **106–261 MB** (no growth) |
| **Installer size** (macOS Apple silicon) | ≤ 15 MB | **~6.4 MB** DMG (~13.2 MB app) |

---

## Keyboard Shortcuts

Every action is also reachable from the floating HUD and menus with shortcut tooltips.

| Navigation | Shortcut | View & Panels | Shortcut |
| :--- | :--- | :--- | :--- |
| Next / Previous photo | `→` / `←` or `Space` / `⇧Space` | Zoom to Fit / 100% | `0` / `1` or double-click |
| First / Last photo | `Home` / `End` | Zoom In / Out | `+` / `-`, pinch, `⌘`+scroll |
| Parent folder | `⌘↑` | Rotate view left / right | `[` / `]` |
| Previous / Next sibling folder | `⌘⌥←` / `⌘⌥→` | Folders sidebar | `B` or `⌘B` |
| All Photos grid | `G` (`Esc` to return) | Filmstrip | `T` |
| Full Screen | `F` (`Esc` to exit) | Info panel | `I` |
| Copy photo & file | `⌘C` | Settings | `⌘,` |
| Move to Trash | `⌘⌫` | | |

---

## Supported Formats

| Category | Formats (macOS ImageIO) |
| :--- | :--- |
| **Standard** | JPEG, PNG, GIF, WebP, TIFF, BMP, JPEG 2000, PSD, SVG |
| **Modern & HDR** | HEIC / HEIF, AVIF |
| **Animated** | Animated GIF, Animated WebP, APNG (plays in-place) |
| **Camera RAW** | `DNG`, `CR2`, `CR3`, `NEF`, `ARW`, `RAF`, `ORF`, `RW2`, `PEF`, `RWL`, `SRW`, `3FR`, `FFF`, `IIQ` |

*Windows and Linux decode JPEG, PNG, GIF, WebP, and SVG in Go.*

---

## Building from Source

### Prerequisites

- **Go 1.27.3** or later
- **macOS** with **Xcode** (required to build and run native macOS bundles)

### Commands

Always run build, vet, and test commands through `go tool nsgo` so localization catalogs and platform build tags are handled properly:

```sh
# Run with hot reload
go tool nsgo dev .

# Format check
gofmt -l $(git ls-files '*.go')

# Vet all desktop targets (macOS, Windows, Linux)
go tool nsgo check -target macos_arm64,windows_x64,linux_x64

# Run headless test suite
go tool nsgo test

# Run tests in real macOS windows (does not steal focus)
go tool nsgo test -target macos

# Run macOS performance benchmark suite (~30 s)
go tool nsgo test -target macos -run TestPerformanceOnMac

# Build dist/Pica.app and installers in dist/releases/
go tool nsgo build
```

---

## Acknowledgments

Pica is powered by **[NSGo](https://nsgo.dev)** ([`nsgo-dev/nsgo`](https://github.com/nsgo-dev/nsgo)). Special thanks to **[oneo-me](https://github.com/oneo-me)** and the NSGo contributors for building the cross-platform native Go UI engine that makes Pica possible.

## Documentation & Community

- [pica.flintwright.com](https://pica.flintwright.com) — Overview and Quick Start guide
- [docs/requirements.md](docs/requirements.md) — Product specification, performance targets, and v2 culling roadmap
- [AGENTS.md](AGENTS.md) — Codebase layout, NSGo architecture, and developer notes
- [CONTRIBUTING.md](CONTRIBUTING.md) — Reporting issues, local setup, and pull requests
- [SECURITY.md](SECURITY.md) — Reporting security vulnerabilities

## License

Pica is released under the [MIT License](LICENSE). Built by [Flintwright](https://flintwright.com).
