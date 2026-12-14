---
title: Performance, Caching & NAS Workflows
description: Understand how Pica stays instant on local drives and SMB NAS libraries, tune disk caches, and explore measured Apple silicon benchmarks.
order: 4
---

# Performance, Caching & NAS Workflows

Pica is engineered from the ground up for speed and low resource footprint: one Go codebase driving genuine native macOS views through [NSGo](https://nsgo.dev), hardware-accelerated Apple ImageIO decoding, Metal GPU RAW rendering, and zero background timers while idle.

## Designed for Local & NAS / SMB Photo Libraries

Browsing hundreds of 30–50 MB camera RAWs over a home or studio NAS (SMB) is where most viewers stutter. Pica uses four coordinated strategies to keep network folders responsive:

1. **Hero-first SMB bandwidth protection**: While Pica is developing the currently displayed hero RAW over SMB, background thumbnail extraction workers automatically pause so network bandwidth stays uncontended. Opening another folder stops developing the RAW you were on, so the new folder's first photo and Filmstrip load without waiting behind it.
2. **Instant disk-cached thumbnails during RAW loads**: Thumbnails already cached on your local SSD are served immediately even while a hero RAW is actively developing—so the Filmstrip and All Photos Grid stay lively instead of waiting.
3. **Strict visible-viewport Grid priority & stable resize**: When opening or rapidly scrolling a large All Photos Grid, Pica prioritizes thumbnails strictly visible on screen, cancels stale offscreen work, keeps NAS files warm in the OS file cache while extracting thumbnails (cropping letterbox black bars from cameras' small EXIF previews automatically), and keeps Grid columns stable during live window resizing.
4. **Two-tier persistent SSD caching**:
   - **Thumbnail cache** (configurable `256 MB` – `2 GB`, default `512 MB`): Stores fast 512 px thumbnails locally on your Mac's SSD so revisiting a NAS folder renders visible cells in ~20–50 ms.
   - **RAW master cache** (`4 GiB` automatic LRU): Stores developed 4096 px RAW masters locally so revisiting a developed RAW takes **~40 ms** without touching the GPU or re-downloading the sensor file.

## Measured Benchmarks (macOS, Apple Silicon)

Measured on Apple silicon Macs with 24 MP JPEGs and 33 MP Sony α7 V RAWs (`ARW`, `36–49 MB`) over SMB NAS. Full methodology lives in [`docs/performance.md`](https://github.com/jiaz/pica/blob/main/docs/performance.md) and [`docs/requirements.md`](https://github.com/jiaz/pica/blob/main/docs/requirements.md#performance-targets).

| Workload | Measured Performance |
| --- | --- |
| **Cold launch** (double-click JPEG to photo on screen) | **280 ms** median (`~220 ms` direct binary) |
| **Next / previous photo** (lookahead prefetched) | **Instant** (< 16 ms, `0%` blank frames) |
| **Stepping photos with the Filmstrip open** (it scrolls to each) | **0%** frames dropped, **5–7 ms** of hitches a second |
| **Uncached jump across folder** (24 MP JPEG) | **51–64 ms** |
| **Cold jump to small-preview RAW** (Fujifilm RAF) | **30–45 ms** (~10× faster than ImageIO decode, filling window cleanly) |
| **Revisit developed RAW** (4096 px disk master hit) | **~41–44 ms** median (~10× faster than re-developing) |
| **200-photo rapid Grid scroll** (mixed JPEG/ARW/CR3/RAF) | **60.0 fps**, **19.5 ms** p50 cold-cache / **21.8 ms** warm 512 px thumbs |
| **Zooming and panning a 33 MP JPEG** (Fit to 3.5×) | **0–1%** frames dropped, under **0.5 GB** memory |
| **Opening the Filmstrip, Inspector or sidebar again** (kept built while closed) | slides in **28–30 ms**, **39–47 ms** and **34–39 ms** after the key |
| **Grid ↔ photo with `G`** (300-photo folder, Grid opened before) | **52–55 ms** worst frame, **28–41 ms** to respond |
| **Live 300-photo Grid window resize** (4 to 8 columns) | **54–56 fps** on 60 Hz, **11–14%** frames dropped, stable columns |
| **Idle CPU** (no active animation) | **0.02–0.04%** of one core (zero timers) |
| **Installer size** (macOS Apple silicon `.dmg`) | **~14 MB** (includes bundled GPU RAW engine) |

## Tuning & Managing Local Caches

### Thumbnail Cache (`Settings → Thumbnail cache`)

- Press `⌘,` to inspect real-time thumbnail disk usage and cached item count.
- If you regularly browse large multi-terabyte NAS archives, raise the limit to **1 GB** or **2 GB** so more shoots stay warm on SSD.
- Click **Clear Cache** at any time to reclaim disk space immediately; Pica will rebuild thumbnails lazily on demand.

### Exact Cache Locations on macOS

Pica keeps all caches in standard macOS cache directories so they are automatically excluded from Time Machine backups and never touch your photo folders:

| Cache | macOS Location | Management |
| --- | --- | --- |
| **Thumbnails** | `~/Library/Caches/com.flintwright.pica/thumbs` | Bounded LRU (`256 MB`–`2 GB`, configurable & clearable in Settings) |
| **Developed RAW Masters** | `~/Library/Caches/com.flintwright.pica/renders` | Automatic `4 GiB` LRU (oldest unused masters pruned automatically) |
| **Custom Profiles & Lensfun** | `~/Library/Application Support/Pica/` | `camera-profiles/`, `lens-profiles/`, and optional `lensfun/` |
