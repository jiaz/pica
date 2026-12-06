# Changelog

All notable changes to Pica are documented here.

## [Unreleased]

## [0.1.8] - 2026-12-06

Major photographer release adding 40 ms disk-cached GPU RAW masters, automatic lens correction with Lightroom/Camera distortion alignment, a Lightroom-style right Inspector sidebar with live 7-color histogram and clipping overlays, dramatic NAS & Grid performance tuning, and the new Pica User Manual.

### Added
- **Developed RAW Master Disk Cache**: Develops each camera RAW once on GPU into a crisp 4096 px master cached on SSD (`4 GiB` automatic LRU, rename/move-safe fingerprinting) for **~41 ms** revisits (~10× faster) with **0.97–0.98 Lightroom Classic detail parity** and zero preview-to-RAW flash.
- **Automatic Lens Correction & Lensfun Fallback**: Automatic distortion, vignetting, and lateral chromatic aberration correction enabled by default for RAW files—resolving local **Adobe `.lcp`** profiles, **camera built-in tables & DNG opcodes** (preserving built-in lateral CA when an `.lcp` omits chromatic models), and an optional one-click **Lensfun database** download (~0.5 MB, CC BY-SA 3.0) in the Inspector or Settings.
- **Distortion Alignment (Lightroom vs. Camera)**: New **Settings → Lens profiles → Distortion alignment** option letting Sony E-mount shooters choose between **Lightroom** (default, matching Lightroom Classic geometry) and **Camera** (matching in-camera JPEG framing for seamless RAW + JPEG pair switching), with identical framing whether or not an Adobe `.lcp` is installed.
- **Lightroom-Style Right Inspector Sidebar & Live 7-Color Histogram**: Extensible `280 pt` macOS vibrancy right sidebar (`I` / `⌘I`) with independently collapsible, persisted sections (**Histogram**, **Basic Adjustment**, **Lens Correction**, **Info**). The additive 7-color RGB + luminance histogram supports 5 hoverable tonal zones (**Blacks / Shadows / Exposure / Highlights / Whites**), live cursor `R G B` pixel probing, and blue/red **Shadow & Highlight Clipping** overlays (`J` / `View → Show Clipping`).
- **RAW + JPEG Pair Switching & Default in Pair**: Choose **JPEG** or **RAW** as **View → Default in Pair** when `Group RAW + JPEG` is active, and toggle any grouped photo in place via the floating bottom toolbar pill or `R`.
- **Pinned Favorite Folders in Sidebar Places**: Pin folders to **Places** via hover pin button, right-click menu, `+` button, or drag-and-drop from **Navigation** or Finder, and drag to reorder them.
- **Copy File Path (`⌥⌘C`)**: Copy the current photo's full local path as plain text via `⌥⌘C`, the bottom `•••` menu, right-click menu, or the one-click copy icon in **Inspector → File**, with a brief confirmation pill.
- **Pica User Manual & Rolling Pica Preview Builds**: Published the complete 6-part **Pica User Manual** at [pica.flintwright.com/manual/](https://pica.flintwright.com/manual/) (and [`docs/manual/`](https://github.com/jiaz/pica/tree/main/docs/manual)), alongside side-by-side **Pica Preview** rolling macOS builds from `main`.

### Performance
- **60 fps Live Grid Window Resizing & Visible-Cell Priority**: Kept All Photos Grid columns stable during live window resize (**60.0 Hz**, `19.8 ms/s` hitch vs. `150.4 ms/s` before) and prioritized strictly visible Grid viewport cells while preventing stale offscreen thumbnail upgrades.
- **27× Faster Cold-Cache NAS Grid Thumbnails & Immediate Disk-Cached Thumbs**: Served disk-cached thumbnails immediately even while `heroBusy` develops a RAW, and kept NAS files warm in the macOS system cache while building thumbnails (reading files up to 32 MiB)—bringing 200-photo mixed JPEG/ARW/CR3/RAF rapid Grid scrolling to **60.0 fps** with **19.5 ms** p50 cold-cache 512 px thumbnails.
- **30–45 ms Cold Jumps on Small-Preview RAWs**: Displayed small embedded previews (such as Fujifilm RAF 1920 px and Canon CR3 1620 px) immediately scaled to the developed photo's exact fitted size while the GPU develops the RAW—cutting cold jump latency from ~300–500 ms down to **30–45 ms**.
- **Flat RAW Engine Memory**: Released the idle GPU RAW renderer (~1 s after last develop) and returned large memory blocks to the OS so memory stays flat (~0.60–0.68 GB browsing cached RAWs, ~1.0 GB developing new RAWs).

### Changed
- **Pierre 16 px Icon System & Basic Adjustment Profile Picker**: Replaced Lucide icons with crisp unified Pierre 16 px icons across all toolbars, menus, and sidebars, and moved the RAW camera profile picker into **Inspector → Basic Adjustment** (`P`).
- **Cleaner Settings & View Menu Bar**: Moved interface toggles (`Folders Sidebar`, `Inspector`, `All Photos`, `Filmstrip`, `Show Clipping`, `Keep Toolbar Visible`, `Group RAW + JPEG`, `Default in Pair`) into the **View** menu bar, keeping **Settings (`⌘,`)** focused on startup, thumbnail cache, and lens profiles.
- **Updated Dependencies & Automated RAW FFI Pipeline**: Upgraded `nsgo`, `rawmakase-core` (`67fcf89`), and `imagemeta`, with automatic CI builds and pinning of `libpica_raw` (`raw-ffi-f0c2dff6ac7f`).

### Fixed
- **Sony α7 V Baseline Exposure & No-LCP Framing**: Rendered Sony α7 V lossless-compressed and uncompressed ARWs at Adobe's +0.35 EV baseline exposure matching Lightroom Classic, and aligned Sony E-mount distortion framing identically with or without an Adobe `.lcp` profile installed.
- **Cropped Camera Thumbnail Black Bars**: Automatically cropped letterbox black bars from cameras' small embedded EXIF/RAF thumbnails so Grid and Filmstrip thumbnails fill cleanly without dark borders.
- **Responsive Website & Releases Page Navigation**: Renamed `/changelog` to `/releases/` with redirects, simplified releases header navigation, and fixed phone/tablet horizontal widths on [pica.flintwright.com](https://pica.flintwright.com).

## [0.1.7] - 2026-11-30

Sony RAW files show their lens in the Info panel and their full-size embedded preview.

### Fixed
- Showed the lens of Sony ARW files in the Info panel instead of garbled text, and the metadata of Sony A7 V (ILCE-7M5) ARWs that showed none.
- Showed the camera's full-size embedded JPEG as a Sony ARW's instant preview (7008 × 4672 on the A7 V) instead of its 1616 × 1080 preview.

## [0.1.6] - 2026-11-30

Bundles the GPU-accelerated RAW rendering library across all desktop targets, polishes All Photos grid scrolling and keyboard navigation, and adds in-app Release Notes.

### Added
- Prebuilt `libpica_raw` shared libraries bundled automatically in macOS (`arm64`), Windows (`x64`), and Linux (`x64`) builds (`raw-ffi-v0.1.0`), enabling GPU-accelerated progressive RAW rendering and camera profile switching out of the box, with build and CI checks that fail if any target is missing the library.
- In-app Release Notes viewer (`What's New…` in the app/navigation menu), embedded release notes in update appcasts, and versioned changelog pages at [pica.flintwright.com/changelog](https://pica.flintwright.com/changelog/).

### Fixed
- Preserved All Photos grid scroll position when returning from single-photo mode (`G`), prevented clicking thumbnails from scrolling the grid, limited arrow-key scrolling to minimal moves when selection leaves the viewport, and stopped `↑` on the first row / `↓` on the last row from sliding selection sideways.

## [0.1.5] - 2026-11-30

Linux x64 release packages join macOS and Windows, alongside a higher-contrast Folders sidebar selection and updated multi-platform documentation.

### Added
- Linux x64 release packages (`.deb`, `.pkg.tar.gz`, and `.AppImage` with `.zsync` and `appcast-linux_x64.xml`) published as early **Testing** previews alongside macOS and Windows.

### Changed
- Redesigned Folders sidebar selection for higher contrast and more stable row layout.
- Updated README and [pica.flintwright.com](https://pica.flintwright.com) with macOS, Windows (Testing), and Linux (Testing) download cards and install commands.

## [0.1.4] - 2026-11-30

GPU-accelerated progressive RAW rendering, Lightroom-compatible camera profile switching, RAW + JPEG grouping, thumbnail cache settings, and Linux header bar polish.

### Added
- Progressive GPU-accelerated RAW rendering via `rawmakase-core` (Metal, DX12, Vulkan): instant embedded JPEG preview, viewport-resolution Half-Fit upgrade with LRU caching and directional prefetching, and full-resolution demosaicing when zooming past 1.25×.
- RAW camera profile switching (`P`, floating toolbar picker, and `Photo > RAW Profile`) with built-in profiles, embedded DNG profiles, user `.dcp`/`.xmp` profiles, and automatic discovery of local Adobe Camera Raw `Adobe Raw` and `Camera Matching` profiles, remembered per camera model.
- Optional **Group RAW + JPEG** toggle (View menu, navigation menu, and Settings) to collapse matching RAW + JPEG/HEIF pairs into a single frame.
- Thumbnail disk cache controls in Settings: live disk usage readout, **Clear Cache** action, and persisted maximum cache size (`256 MB`, `512 MB`, `1 GB`, or `2 GB`).
- GNOME / Libadwaita-style header bar and circular window controls on Linux.

### Performance
- Added fast thumbnail extraction paths for Canon CR3 (`THMB`/`PRVW`) and HEIF files, and persisted RAW stage previews to the disk thumbnail cache.
- Paused background thumbnail workers while developing the hero RAW so NAS/SMB bandwidth stays uncontended.

### Fixed
- Fixed window dragging on the custom Windows 11 title bar.
- Prevented stale frames from reappearing after switching RAW profiles or remounting cached frames from the LRU.
- Declared MIME types for registered image formats in `nsgo.yaml` to fix Linux desktop packaging.

## [0.1.3] - 2026-11-29

Major NAS and SMB browsing speedups, smoother rapid stepping and scrubbing, and the Pica website launch.

### Added
- Launched the Pica landing page at [pica.flintwright.com](https://pica.flintwright.com).

### Performance
- Accelerated cold NAS and SMB folder browsing with persistent disk thumbnail caching, priority scheduling, buffered I/O, JPEG MPF preview extraction, and TIFF IFD1 thumbnails.
- Made sidebar folder switching instant with per-key reactive signals and immediate cancellation of stale background folder jobs.
- Added directional lookahead prefetching, grid-to-stage thumbnail placeholders, and rapid-sweep load debouncing for responsive arrow-key stepping.

### Fixed
- Fixed Fujifilm RAF preview extraction when `APP1` exceeds 64 KB and added a 128 KB EXIF fast path.
- Prevented trailing filmstrip blanks during rapid key sweeps and eliminated grid thumbnail sharpening flicker.
- Kept scrubbed thumbnail placeholders steady on release without flashing back to the previous photo.

## [0.1.2] - 2026-11-28

Native Windows 11 title bar and Folders sidebar refinements.

### Added
- Dedicated Windows 11 title bar (`40 pt`) with full-height native caption buttons, Fluent sidebar toggle, inline view switcher, folder dropdown, and dark system menu (`☰` / `Alt`).
- Added live and automated cross-platform preview capture scripts for verifying macOS and Windows UI chrome.

## [0.1.1] - 2026-11-28

Bug fix for closing the Settings window cleanly on macOS.

### Fixed
- Fixed closing the standalone Settings window directly on macOS so no zombie `NSWindow` remains behind.

## [0.1.0] - 2026-11-28

Initial open-source release of Pica — a small, fast native photo viewer built in Go with NSGo.

### Added
- Instant single-photo stage with arrow-key folder stepping (`←` / `→`), lookahead decoding, and animated GIF/WebP/APNG playback.
- Fit-to-window and 100% zoom (`0` / `1`), double-click toggle, pinch and scroll zoom up to 1600%, smooth edge-clamped panning, and non-destructive view rotation (`[` / `]`).
- Collapsible Folders sidebar (`B`), bottom thumbnail filmstrip (`T`), All Photos contact grid (`G`), EXIF and ICC color profile inspector (`I`), and auto-hiding floating glass toolbars.
- Signed and notarized Apple silicon macOS releases and automatic updates via Sparkle (macOS) and WinSparkle (Windows).
