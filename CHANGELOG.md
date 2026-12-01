# Changelog

All notable changes to Pica are documented here.

## [Unreleased]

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
