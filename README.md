<div align="center">
  <a href="https://pica.flintwright.com">
    <img src="assets/Icon.png" alt="Pica app icon" width="96" height="96" />
  </a>

  <h1>Pica</h1>

  <p>
    <strong>Zoom over your Photos.</strong><br />
    A small, fast native photo viewer built in Go with <a href="https://nsgo.dev">NSGo</a> — featuring GPU RAW developing, automatic lens correction, and a live 7-color histogram.
  </p>

  <p>
    <a href="https://github.com/jiaz/pica/releases/latest">
      <img src="https://img.shields.io/github/v/release/jiaz/pica?style=flat&color=1d56c4&label=release" alt="Latest release" />
    </a>
    <img src="https://img.shields.io/badge/macOS-Apple%20silicon-0e1629?style=flat" alt="macOS Apple silicon" />
    <img src="https://img.shields.io/badge/GPU%20RAW-Metal%20%7C%2040ms%20Masters-1d56c4?style=flat" alt="GPU RAW: Metal | 40ms Masters" />
    <img src="https://img.shields.io/badge/Windows%20x64-Testing-b45309?style=flat" alt="Windows x64: Testing" />
    <img src="https://img.shields.io/badge/Linux%20x64-Testing-b45309?style=flat" alt="Linux x64: Testing" />
    <a href="https://github.com/jiaz/pica/actions/workflows/ci.yml">
      <img src="https://github.com/jiaz/pica/actions/workflows/ci.yml/badge.svg" alt="CI" />
    </a>
    <a href="LICENSE">
      <img src="https://img.shields.io/badge/license-MIT-1d56c4?style=flat" alt="License: MIT" />
    </a>
  </p>

  <p>
    <a href="https://awesomensgo.dev/apps/pica">
      <img src="https://awesomensgo.dev/badge.svg" alt="Listed on Awesome NSGo" />
    </a>
  </p>

  <p>
    <a href="https://pica.flintwright.com"><strong>Website</strong></a>
    &nbsp;&middot;&nbsp;
    <a href="https://pica.flintwright.com/manual/"><strong>User Manual</strong></a>
    &nbsp;&middot;&nbsp;
    <a href="https://pica.flintwright.com/releases/">Releases</a>
    &nbsp;&middot;&nbsp;
    <a href="https://github.com/jiaz/pica/releases/latest">Download</a>
    &nbsp;&middot;&nbsp;
    <a href="#highlights">Highlights</a>
    &nbsp;&middot;&nbsp;
    <a href="#performance">Benchmarks</a>
    &nbsp;&middot;&nbsp;
    <a href="#keyboard-shortcuts">Shortcuts</a>
  </p>

  <br />

  <img src="docs/screenshots/pica-hero.webp" alt="Pica displaying a Sony A7 V Mount Rainier RAW photograph with floating Liquid Glass controls and RAW pair switcher" width="920" />
</div>

---

## Why Pica?

Modern photo apps want to import your library, write sidecar files into your folders, or spin up a 200 MB browser runtime just to open a single photo. **Pica opens your folders directly—local or NAS—and gets out of the way.**

Written in Go with [NSGo](https://nsgo.dev), Pica renders with genuine native OS views, decodes wide-gamut images through hardware-accelerated Apple ImageIO, and develops camera RAWs natively on your GPU via `rawmakase-core`—all inside a **~12.2 MB** signed & notarized macOS disk image.

---

## Highlights in Action

<table>
  <tr>
    <td width="50%" align="center" valign="top">
      <img src="docs/screenshots/demo-raw-inspector.webp" alt="Animated demo of Pica RAW Inspector, live clipping warnings, RAW/JPEG pair switch, and automatic GPU lens correction" />
      <br />
      <strong>Live RAW, Clipping &amp; Lens Correction</strong><br />
      <sub>Toggle shadow/highlight clipping (<code>J</code>), switch RAW ↔ JPEG pairs in place (<code>R</code>), and toggle GPU lens correction live.</sub>
    </td>
    <td width="50%" align="center" valign="top">
      <img src="docs/screenshots/demo-browse-grid.webp" alt="Animated demo of zero-blank photo stepping, Filmstrip scrubbing, and All Photos Grid" />
      <br />
      <strong>Instant Stepping, Filmstrip &amp; 60 fps Grid</strong><br />
      <sub>Lookahead decoding, Filmstrip (<code>T</code>), All Photos Grid (<code>G</code>), and pinned favorite folders in sidebar Places (<code>B</code>).</sub>
    </td>
  </tr>
  <tr>
    <td colspan="2" align="center" valign="top">
      <img src="docs/screenshots/lens-pair-consistency.gif" alt="Animated GIF rapidly toggling RAW and JPEG in a grouped pair across Lens Correction Off, Lightroom alignment, and Camera alignment" width="900" />
      <br />
      <strong>Automatic Lens Correction &amp; RAW ↔ JPEG Pair Consistency (<code>R</code>)</strong><br />
      <sub>Rapidly switching a 20 mm Sony α7 V RAW + JPEG pair (<code>R</code>): auto-discovers Adobe <code>.lcp</code> profiles, camera built-in tables (preserving lateral CA), or opt-in Lensfun (~0.5 MB), with <strong>Lightroom</strong> vs. <strong>Camera</strong> distortion alignment in Settings.</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center" valign="top">
      <img src="docs/screenshots/pica-inspector-raw.webp" alt="Lightroom-style right Inspector sidebar with 7-color RGB histogram, Basic Adjustment RAW profile picker, Lens Correction, and EXIF info" />
      <br />
      <sub><strong>Lightroom-Style Inspector &amp; 7-Color Histogram</strong> — press <code>I</code> for RGB curves, tonal zones, pixel RGB% probe, RAW profiles (<code>P</code>), and EXIF/ICC info.</sub>
    </td>
    <td width="50%" align="center" valign="top">
      <img src="docs/screenshots/pica-grid.webp" alt="All Photos contact-sheet grid view with Folders sidebar and pinned Places" />
      <br />
      <sub><strong>Pinned Places &amp; All Photos Grid</strong> — drag favorite folders into <strong>Places</strong> and browse large local or NAS folders at 60 fps.</sub>
    </td>
  </tr>
</table>

---

<a id="highlights"></a>

## Key Capabilities

| Area | What Pica Does |
| --- | --- |
| **GPU RAW Engine & 40 ms Masters** | Three-stage progressive RAW pipeline (`rawmakase-core` on Metal/DX12/Vulkan): instant upright camera preview (**30–45 ms** even on small-preview Fujifilm RAF / Canon CR3, filling the window cleanly) → full-resolution **4096 px GPU master** cached on SSD (**~41 ms** on revisit, **0.97–0.98 Lightroom detail parity**) → full sensor demosaic when zooming past 1.25×. |
| **Camera Color Profiles (`P`)** | Switch **Built-in**, auto-discovered local **Adobe Raw** (`Adobe Color`, `Adobe Landscape`, …), **Camera Matching** looks, or custom `.dcp`/`.xmp` profiles live on GPU, remembered per camera model. |
| **Automatic Lens Correction** | Corrects distortion, vignetting, and lateral chromatic aberration using **Adobe `.lcp`** → **Camera built-in tables / DNG opcodes** → optional one-click **Lensfun** database (~0.5 MB), with consistent Sony E-mount framing with or without Adobe `.lcp` and **Lightroom vs. Camera** distortion alignment. |
| **Live 7-Color Histogram & Clipping** | Extensible `280 pt` right Inspector sidebar (`I`) with additive RGB + luminance histogram, 5 hoverable tonal zones, live cursor `R G B` pixel probe, and blue/red shadow & highlight clipping overlays (`J`). |
| **60 fps NAS & Large Folder Speed** | Hero-first SMB pausing, immediate disk-cached thumbnails during RAW loads, strict visible-viewport Grid priority, stable live Grid window resizing (**60.0 Hz**), OS-cached NAS thumbnail reads, automatic thumbnail black-bar cropping, and configurable SSD caching (`256 MB`–`2 GB`). |
| **RAW + JPEG Pairs & Pinned Places** | Collapse RAW + JPEG/HEIF shoots into single entries, pick your default (**JPEG** or **RAW**), switch in place with `R`, pin & reorder favorite folders in **Places**, and copy file paths with `⌥⌘C`. |
| **Native Wide Color & Precision Zoom** | Hardware Apple ImageIO decoding with Display P3, Adobe RGB, and ProPhoto RGB ICC management; Fit (`0`), 100% (`1`), pinch and `⌘`+scroll up to **1600%**, re-decoding at displayed pixels. |

---

## Install & Quick Start

> **Platform status:** **macOS (Apple silicon)** is the primary, signed, notarized, and thoroughly tested release. **Windows x64** and **Linux x64** builds are published as **`Testing`** previews — their features and performance have **not** been fully tested yet. Issue reports and feedback are welcome!

| Platform | Status | Native UI | Download |
| :--- | :--- | :--- | :--- |
| **macOS** (Apple silicon) | **Stable** · signed &amp; notarized | Unified title bar, vibrancy sidebars, Liquid Glass HUD | [`.dmg`](https://github.com/jiaz/pica/releases/latest) · `install.sh` |
| **macOS Preview** (Apple silicon) | **Preview** · rolling from `main` | Side-by-side `Pica Preview.app` with background updates | [Preview `.dmg`](https://github.com/jiaz/pica/releases/tag/preview) · `install.sh` |
| **Windows** (x64) | ![Testing](https://img.shields.io/badge/Testing-b45309?style=flat) *not fully tested* | Windows 11 title bar, Fluent controls, native menu | [`-setup.exe`](https://github.com/jiaz/pica/releases/latest) · `install.ps1` |
| **Linux** (x64) | ![Testing](https://img.shields.io/badge/Testing-b45309?style=flat) *not fully tested* | GNOME / Libadwaita header bar &amp; circular controls | [`.deb` / `.pkg.tar.gz` / `.AppImage`](https://github.com/jiaz/pica/releases/latest) · `install.sh` |

### macOS (Apple silicon)

**Download the signed & notarized `.dmg`** from the [latest GitHub release](https://github.com/jiaz/pica/releases/latest) and drag **Pica.app** into **Applications**, or install in one line from Terminal:

```sh
curl -fsSL https://github.com/jiaz/pica/releases/latest/download/install.sh | sh
```

Installed copies automatically check for signed updates via Sparkle (`Pica → Check for Updates…`). Want rolling builds straight from `main` side-by-side? Install **Pica Preview**:

```sh
curl -fsSL https://github.com/jiaz/pica/releases/download/preview/install.sh | sh
```

### Windows (x64) &nbsp; ![Testing](https://img.shields.io/badge/Testing-b45309?style=flat)

> **Testing build:** Features and performance have not been fully tested on Windows. The installer is not code-signed yet, so Windows SmartScreen prompts before running — choose **More info** → **Run anyway**.

```powershell
irm https://github.com/jiaz/pica/releases/latest/download/install.ps1 | iex
```

### Linux (x64) &nbsp; ![Testing](https://img.shields.io/badge/Testing-b45309?style=flat)

> **Testing build:** Features and performance have not been fully tested on Linux. Packages available for Debian/Ubuntu (`.deb`), Arch (`.pkg.tar.gz`), and universal `.AppImage`.

```sh
curl -fsSL https://github.com/jiaz/pica/releases/latest/download/install.sh | sh
```

### Open photos right away

- **Double-click** any photo in Finder / File Explorer / your Linux file manager, drag a photo or folder onto Pica, or open from the command line:
  ```sh
  open -a Pica photo.arw
  open -a Pica ~/Pictures
  ```
- **Set Pica as your default viewer on macOS:** Right-click a photo in Finder → **Get Info (`⌘I`)** → **Open with: Pica** → **Change All…**

---

## Performance

Measured on **macOS (Apple silicon)** with 24 MP JPEGs and 33 MP Sony α7 V RAWs (`ARW`, `36–49 MB`) over SMB NAS. See [docs/performance.md](docs/performance.md) and [docs/requirements.md](docs/requirements.md#performance-targets) for full methodology and benchmark suites.

| Metric | Target | Measured |
| :--- | :--- | :--- |
| **Cold launch** (`open -a`, double-click JPEG to screen) | ≤ 300 ms | **280 ms** median |
| **Next / previous photo** (lookahead cached) | ≤ 1 frame (16 ms) | **Instant** (`0%` blank frames) |
| **Uncached jump** (24 MP JPEG across folder) | ≤ 150 ms | **51–64 ms** |
| **Cold jump to small-preview RAW** (Fujifilm RAF / Canon CR3) | ≤ 150 ms | **30–45 ms** (~10× faster, zero layout jump) |
| **Cached RAW revisit** (4096 px disk master, 33 MP ARW) | ≤ 150 ms | **41–44 ms** median (~10× faster) |
| **200-photo rapid Grid scroll** (mixed JPEG/ARW/CR3/RAF) | 60 fps | **60.0 fps** (**19.5 ms** p50 cold-cache / **21.8 ms** warm thumbs) |
| **Live 300-photo Grid window resize** | 60 Hz | **60.0 / 60 Hz** (`19.8 ms/s` hitch, stable columns) |
| **Idle CPU** | ~0% | **0.02–0.04%** (zero timers) |
| **Memory** (browsing large JPEG / cached RAW folders) | Flat | **106–261 MB** JPEG · **~0.60–0.68 GB** cached RAW |
| **Installer size** (macOS Apple silicon `.dmg`) | ≤ 30 MB | **~12.2 MB** DMG (includes bundled GPU RAW engine) |

---

## Keyboard Shortcuts

Every action is also reachable from the floating HUD, View menu, and right-click context menu. On Windows and Linux, use `Ctrl` in place of `⌘` and `Alt` in place of `⌥`. See the [User Manual](https://pica.flintwright.com/manual/settings-and-shortcuts/) for the complete reference.

| Navigation | Shortcut | View, RAW & Panels | Shortcut |
| :--- | :--- | :--- | :--- |
| Next / Previous photo | `→` / `←` or `Space` / `⇧Space` | Zoom to Fit / 100% | `0` / `1` or double-click |
| First / Last photo | `Home` / `End` | Zoom In / Out | `+` / `-`, pinch, `⌘`+scroll |
| Parent folder | `⌘↑` | Rotate view left / right | `[` / `]` (`【` / `】`) |
| Previous / Next sibling folder | `⌥⌘←` / `⌥⌘→` | Folders sidebar | `B` or `⌘B` |
| All Photos grid | `G` (`Esc` to return) | Inspector & Histogram | `I` or `⌘I` |
| Filmstrip | `T` | Shadow / Highlight Clipping | `J` |
| Full Screen | `F` (`Esc` to exit) | RAW Profile picker | `P` |
| Copy photo & file | `⌘C` | Switch RAW / JPEG pair | `R` |
| Copy file path | `⌥⌘C` | Settings | `⌘,` |
| Move to Trash | `⌘⌫` | | |

---

## Supported Formats

| Category | macOS (Apple ImageIO + GPU RAW Engine) | Windows &amp; Linux (`Testing`, Go decoders) |
| :--- | :--- | :--- |
| **Standard** | JPEG, PNG, GIF, WebP, TIFF, BMP, JPEG 2000, PSD, SVG / SVGZ | JPEG, PNG, GIF, WebP, SVG / SVGZ |
| **Modern &amp; HDR** | HEIC / HEIF, AVIF | — |
| **Animated** | Animated GIF, Animated WebP, APNG (plays in-place) | Animated GIF, Animated WebP, APNG |
| **Camera RAW** | `DNG`, `CR2`, `CR3`, `CRW`, `NEF`, `NRW`, `ARW`, `SRF`, `SR2`, `RAF`, `ORF`, `RW2`, `RWL`, `PEF`, `SRW`, `3FR`, `FFF`, `IIQ` | Bundled `libpica_raw` (untested) |

---

## Building from Source

### Prerequisites

- **Go 1.27.4** or later
- **macOS** with **Xcode** (required to build and run native macOS bundles)
- **Rust** is **not** required for normal builds: NSGo automatically downloads, SHA-256 verifies, and bundles prebuilt `libpica_raw` libraries declared in [`internal/rawengine/nsgo-natives.yaml`](internal/rawengine/nsgo-natives.yaml) (rebuilt and pinned automatically by CI whenever `native/pica-raw-ffi` changes). See [`native/pica-raw-ffi/README.md`](native/pica-raw-ffi/README.md) for local Rust builds.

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

# Run tests in real macOS windows inside a headless Tart VM (or directly on host)
./scripts/test-vm.sh

# Build dist/Pica.app and installers in dist/releases/
go tool nsgo build
```

---

## Acknowledgments

Pica is powered by **[NSGo](https://nsgo.dev)** ([`nsgo-dev/nsgo`](https://github.com/nsgo-dev/nsgo)) and **[rawmakase-core](https://github.com/jiaz/rawmakase)** for GPU RAW rendering. Special thanks to **[oneo-me](https://github.com/oneo-me)** and the NSGo contributors for building the cross-platform native Go UI engine that makes Pica possible.

## Documentation & Community

- [pica.flintwright.com](https://pica.flintwright.com) — Website, interactive demos, and Quick Start
- [pica.flintwright.com/manual/](https://pica.flintwright.com/manual/) ([`docs/manual/`](docs/manual/README.md)) — Complete User Manual
- [pica.flintwright.com/releases/](https://pica.flintwright.com/releases/) — Version history and release notes
- [docs/performance.md](docs/performance.md) &amp; [docs/requirements.md](docs/requirements.md) — Performance benchmarks and product specification
- [AGENTS.md](AGENTS.md) — Codebase layout, NSGo architecture, and developer notes
- [CONTRIBUTING.md](CONTRIBUTING.md) · [SECURITY.md](SECURITY.md)

## License

Pica is released under the [MIT License](LICENSE). Built by [Flintwright](https://flintwright.com).
