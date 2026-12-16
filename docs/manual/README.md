---
title: Pica User Manual
description: Complete photographer's guide to browsing folders, developing camera RAWs on GPU, lens correction, live histograms, NAS performance, and keyboard shortcuts in Pica.
order: 0
---

# Pica User Manual

**Pica** is a small, fast native photo viewer built for photographers. It opens your folders directly—no library import, no sidecar catalog, no cloud sync—and pairs instant embedded-preview responsiveness with GPU-accelerated camera RAW rendering, automatic lens correction, and a Lightroom-style live histogram.

> **Platform status:** **macOS (Apple silicon)** is the primary, signed, notarized, and thoroughly tested release. **Windows (x64)** and **Linux (x64)** builds are published as early **Testing** previews; their features and performance have not been fully tested yet.

## Getting Started in 60 Seconds

### 1. Install Pica

- **macOS (Apple silicon)**: Download the signed & notarized `.dmg` from [GitHub Releases](https://github.com/jiaz/pica/releases/latest) and drag **Pica.app** into **Applications**, or run:
  ```sh
  curl -fsSL https://github.com/jiaz/pica/releases/latest/download/install.sh | sh
  ```
- **Windows (x64, Testing)**: Run `pica-*-windows-x64-setup.exe` or install from PowerShell (`irm https://github.com/jiaz/pica/releases/latest/download/install.ps1 | iex`).
- **Linux (x64, Testing)**: Install the `.deb`, `.pkg.tar.gz`, or `.AppImage`, or run `curl -fsSL https://github.com/jiaz/pica/releases/latest/download/install.sh | sh` on Debian/Ubuntu or Arch.

### 2. Set Pica as Your Default Viewer (macOS)

1. Right-click any JPEG, HEIC, or RAW file in **Finder** and choose **Get Info** (`⌘I`).
2. Under **Open with:**, choose **Pica**.
3. Click **Change All…** and confirm.

Repeat once for each file extension you want Pica to open by default (for example `.jpg`, `.heic`, and `.arw`).

### 3. Open Photos from Finder or Terminal

- Double-click any photo in Finder, drag a photo or folder onto the Pica window or Dock icon, or press `⌘O` / `⇧⌘O`.
- Launch directly from Terminal:
  ```sh
  open -a Pica photo.arw
  open -a Pica ~/Pictures/Trip
  ```

> **Tip:** Press `→` / `←` to step through a folder, `I` to open the live Histogram & Inspector, `B` for the Folders sidebar, `G` for the All Photos grid, `T` for the Filmstrip, and `1` / `0` to jump between 100% and Fit.

## Manual Chapters

1. [Browsing, Views & Folder Management](./browsing-and-viewing.md) — Opening files and folders, floating HUD, Folders sidebar & Pinned Places, camera cards under Devices, Filmstrip, All Photos grid, zoom & pan, RAW + JPEG pair grouping, playing video clips, and quick actions.
2. [RAW Engine, Color Profiles & Lens Correction](./raw-and-lens-correction.md) — Three-stage GPU RAW pipeline, 4096 px disk master cache (~40 ms revisits), Adobe / Camera Matching / custom profiles, automatic lens correction, and **Lightroom vs. Camera distortion alignment**.
3. [Inspector, Live Histogram & Clipping](./inspector-and-histogram.md) — Extensible right sidebar, additive 7-color RGB histogram, five tonal zones, live RGB pixel probe, shadow/highlight clipping overlays (`J`), and EXIF / ICC metadata.
4. [Performance, Caching & NAS Workflows](./performance-and-nas.md) — How Pica keeps local and SMB/NAS photo libraries responsive at 60 fps, tuning thumbnail & RAW master caches, and measured benchmarks.
5. [Settings, Updates & Keyboard Shortcuts](./settings-and-shortcuts.md) — Startup preferences, cache management, signed automatic updates, side-by-side **Pica Preview** builds, privacy guarantees, and the full shortcut table.
6. [Importing from Cards & Folders](./importing.md) — The Import window: choosing a card or folder and where its photos and videos go, browsing them by day, picking what to import with ticks and filters, highlighting, Quick Look, importing with verified copies, what failed and trying again, following an import from the main window, and quitting during one.

## Supported Formats & Color Management

| Category | macOS (Apple ImageIO + GPU RAW Engine) | Windows & Linux (`Testing`, Go decoders) |
| --- | --- | --- |
| **Standard** | JPEG, PNG, GIF, WebP, TIFF, BMP, JPEG 2000, PSD, SVG / SVGZ | JPEG, PNG, GIF, WebP, SVG / SVGZ |
| **Modern & HDR** | HEIC / HEIF, AVIF | — |
| **Animated** | Animated GIF, Animated WebP, APNG (plays in-place) | Animated GIF, Animated WebP, APNG |
| **Camera RAW** | Sony (`ARW`, `SRF`, `SR2`), Canon (`CR3`, `CR2`, `CRW`), Nikon (`NEF`, `NRW`), Fujifilm (`RAF`), OM System / Olympus (`ORF`), Panasonic / Leica (`RW2`, `RWL`), Pentax (`PEF`), Samsung (`SRW`), Hasselblad / Phase One (`3FR`, `FFF`, `IIQ`), Adobe / Apple ProRAW (`DNG`) | Bundled `libpica_raw` preview support (untested) |
| **Video clips** | MP4, MOV, M4V, MTS, M2TS, AVI, MXF, CRM, played with AVFoundation (H.264 and HEVC, AVCHD, MJPEG AVI); a clip it can't decode opens in its default app | — |

### Wide-Gamut Color Management

On macOS, every standard and RAW photograph is color-managed against your display's ICC profile, preserving **Display P3**, **Adobe RGB (1998)**, **ProPhoto / ROMM RGB**, and **sRGB** gamut accuracy so colors match macOS Preview and Lightroom Classic. EXIF orientation tags are applied automatically so portrait shots always open upright.
