# Pica Performance Metrics & Benchmarking

This document defines Pica's end-to-end performance metrics, cache-isolation model,
and repeatable benchmark workflow on macOS against real NAS photo libraries. It is
designed to give stable baselines and machine-readable JSON output for automated
optimization loops.

## Cache-Tier Model

Benchmarking photos on a NAS over SMB involves four distinct caching layers. Every
I/O-bound metric explicitly declares which tier it measures so runs are comparable
and free of accidental cache contamination:

| Tier | Name | Pica RAM | Pica Disk (`thumbs` + `renders`) | macOS UBC / SMB Cache | What It Isolates |
| --- | --- | --- | --- | --- | --- |
| `C0` | `nas-cold` | Empty (fresh process) | Empty (fresh temp dir) | **Cold** (epoch-rotated disjoint NAS files) | True first-visit NAS/SMB latency, header reads, SMB contention |
| `C1` | `cache-cold` | Empty (fresh process) | Empty (fresh temp dir) | **Warm** (fixed canonical corpus shard, read first and held open) | Low-variance Pica decode, RAW demosaic & thumb generation cost |
| `C2` | `disk-warm` | Empty (fresh process) | **Warm** (pre-populated SSD caches) | **Warm** (read first and held open) | Returning-user experience across app restarts (cached thumbs & RAW masters) |
| `C3` | `ram-hot` | **Warm** (in-memory LRU / prefetch) | Warm | Warm | Steady-state browsing, back-stepping, cached switching |

> **Why epoch rotation instead of `sudo purge`?**
> `sudo purge` requires interactive elevation and flushes the whole host's page cache.
> Instead, `scripts/perf-corpus.sh` partitions the NAS library into multiple completely
> disjoint cold epochs (`cold_epochs[]`). Each `nas-cold` run consumes the next unused
> epoch (tracked in `~/.pica-perf/state.json`), guaranteeing cold SMB reads without
> root privileges and keeping automated loops unattended.

> **How the warm tiers get a warm system cache**
> macOS keeps a file on an SMB volume in its cache for as long as a descriptor on it is
> open. With none open, a file read with ordinary reads stays about two minutes, and a
> file ImageIO opened from its path leaves as soon as ImageIO is done with it. So the
> `cache-cold` / `disk-warm` thumbnail, photo and fast-scroll tests read every file in
> the canonical folders they open before their window appears, and keep the files open
> until they end (`holdInSystemCache` in `perf_syscache_darwin_test.go`); `ram-hot`
> rows run inside those tests. A launch scenario in these tiers holds the file it
> launches on, and launches once unmeasured on a folder. Their numbers are decoding and
> Pica's own caches, and `nas-cold` alone times the transfer. Each of these suites' JSON
> records under `system_cache` how many files and megabytes it holds and how fast it
> read them: files the system already had arrive at memory speed, the rest at the link's
> (about 110 MB/s on 1 GbE: 74 s for the 7.8 GB the thumbnail tests hold).

---

## Core Metrics (`M1`–`M8`)

### M1. App Launch Latency (`launch.*`)
Measured on a real built `dist/Pica.app` executable using the kernel process start
timestamp (`kern.proc.pid` `P_starttime` in `startup_darwin.go`) through first photo
shown on screen, plus optional LaunchServices `open -a` wall-clock overhead.

| Metric ID | Scenario | Cache Tier | Unit | Target |
| --- | --- | --- | --- | --- |
| `launch.jpeg.first_photo_ms` | Launch direct binary with a NAS JPEG | `nas-cold`, `cache-cold` | ms (p50/p95) | ≤ 300 ms |
| `launch.raw.first_viewable_ms` | Launch direct binary with a NAS RAW (ARW) | `nas-cold`, `disk-warm` | ms (p50/p95) | ≤ 300 ms (preview) / ≤ 150 ms (master) |
| `launch.raw.full_render_ms` | Launch direct binary with a NAS RAW until developed frame installs | `nas-cold`, `disk-warm` | ms (p50/p95) | ≤ 1500 ms (cold) / ≤ 150 ms (warm) |
| `launch.folder.first_photo_ms` | Launch onto a NAS folder (e.g. 300+ files) | `cache-cold` | ms (p50/p95) | ≤ 450 ms |
| `launch.open_a.first_photo_ms` | Launch via `open -a Pica.app <jpeg>` (includes LaunchServices) | `cache-cold` | ms (p50/p95) | ≤ 350 ms |

Sub-milestones captured per launch: `main`, `root`, `open`, `listed`, `first_photo`, `first_raw`.

### M2. Grid & Filmstrip Thumbnail Viewport-to-Render (`thumb.*`)
Time from a thumbnail slot entering the viewport (`sources.watch`) until its `core.Image`
finishes decoding and installing on macOS (`OnLoad`), measured strictly over the **truly visible
viewport cells** (excluding off-screen `core.List` overscan rows/columns).

For open/reopen scenarios, Viewport Fill is anchored at `openDir`/`gridShown`/`stripShown`. For
scroll scenarios (`grid_scroll` / `strip_scroll`), Viewport Fill is anchored at the exact
**scroll-stop timestamp** (`lastScrollAt`, excluding the scroll gesture duration itself), and
broken out into separate **Preview Fill** and **Final 512px Fill** metrics.

| Metric ID | Scenario | Cache Tier | Stats | Target |
| --- | --- | --- | --- | --- |
| `thumb.grid.open.enter_to_preview_ms` | Initial Grid open: first visible image per visible cell (160px EXIF or 512px) | `nas-cold` (JPEG/ARW/CR3/RAF), `cache-cold`, `disk-warm`, `ram-hot` | p50, p95, max | ≤ 80 ms (warm) / ≤ 350 ms (cold) |
| `thumb.grid.open.enter_to_final_ms` | Initial Grid open: crisp 512px thumbnail ready per visible cell | `nas-cold`, `cache-cold`, `disk-warm`, `ram-hot` | p50, p95, max | ≤ 100 ms (warm) |
| `thumb.grid.open.preview_fill_ms` | Initial Grid open: time until 95% / 100% of visible viewport cells show preview | `nas-cold`, `cache-cold`, `disk-warm`, `ram-hot` | p95, 100% | ≤ 120 ms (warm) |
| `thumb.grid.open.final_fill_ms` | Initial Grid open: time until 95% / 100% of visible viewport cells reach 512px final | `nas-cold`, `cache-cold`, `disk-warm`, `ram-hot` | p95, 100% | ≤ 150 ms (warm) |
| `thumb.grid.scroll.*` | Grid scroll: per-cell latency + scroll-stop → Preview Fill / Final Fill on visible landing cells | `cache-cold`, `disk-warm` | p50, p95, 100% | ≤ 80 ms (warm) |
| `thumb.strip.open.*` | Filmstrip open: visible strip cells entering viewport → `OnLoad` + Preview/Final Fill | `nas-cold`, `cache-cold`, `disk-warm` | p50, p95, 100% | ≤ 60 ms (warm) |
| `thumb.strip.scroll.*` | Filmstrip jump/scroll: visible landing strip cells + scroll-stop → Fill | `cache-cold`, `disk-warm` | p50, p95, 100% | ≤ 60 ms (warm) |

A JPEG's grid thumbnail comes one of two ways: from its embedded MPF preview (camera JPEGs, a
few hundred KB read), or, when its only embedded image is the 160 px EXIF thumbnail (phone
photos, panoramas, edited exports), from decoding the whole file. The `cache-cold` /
`disk-warm` `grid_open` rows time each on its own set: `jpeg` (MPF preview) and `jpeg_plain`
(EXIF thumbnail only).

### M3. Single Photo Load-to-Viewable (`photo.viewable.*`)
Elapsed time from navigation/trigger (`t0`) until the user sees viewable content of the
target photo (Stage 0 embedded preview for cold RAW, cached master if held, stage
placeholder when entering from Grid, or fitted `OnLoad` for JPEG/HEIC).

### M4. Single Photo Load-to-Full-Render (`photo.full.*`)
Elapsed time from navigation/trigger (`t0`) until the target photo reaches its full
target render quality (fitted decoded JPEG/HEIC, developed Stage 1 RAW master/GPU frame,
or Stage 2 full-resolution RAW demosaic when zooming to 100%).

Scenarios measured jointly for **M3 (Viewable)** and **M4 (Full Render)**:

| Scenario ID | Action | Formats | Cache Tiers |
| --- | --- | --- | --- |
| `photo.jump.*` | Un-prefetched jump (`goTo` / `End`) | JPEG, ARW, CR3, RAF | `nas-cold`, `cache-cold`, `disk-warm`, `ram-hot` |
| `photo.pair_switch.jpg_to_raw.*` | Grouped RAW+JPEG toggle (`R`, JPG → RAW) | ARW+JPG pair | `nas-cold`, `disk-warm`, `ram-hot` |
| `photo.pair_switch.raw_to_jpg.*` | Grouped RAW+JPEG toggle (`R`, RAW → JPG) | ARW+JPG pair | `nas-cold`, `ram-hot` |
| `photo.raw_profile_switch.*` | Switch RAW camera profile (`P` / dropdown) | ARW | `cache-cold` (GPU re-render), `disk-warm` (master hit) |
| `photo.raw_lens_toggle.*` | Toggle RAW lens correction on/off | ARW | `cache-cold` (GPU re-render) |
| `photo.zoom_100_refine.*` | Press `1` (100% zoom) on settled RAW → Stage 2 full demosaic | ARW | `cache-cold`, `disk-warm` |
| `photo.grid_to_single.*` | Press `Enter` in Grid → placeholder (`viewable`) → full photo (`full`) | JPEG, ARW | `disk-warm` |

### M5. Button Click Visual Feedback Latency (`input.button.*`)
Time from injecting a native macOS pointer press on a visible button (`t0`) until the
first `CADisplayLink` display frame *after* the reactive commit has been applied to
AppKit / Core Animation (`t_frame - t0`), with zero `settle()` padding.

Buttons benchmarked (with per-button breakdown + aggregate p50 / p95 / max):
- `sidebar_toggle` (left Folders sidebar toggle)
- `inspector_toggle` (right Inspector sidebar toggle)
- `filmstrip_toggle` (bottom toolbar filmstrip toggle)
- `grid_switch` (top nav pill Single Photo ↔ All Photos)
- `zoom_toggle` (bottom toolbar Fit ↔ 100%)
- `zoom_in` / `zoom_out`
- `rotate_cw` (bottom toolbar rotate right)
- `next_photo` / `prev_photo` (bottom toolbar arrows, prefetched)
- `nav_menu` (open/close top navigation glass menu)
- `inspector_section` (collapse/expand Inspector section)

Target: **p50 ≤ 16.7 ms (1 frame @ 60 Hz), p95 ≤ 33.3 ms (2 frames)**.

### M6. Key Press Visual Feedback Latency (`input.key.*`)
Same input-to-next-presented-frame measurement (`t_frame - t0`) for keyboard shortcuts,
measured both **at rest** and **under background thumbnail load**:
- `right` / `left` (prefetched single-photo step)
- `b` (Folders sidebar toggle)
- `i` (Inspector sidebar toggle)
- `t` (Filmstrip toggle)
- `g` (Grid ↔ Single photo toggle)
- `]` / `[` (rotate CW/CCW)
- `1` / `0` (100% / Fit zoom)
- `j` (clipping warning overlay toggle)
- `r` (RAW ↔ JPEG pair switch immediate HUD/state feedback)
- `grid_right` / `grid_down` (selection movement in Grid view)

Target: **p50 ≤ 16.7 ms (1 frame @ 60 Hz), p95 ≤ 33.3 ms (2 frames)**.

### M7. Window Resize Smoothness (`smoothness.resize.*`)
Continuous 60 Hz window resize sweep (`900×650 → 1560×980 → 900×650`) driven via
`desktop.SetWindowFrame` synced to `RequestAnimationFrame`, capturing both per-frame
`CADisplayLink` intervals and NSGo `-fps` monitor telemetry:

| Metric Field | Meaning | Target (60 Hz) |
| --- | --- | --- |
| `effective_fps` | Delivered frames per second during sweep | ≥ 55 fps |
| `frame_interval_p50_ms` / `p95_ms` / `p99_ms` / `max_ms` | Inter-frame delivery interval distribution | p95 ≤ 22 ms, p99 ≤ 33 ms |
| `dropped_frame_pct` | Share of frames > 1.25× display refresh period | ≤ 5% |
| `hitch_ms_per_sec` | Total overrun time (`max(0, dt - refresh)`) per second (Apple Instruments standard) | ≤ 10 ms/s (ideal ≤ 5) |
| `main_frame_p95_ms` | Main-thread work per frame (from NSGo `-fps`) | ≤ 12 ms |
| `engine_core_mean_ms` | Go core layout+diff cost per commit (from NSGo `-fps`) | ≤ 4 ms |

Scenarios:
- `smoothness.resize.single_minimal`: Single photo, no sidebars
- `smoothness.resize.single_full_chrome`: Single photo + Folders sidebar + Inspector + Histogram + Filmstrip
- `smoothness.resize.grid`: Grid view on 300+ NAS photos sweeping across column-count transitions (`4 → 5 → 6 → 7 → 8` columns!)

### M8. Animation & Continuous Motion Smoothness (`smoothness.anim.*`)
Same per-frame `CADisplayLink` + NSGo `-fps` telemetry across all animated/continuous motions:
- `smoothness.anim.hud_fade`: Floating Liquid Glass pills fade in & fade out (`160 ms EaseOut`)
- `smoothness.anim.inspector_collapse`: Inspector section chevron rotation & collapse/expand (`120 ms EaseOut`)
- `smoothness.anim.filmstrip_scroll`: Animated filmstrip centering across deliberate steps
- `smoothness.anim.grid_scroll`: Continuous scroll sweep through 300+ photo NAS Grid (both `disk-warm` and `cache-cold`)
- `smoothness.anim.zoom_pan`: Continuous interactive zoom (Fit → 350% → Fit) and drag-pan on a 33 MP photo
- `fastscroll.grid_200` & `fastscroll.filmstrip_200` (`--suite fastscroll`): High-speed 3-leg sweep (`0 → end → 0 → end`, ~100 photos/s) across **200 mixed NAS files** (100 JPEG + 50 ARW + 30 CR3 + 20 RAF) in both **Grid** and **Filmstrip**, under both `cache-cold` (empty SSD thumbcache) and `disk-warm` (200/200 pre-warmed SSD thumbcache). Measures 60 Hz frame pacing (`effective_fps`, `p95/max`, `dropped%`, `hitch_ms_per_sec`), **in-scroll per-cell thumbnail viewport-entry → render percentiles** (`p50`, `p95`, `p99`, `max` for both preview and final 512px, split by 1st pass `0→200` and all 3 passes), post-fling tail landing catch-up (`landing_fill_p95_ms` / `landing_fill_all_ms`), and peak physical footprint.

---

## Guardrail & Domain Metrics (`M9`–`M12`)

These prevent optimization loops from trading latency for regressions elsewhere:

### M9. Rapid Browsing & Scrubbing (`browse.*`)
- `browse.dwell_step_ms` (p50/p95): Stepping every 1500 ms (validates directional prefetch) — JPEG & RAW (`disk-warm` & `nas-cold`).
- `browse.rapid_tap_ms` (p50/p95): Stepping every 200 ms.
- `browse.scrub_recovery_ms`: Holding `→` at 80 ms/step across 10 photos, then landing on the final photo → time to viewable & full render.
- `browse.blank_frame_pct`: Percentage of navigation steps that reveal an empty/blank stage (**target: 0%**).

### M10. NAS Folder Open & Sidebar Listing (`folder.*`)
- `folder.read_nas_ms`: Direct `folder.Read` + natural sort + RAW+JPEG pairing on real NAS directories (medium ~180 files, paired ~346 files, large ~730–840 files).
- `folder.switch_under_thumb_load_ms`: Switching NAS folders while grid thumbnails are actively loading (validates SMB pause via `setOpening`).
- `folder.sidebar_neighbors_ms`: Opening Folders sidebar (`B`) on a NAS folder with 40+ sibling folders.

### M11. Inspector Metadata & Histogram (`inspector.*`)
- `inspector.exif_read_ms`: EXIF + ICC color profile read latency on NAS JPEG and RAW (`nas-cold` / `cache-cold`).
- `inspector.histogram_compute_ms`: Histogram computation on JPEG and developed RAW.

### M12. Resource Guardrails (`resource.*`)
- `resource.mem_idle_mb`: Settled physical footprint (`phys_footprint`) on a single photo.
- `resource.mem_browse_jpeg_peak_mb` / `settled_mb` / `growth_mb`: Footprint across 40 NAS JPEGs (flatness check).
- `resource.mem_browse_raw_peak_mb` / `settled_mb`: Footprint developing & browsing NAS RAWs.
- `resource.mem_grid_peak_mb` / `settled_mb`: Footprint scrolling a 300+ photo NAS Grid.
- `resource.idle_cpu_pct`: CPU % of one core while idle for 3 s (**target: < 0.5%**).

---

## Standard Local NAS Corpus (Never Shared to GitHub)

Personal photos and NAS paths are **never committed** to this repository. To ensure realistic,
high-resolution camera workloads (never tiny web exports or phone thumbnails), `perf-corpus.sh`
filters every corpus pool by minimum file size (`JPEG ≥ 6 MB`, `ARW ≥ 20 MB`, `CR3 ≥ 20 MB`,
`RAF ≥ 35 MB`) and builds 80-file canonical JPEG/ARW sets, 200/300-file mixed grid/scroll sets,
and 8 completely disjoint NAS cold epochs. Instead:

```sh
# 1. Build (or refresh) the local standard corpus manifest under ~/.pica-perf/corpus.json
./scripts/perf-corpus.sh --nas-root /path/to/nas/photos

# 2. Run the full baseline benchmark suite (outputs JSON + Markdown under ~/.pica-perf/runs/)
./scripts/perf-bench.sh --save-baseline baseline

# 3. Run targeted suites during an optimization loop and compare against baseline
./scripts/perf-bench.sh --suite thumbs,photo,input --compare ~/.pica-perf/baselines/baseline.json

# 4. Compare any two saved runs directly
python3 ./scripts/perf-compare.py ~/.pica-perf/baselines/baseline.json ~/.pica-perf/runs/<latest>/report.json
```

The canonical JPEGs come in two sets of 80, split by what grid thumbnails read
(`has_grid_preview` in `perf-corpus.sh` mirrors `internal/thumbcache`'s check): `jpeg` holds
JPEGs with an MPF preview, and `jpeg_plain` JPEGs whose only embedded image is the EXIF
thumbnail. The other tests that open a canonical JPEG folder use `jpeg`.

All outputs live under `~/.pica-perf/` (outside git) and contain anonymized corpus
labels (`jpeg_001`, `arw_001`, etc.) in shareable summaries so no personal filenames
or NAS directory names leak into reports or commits.

---

## Reference Baseline (macOS / Apple M5 Pro, SMB NAS)

Measured on the high-resolution local NAS corpus (full-res JPEGs `6.1–10.3 MB`, ARW `36–49 MB`,
CR3 `27–33 MB`, RAF `54–55 MB`; 60 Hz display; `2026-12-05`). Its `cache-cold` and
`disk-warm` rows were recorded with the system cache as the two minutes before each row
left it: a row whose files had not just been read includes their transfer
(`cache-cold | grid_open | jpeg`: 294 MB for its 40 cells, about 2.6 s of its Final Fill
on 1 GbE):

### M1. App Launch Latency
| Scenario | Cache Tier | First Viewable p50 | First Full RAW p50 | Wall p50 |
| --- | --- | ---: | ---: | ---: |
| `jpeg_nas_cold` | `nas-cold` | 585 ms | - | 619 ms |
| `jpeg_cache_cold` | `cache-cold` | 456 ms | - | 561 ms |
| `jpeg_open_a` | `cache-cold` | 421 ms | - | 469 ms |
| `raw_arw_nas_cold` | `nas-cold` | 486 ms | 1462 ms | 1527 ms |
| `raw_arw_disk_warm` | `disk-warm` | 474 ms | 475 ms | 557 ms |
| `nas_folder_346` | `cache-cold` | 503 ms | - | 577 ms |

### M2. Grid & Filmstrip Thumbnail Viewport-to-Render (Visible Cells Only)
| Tier | Surface | Format | Visible Cells | Preview p50 / p95 | Final 512px p50 / p95 | Preview Fill 95% / 100% | Final Fill 95% / 100% |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: |
| `nas-cold` | `grid_open` | `jpeg` | 24/24 | 420.0 / 570.6 ms | 420.0 / 570.6 ms | 637.9 / 639.5 ms | 637.9 / 639.5 ms |
| `nas-cold` | `grid_open` | `arw` | 24/24 | 753.9 / 1282.9 ms | 753.9 / 1282.9 ms | 1355.0 / 1355.4 ms | 1355.0 / 1355.4 ms |
| `nas-cold` | `grid_open` | `cr3` | 16/16 | 315.1 / 388.7 ms | 315.1 / 388.7 ms | 440.2 / 440.2 ms | 440.2 / 440.2 ms |
| `nas-cold` | `grid_open` | `raf` | 16/16 | 87.3 / 155.0 ms | 1170.2 / 1677.6 ms | 203.2 / 203.2 ms | 1725.8 / 1725.8 ms |
| `nas-cold` | `strip_open` | `jpeg` | 10/10 | 466.9 / 528.6 ms | 466.9 / 528.6 ms | 528.9 / 528.9 ms | 528.9 / 528.9 ms |
| `nas-cold` | `strip_open` | `arw` | 10/10 | 1349.3 / 1407.7 ms | 1349.3 / 1407.7 ms | 1408.0 / 1408.0 ms | 1408.0 / 1408.0 ms |
| `cache-cold` | `grid_open` | `jpeg` | 40/40 | 60.2 / 153.5 ms | 3107.6 / 4112.1 ms | 165.1 / 251.6 ms | 4124.1 / 4163.0 ms |
| `cache-cold` | `grid_open` | `arw` | 40/40 | 272.2 / 431.1 ms | 272.2 / 431.1 ms | 439.0 / 461.4 ms | 439.0 / 461.4 ms |
| `cache-cold` | `grid_open` | `mixed_300` | 40/40 | 76.3 / 76.7 ms | 2124.1 / 3111.2 ms | 629.5 / 630.1 ms | 3664.2 / 3677.0 ms |
| `cache-cold` | `grid_scroll` | `mixed_300` | 48/48 | 419.8 / 540.6 ms | 419.8 / 540.6 ms | 0.0 / 0.0 ms | 0.0 / 0.0 ms |
| `cache-cold` | `strip_open` | `jpeg` | 22/22 | 23.4 / 23.8 ms | 23.4 / 23.8 ms | 24.2 / 24.2 ms | 24.2 / 24.2 ms |
| `cache-cold` | `strip_scroll` | `jpeg` | 22/22 | 145.2 / 145.6 ms | 145.2 / 145.6 ms | 146.2 / 146.7 ms | 146.2 / 146.7 ms |
| `cache-cold` | `strip_open` | `arw` | 22/22 | 1120.5 / 1122.0 ms | 1120.5 / 1122.0 ms | 1122.3 / 1122.9 ms | 1122.3 / 1122.9 ms |
| `cache-cold` | `strip_scroll` | `arw` | 22/22 | 1517.6 / 1662.4 ms | 1517.6 / 1662.4 ms | 1662.8 / 1709.3 ms | 1662.8 / 1709.3 ms |
| `disk-warm` | `grid_open` | `jpeg` | 40/40 | 41.6 / 43.0 ms | 41.6 / 43.0 ms | 47.4 / 48.3 ms | 47.4 / 48.3 ms |
| `disk-warm` | `grid_open` | `arw` | 40/40 | 57.5 / 58.1 ms | 57.5 / 58.1 ms | 60.1 / 60.3 ms | 60.1 / 60.3 ms |
| `disk-warm` | `grid_open` | `mixed_300` | 40/40 | 49.3 / 49.9 ms | 49.3 / 49.9 ms | 53.2 / 53.5 ms | 53.2 / 53.5 ms |
| `disk-warm` | `grid_scroll` | `mixed_300` | 48/48 | 21.8 / 22.3 ms | 21.8 / 22.3 ms | 0.0 / 0.0 ms | 0.0 / 0.0 ms |
| `ram-hot` | `grid_reopen` | `jpeg` | 40/40 | 21.2 / 21.4 ms | 21.2 / 21.4 ms | 22.2 / 22.2 ms | 22.2 / 22.2 ms |
| `disk-warm` | `strip_open` | `jpeg` | 22/22 | 37.2 / 37.7 ms | 37.2 / 37.7 ms | 38.2 / 38.2 ms | 38.2 / 38.2 ms |
| `disk-warm` | `strip_scroll` | `jpeg` | 22/22 | 66.0 / 67.3 ms | 66.0 / 67.3 ms | 67.7 / 67.8 ms | 67.7 / 67.8 ms |
| `disk-warm` | `strip_open` | `arw` | 22/22 | 590.0 / 590.3 ms | 590.0 / 590.3 ms | 590.8 / 590.8 ms | 590.8 / 590.8 ms |
| `disk-warm` | `strip_scroll` | `arw` | 22/22 | 1021.5 / 1022.0 ms | 1021.5 / 1022.0 ms | 1022.4 / 1022.4 ms | 1022.4 / 1022.4 ms |

### M3–M4. Single Photo Viewable & Full Render
- `nas-cold` jump: JPEG `163.8 ms`, ARW `299.4 / 1387.5 ms`, CR3 `468.6 / 760.9 ms`, RAF `382.5 / 1370.6 ms`
- `disk-warm` jump: JPEG `198.9 ms`, ARW `106.6 ms`, CR3 `109.1 ms`, RAF `101.5 ms`
- `zoom_100_raw_stage2`: `2009–2309 ms`
- `grid_to_single` (`disk-warm`): JPEG `28.3 / 190.4 ms`, ARW `23.1 / 107.9 ms`

### M5–M6. Button Click & Key Press Visual Feedback
- Buttons p50: `10.3–35.1 ms` (`sidebar_toggle` `35.1 ms`, `inspector_toggle` `31.7 ms`, `filmstrip_toggle` `25.5 ms`, `rotate`/`zoom`/`next` `10.3–16.0 ms`)
- Keys p50: `9.6–33.3 ms` (`key_i_inspector` `33.3 ms`, `key_g_grid_toggle` `28.9 ms`, `key_right_left_prefetched` `10.4 ms`, `key_rotate` `9.6 ms`)

### M7–M8. Window Resize, Animation & 200-File Rapid Scroll
- Regular animations & single-photo resize: `60.0 / 60 Hz` (`0.0–2.8%` dropped frames, `3.3–25.4 ms/s` hitch)
- `resize_grid_300`: `53.1 / 60 Hz`, `22.2%` dropped frames, `150.4 ms/s` hitch, NSGo Main p95 `20.21 ms`
- 200-file rapid scroll (`grid_200` / `filmstrip_200`, 1st pass `0→200` enter-to-render percentiles):
  - `cache-cold grid_200`: `60.0 fps`, Preview `p50 499.3 / p95 635.3 / p99 668.4 ms`, Final 512px `p50 534.1 / p95 700.2 / p99 1217.8 ms`
  - `disk-warm grid_200`: `60.0 fps`, Preview & Final `p50 21.6 / p95 25.1 / p99 27.3 ms`
  - `cache-cold filmstrip_200`: `60.0 fps`, `p50 17.4 / p95 18.3 / p99 23.1 ms`
  - `disk-warm filmstrip_200`: `60.0 fps`, `p50 18.6 / p95 19.9 / p99 21.2 ms`

### M9–M12. Guardrails
- Browse JPEG: dwell `1.15 ms`, rapid tap `1.15 ms`, scrub recovery `80.8 ms`, `0%` blank frames
- NAS `ReadDir`: `paired_medium` `153 ms`, `jpeg_large` `160 ms`, `raf_medium` `1117 ms`, `cr3_large` `2385 ms`, sidebar neighbors (48 siblings) `170 ms`
- Inspector: JPEG exif `3.8 ms` / hist `60.8 ms`; ARW exif `30.2 ms` / hist `47.0 ms`
- Resources: idle CPU `0.02%`, idle mem `99 MB`, JPEG browse peak `397 MB`, RAW peak/settled `2758 / 1387 MB`, Grid 300 peak/settled `1307 MB`
