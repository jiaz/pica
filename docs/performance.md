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
> launches on, and launches once unmeasured on a folder. A hold that fetches gigabytes from
> the NAS can push the files it read first back out of the cache, open as they are, so a
> grid-to-photo step reads its photo again just before it starts. Their numbers are decoding and
> Pica's own caches, and `nas-cold` alone times the transfer. Each of these suites' JSON
> records under `system_cache` how many files and megabytes it holds and how fast it
> read them: files the system already had arrive at memory speed, the rest at the link's
> (about 110 MB/s on 1 GbE: 74 s for the 7.8 GB the thumbnail tests hold).
> A file's attributes last seconds to a minute in that cache, open or not, and listing a
> benchmark folder stats each link's target on the NAS (80 links: 221 ms once expired, 0.3 ms
> within), which a folder of the photos themselves skips. So the thumbnail tests list a folder
> just before timing its `grid_open` (`freshenFolder`).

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
| `thumb.grid.open.final_fill_ms` | Initial Grid open: time until 95% / 100% of visible viewport cells reach 512px final | `nas-cold`, `cache-cold`, `disk-warm`, `ram-hot` | p95, 100% | per row, below (warm) |
| `thumb.grid.scroll.*` | Grid scroll: per-cell latency + scroll-stop → Preview Fill / Final Fill on visible landing cells | `cache-cold`, `disk-warm` | p50, p95, 100% | ≤ 80 ms (warm) |
| `thumb.strip.open.*` | Filmstrip open: visible strip cells entering viewport → `OnLoad` + Preview/Final Fill | `nas-cold`, `cache-cold`, `disk-warm` | p50, p95, 100% | ≤ 60 ms (warm) |
| `thumb.strip.scroll.*` | Filmstrip jump/scroll: visible landing strip cells + scroll-stop → Fill | `cache-cold`, `disk-warm` | p50, p95, 100% | ≤ 60 ms (warm) |

A JPEG's grid thumbnail comes one of two ways: from its embedded MPF preview (camera JPEGs, a
few hundred KB read), or, when its only embedded image is the 160 px EXIF thumbnail (phone
photos, panoramas, edited exports), from decoding the whole file. The `cache-cold` /
`disk-warm` `grid_open` rows time each on its own set: `jpeg` (MPF preview) and `jpeg_plain`
(EXIF thumbnail only).

Each warm `grid_open` row has its own Final Fill target (100% of the 40 visible cells at
1440×900). The floor is the time to build those 40 thumbnails with the files already in memory,
four at a time as the viewer does (`TestGridThumbsOnVolume`'s second build, `2026-12-05`); the
target adds up to about 100 ms for opening the folder and mounting the grid:

| Tier | Format | Where the 512 px thumbnail comes from | Floor | Final Fill target |
| --- | --- | --- | ---: | ---: |
| `cache-cold` | `jpeg` | MPF preview | 108 ms | ≤ 150 ms |
| `cache-cold` | `arw` | embedded preview | 91 ms | ≤ 150 ms |
| `cache-cold` | `jpeg_plain` | whole-file decode | 416 ms | ≤ 500 ms |
| `cache-cold` | `mixed_300` | whole-file decode (38 cells), MPF preview (2) | 401 ms | ≤ 500 ms |
| `disk-warm` | all four | Pica's disk cache | - | ≤ 100 ms |
| `ram-hot` | `jpeg` (`grid_reopen`) | in memory | - | ≤ 50 ms |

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
| `photo.raw_profile_switch.*` | Pick a RAW camera profile in the **Profile** dropdown (`P`), open for 0.7 s first, which readies the photo | ARW | `cache-cold` (GPU re-render from the held decode), `disk-warm` (master hit) |
| `photo.raw_lens_toggle.*` | Toggle RAW lens correction on/off | ARW | `cache-cold` (GPU re-render) |
| `photo.zoom_100_refine.*` | Press `1` (100% zoom) on settled RAW → Stage 2 full demosaic | ARW | `cache-cold`, `disk-warm` |
| `photo.grid_to_single.*` | Press `Enter` in Grid → placeholder (`viewable`) → full photo (`full`) | JPEG, ARW | `disk-warm` |

### M5. Button Click Visual Feedback Latency (`input.button.*`)
Time from injecting a native macOS pointer press on a visible button (`t0`) until the
first `CADisplayLink` display frame *after* the reactive commit has been applied to
AppKit / Core Animation (`t_frame - t0`), with zero `settle()` padding. The probe asks
for that frame from the pass after the one that changes the state: a frame asked for
in that pass can come from a frame message already queued in it, before the change is
committed, as a click's several events often queue one. Results before this was so
(the reference baseline below among them) read buttons up to a frame too fast, some
at under a millisecond from the change to the frame.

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
On the canonical JPEG folder, which earlier suites leave in the system cache; the same on
large folders never read is the stress suite's (below).
- `browse.dwell_step_ms` (p50/p95): Stepping every 1500 ms (validates directional prefetch).
- `browse.rapid_tap_ms` (p50/p95): Stepping every 200 ms.
- `browse.scrub_recovery_ms`: Holding `→` at 80 ms/step across 10 photos, then landing on the final photo → time to viewable & full render.
- `browse.blank_frame_pct`: Percentage of navigation steps that reveal an empty/blank stage (**target: 0%**).
- With the filmstrip open, photos are decoded ahead only once its cells in view have their
  thumbnails, so a step after a short pause might land on a photo not decoded yet.
  `TestStripSteppingSpeedOnMac` (`strip_step_speed_darwin_test.go`) checks it on photos never
  read: `PICA_STRIP_STEP=<dir>:<index>` names a folder on the NAS and where to start (a place no
  run before it read), and it steps after 400, 800 and 1500 ms on each photo, timing each step to
  its photo on screen and counting those decoded ahead (`PICA_STRIP_STEP_OUT` names a file a
  line of JSON is appended to). On 5–12 MB JPEGs never read, 23 or 24 of 24 steps land on a photo
  decoded ahead, in about 1 ms, as before this rule.

### M10. NAS Folder Open & Sidebar Listing (`folder.*`)
- `folder.read_nas_ms`: Direct `folder.Read` + natural sort + RAW+JPEG pairing on real NAS directories (medium ~180 files, paired ~346 files, large ~730–840 files).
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

### Stress: large folders never read, a hurried user (`S.*`, `--suite stress`)
`TestPerfBenchStressOnMac` (`perf_stress_darwin_test.go`) does what someone in a hurry does on
large NAS folders nothing has read yet: Pica's caches start empty, the files are not held in the
system cache, and each run starts at another place in the folders (by its cold epoch), within
their first 70% (the fling lands at a folder's end). Its folders are the manifest's `stress`
section, which `scripts/perf-stress-corpus.py` writes: a 5,000-file folder of copies of camera
photos (every sixth a RAW: ARW, CR3 or RAF; the rest JPEGs) beside the library on the same share,
a real 700-file RAW folder (`raw`), and the folder whose dated subfolders the hops cross. Without
it, the suite takes the largest real folders in `nas_folders`.

| Scenario | What it does | Metrics |
| --- | --- | --- |
| `S.large_open.<large\|raw>` | Opens the folder in the grid | `listed_ms`, every visible cell showing (`preview_fill_100_ms`) and sharp (`final_fill_100_ms`) |
| `S.fling.large` | Flings the grid from the top to the folder's end in 1.5 s, easing out | frame pacing, landing cells showing and sharp after it stops |
| `S.hold_scrub.<large\|raw>` | Holds `→` (a step every 33 ms, macOS's fastest key repeat) for 60 photos, filmstrip shown | share of steps whose photo showed before the next one (`in_time_pct`), what the stage showed each frame (`stage_own/thumbnail/stale/blank_pct`), the last photo viewable and full after letting go, photos loaded after the user had passed them (`full_loads_behind`) |
| `S.tap.<large\|raw>` | Taps `→` every 150 ms for 20 photos | the same |
| `S.folder_hop.<grid\|single>` | Opens six sibling folders 150 ms apart, as clicks in the sidebar do | the last one listed, its visible cells (grid) or first photo or clip (single, a clip once its player opens); thumbnails and photos of folders already left landing after the last click (`stale_*_loads`) |
| `S.view_toggle` | Switches grid, filmstrip and Inspector 16 times, 150 ms apart, while the folder loads | frame pacing, the longest frame, the photo after |
| `S.priority.<case>.<large\|raw>` | `grid_enter_busy`: Enter on a cell 100 ms after scrolling the grid somewhere new; `strip_end_busy`: to the folder's end with the filmstrip just shown | the photo viewable and full while thumbnails compete with it |

The `large` folder's landings are JPEGs (a RAW is skipped), so its targets hold whichever photo
an epoch lands on. Beside each `listed_ms`, `read_ms` (reported, not scored) is how much of it
reading the folder's listing took, so a slow listing shows whether the NAS or Pica held it.

---

## Before a Release

`./scripts/release-perf.sh` runs every suite twice (each metric is the median of the two),
scores them against `scripts/perf-targets.json` and the last accepted release, and prints a
scorecard: the targets missed, most over first, metrics not measured (a suite that failed or
changed its names fails the check too), and metrics worse than the baseline by 15% and 5 units
or more. Exit status 0 means every target is met.

```sh
# the test Mac (an ssh alias), from any Mac: copies the tree there, runs it from its Terminal
# (which holds the screen grants), copies the runs back and scores them here
./scripts/release-perf.sh --remote test-mac

# on this Mac: leave the keyboard and mouse alone for the ~40 minutes it takes
./scripts/release-perf.sh

# a part of it while optimizing, against the last release (the other suites' targets are
# counted, not failed; a baseline can't be accepted from it)
./scripts/release-perf.sh --remote test-mac --suite stress,photo --repeat 1

# once the scorecard is good: make it the next release's comparison
./scripts/release-perf.sh accept v0.2.0
```

Before it starts it checks that the screen is unlocked, no other Pica runs, Low Power Mode is
off and the NAS is mounted, and waits up to 10 minutes for the load average to drop below 30%
of the cores and for a CI job on the Mac to end (the test Mac can be a CI runner too); the scorecard notes
any CI job that ran during the runs. `caffeinate` keeps the display awake meanwhile.
Scorecards are under `~/.pica-perf/releases/<id>/gate.md`, accepted baselines under
`~/.pica-perf/baselines/release-<version>.json`; a baseline from another kind of Mac is shown but
not counted as regressions. The targets' `source` says where each comes from:
`docs/requirements.md`, this document, or `proposed` (set with the check, to be confirmed).

`./scripts/perf-gate.py --out <dir> <report.json>...` scores runs without running anything.
The remote Mac needs, once: the NAS share mounted with its password in its keychain, and
`~/.pica-perf/corpus.json` and `sets/` (copied there by `--remote` each time).

---

## Standard Local NAS Corpus (Never Shared to GitHub)

Personal photos and NAS paths are **never committed** to this repository. To ensure realistic,
high-resolution camera workloads (never tiny web exports or phone thumbnails), `perf-corpus.sh`
filters every corpus pool by minimum file size (`JPEG ≥ 6 MB`, `ARW ≥ 20 MB`, `CR3 ≥ 20 MB`,
`RAF ≥ 35 MB`) and builds 80-file canonical JPEG/ARW sets, 200/300-file mixed grid/scroll sets,
and 8 completely disjoint NAS cold epochs. Each epoch's 24 `grid_jpeg` files have an MPF preview,
so `nas-cold | grid_open | jpeg` times the same thumbnail path in every epoch. Instead:

```sh
# 1. Build (or refresh) the local standard corpus manifest under ~/.pica-perf/corpus.json
./scripts/perf-corpus.sh --nas-root /path/to/nas/photos

# 2. Run the full baseline benchmark suite (outputs JSON + Markdown under ~/.pica-perf/runs/)
./scripts/perf-bench.sh --save-baseline baseline

# 3. Run targeted suites during an optimization loop and compare against baseline
./scripts/perf-bench.sh --suite thumbs,photo,input --compare ~/.pica-perf/baselines/baseline.json

# 4. Compare any two saved runs directly
python3 ./scripts/perf-compare.py ~/.pica-perf/baselines/baseline.json ~/.pica-perf/runs/<latest>/report.json

# 5. Build the stress suite's 5,000-file folder beside the library (about 68 GB; resumable)
./scripts/perf-stress-corpus.py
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

Measured on the high-resolution local NAS corpus (JPEGs `6.7–10.8 MB` with an MPF preview and
`6.3–14.5 MB` without, ARW `37.9–51.3 MB`, CR3 `28.6–33.2 MB`, RAF `56.3–57.5 MB`; 1 GbE; 60 Hz
display; `2026-12-05`, run `20261206-045913`, saved as `~/.pica-perf/baselines/baseline.json`).
Its `cache-cold` and `disk-warm` tests held their files in the system cache.
Two more `--suite thumbs` runs on the same code, a minute and two hours later (`20261206-050850`,
`20261206-071512`), kept every `cache-cold` row free of the NAS transfer. Their 100% Final Fill
across the three runs: `grid_open` `jpeg` 236–264 ms and `arw` 248–263 ms; `jpeg_plain` 675–872 ms
and `mixed_300` 704–977 ms, whose cells decode whole files; `strip_open` 20–52 ms; `strip_scroll`
`arw` 1065–1566 ms. `nas-cold` rows read a different cold epoch each run (7, 0 and 1 here):
`grid_open` `jpeg` took 207, 712 and 561 ms.

### M1. App Launch Latency
| Scenario | Cache Tier | First Viewable p50 | First Full RAW p50 | Wall p50 |
| --- | --- | ---: | ---: | ---: |
| `jpeg_nas_cold` | `nas-cold` | 537 ms | - | 557 ms |
| `jpeg_cache_cold` | `cache-cold` | 461 ms | - | 526 ms |
| `jpeg_open_a` | `cache-cold` | 381 ms | - | 467 ms |
| `raw_arw_nas_cold` | `nas-cold` | 473 ms | 1410 ms | 1488 ms |
| `raw_arw_disk_warm` | `disk-warm` | 444 ms | 502 ms | 654 ms |
| `nas_folder_346` | `cache-cold` | 602 ms | - | 698 ms |

### M2. Grid & Filmstrip Thumbnail Viewport-to-Render (Visible Cells Only)
| Tier | Surface | Format | Visible Cells | Preview p50 / p95 | Final 512px p50 / p95 | Preview Fill 95% / 100% | Final Fill 95% / 100% |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: |
| `nas-cold` | `grid_open` | `jpeg` | 24/24 | 90.8 / 136.8 ms | 90.8 / 136.8 ms | 206.4 / 207.4 ms | 206.4 / 207.4 ms |
| `nas-cold` | `grid_open` | `arw` | 24/24 | 491.6 / 803.5 ms | 491.6 / 803.5 ms | 866.5 / 867.6 ms | 866.5 / 867.6 ms |
| `nas-cold` | `grid_open` | `cr3` | 16/16 | 239.2 / 418.5 ms | 239.2 / 418.5 ms | 484.1 / 484.1 ms | 484.1 / 484.1 ms |
| `nas-cold` | `grid_open` | `raf` | 16/16 | 85.3 / 153.3 ms | 732.3 / 1267.0 ms | 220.2 / 220.2 ms | 1333.9 / 1333.9 ms |
| `nas-cold` | `strip_open` | `jpeg` | 10/10 | 151.8 / 206.2 ms | 151.8 / 206.2 ms | 206.6 / 206.6 ms | 206.6 / 206.6 ms |
| `nas-cold` | `strip_open` | `arw` | 10/10 | 1331.2 / 1350.7 ms | 1331.2 / 1350.7 ms | 1351.0 / 1351.0 ms | 1351.0 / 1351.0 ms |
| `cache-cold` | `grid_open` | `jpeg` | 40/40 | 41.2 / 50.4 ms | 41.2 / 50.4 ms | 235.2 / 236.1 ms | 235.2 / 236.1 ms |
| `cache-cold` | `grid_open` | `jpeg_plain` | 40/40 | 34.2 / 34.5 ms | 310.9 / 462.6 ms | 418.5 / 419.0 ms | 847.1 / 872.2 ms |
| `cache-cold` | `grid_open` | `arw` | 40/40 | 43.1 / 44.4 ms | 43.1 / 44.4 ms | 247.9 / 248.0 ms | 247.9 / 248.0 ms |
| `cache-cold` | `grid_open` | `mixed_300` | 40/40 | 38.3 / 38.7 ms | 303.2 / 468.0 ms | 461.0 / 461.6 ms | 890.4 / 897.5 ms |
| `cache-cold` | `grid_scroll` | `mixed_300` | 48/48 | 37.2 / 67.0 ms | 37.2 / 67.0 ms | 0.0 / 0.0 ms | 0.0 / 0.0 ms |
| `cache-cold` | `strip_open` | `jpeg` | 22/22 | 21.5 / 21.8 ms | 21.5 / 21.8 ms | 22.3 / 22.4 ms | 22.3 / 22.4 ms |
| `cache-cold` | `strip_scroll` | `jpeg` | 22/22 | 13.6 / 14.2 ms | 13.6 / 14.2 ms | 14.9 / 15.0 ms | 14.9 / 15.0 ms |
| `cache-cold` | `strip_open` | `arw` | 22/22 | 22.3 / 22.8 ms | 22.3 / 22.8 ms | 23.1 / 52.2 ms | 23.1 / 52.2 ms |
| `cache-cold` | `strip_scroll` | `arw` | 22/22 | 1300.3 / 1462.6 ms | 1300.3 / 1462.6 ms | 1463.1 / 1482.2 ms | 1463.1 / 1482.2 ms |
| `disk-warm` | `grid_open` | `jpeg` | 40/40 | 44.5 / 45.7 ms | 44.5 / 45.7 ms | 238.9 / 239.1 ms | 238.9 / 239.1 ms |
| `disk-warm` | `grid_open` | `jpeg_plain` | 40/40 | 41.2 / 42.2 ms | 41.2 / 42.2 ms | 260.5 / 260.5 ms | 260.5 / 260.5 ms |
| `disk-warm` | `grid_open` | `arw` | 40/40 | 42.1 / 42.8 ms | 42.1 / 42.8 ms | 256.0 / 256.2 ms | 256.0 / 256.2 ms |
| `disk-warm` | `grid_open` | `mixed_300` | 40/40 | 39.1 / 39.9 ms | 39.1 / 39.9 ms | 189.1 / 189.4 ms | 189.1 / 189.4 ms |
| `disk-warm` | `grid_scroll` | `mixed_300` | 48/48 | 34.0 / 40.0 ms | 34.0 / 40.0 ms | 0.0 / 0.0 ms | 0.0 / 0.0 ms |
| `ram-hot` | `grid_reopen` | `jpeg` | 40/40 | 16.6 / 17.3 ms | 16.6 / 17.3 ms | 17.9 / 18.1 ms | 17.9 / 18.1 ms |
| `disk-warm` | `strip_open` | `jpeg` | 22/22 | 18.8 / 18.9 ms | 18.8 / 18.9 ms | 19.3 / 19.3 ms | 19.3 / 19.3 ms |
| `disk-warm` | `strip_scroll` | `jpeg` | 22/22 | 18.2 / 18.7 ms | 18.2 / 18.7 ms | 20.2 / 20.2 ms | 20.2 / 20.2 ms |
| `disk-warm` | `strip_open` | `arw` | 22/22 | 17.7 / 46.5 ms | 17.7 / 46.5 ms | 46.7 / 48.8 ms | 46.7 / 48.8 ms |
| `disk-warm` | `strip_scroll` | `arw` | 22/22 | 12.9 / 13.3 ms | 12.9 / 13.3 ms | 13.7 / 14.1 ms | 13.7 / 14.1 ms |

### M3–M4. Single Photo Viewable & Full Render
- `nas-cold` jump: JPEG `268.1 ms`, ARW `335.0 / 1291.2 ms`, CR3 `478.6 / 729.9 ms`, RAF `365.4 / 1316.5 ms`
- `cache-cold` jump: JPEG `59.8 ms`, ARW `66.3 / 607.8 ms`, CR3 `45.9 / 338.2 ms`, RAF `296.6 / 1254.0 ms`
- `disk-warm` jump: JPEG `59.2 ms`, ARW `105.5 ms`, CR3 `105.4 ms`, RAF `220.3 ms`
- `zoom_100_raw_stage2`: `1781 ms` (`cache-cold`), `1846 ms` (`disk-warm`)
- `grid_to_single` (`disk-warm`): JPEG `23.9 / 73.7 ms`, ARW `27.8 / 114.1 ms`

### M5–M6. Button Click & Key Press Visual Feedback
- Buttons p50: `11.8–33.5 ms` (`inspector_toggle` `33.5 ms`, `filmstrip_toggle` `33.4 ms`, `sidebar_toggle` `28.1 ms`, `grid_photo_switch` `25.3 ms`, `rotate`/`zoom`/`next`/section collapse `11.8–13.8 ms`)
- Keys p50: `6.7–28.5 ms` (`key_g_grid_toggle` `28.5 ms`, `key_i_inspector` `26.6 ms`, `key_t_filmstrip` `20.8 ms`, `key_b_sidebar` `19.0 ms`, `key_right_left_prefetched` `11.4 ms`, `key_rotate` `10.2 ms`, `key_zoom_1_0` `6.7 ms`)

### M7–M8. Window Resize, Animation & 200-File Rapid Scroll
- Regular animations & single-photo resize: `59.9–60.0 / 60 Hz` (`0.0–4.3%` dropped frames, `4.6–32.6 ms/s` hitch)
- `resize_grid_300`: `60.0 / 60 Hz`, `5.4%` dropped frames, `19.8 ms/s` hitch, NSGo Main p95 `11.29 ms`
- 200-file rapid scroll (`grid_200` / `filmstrip_200`, 1st pass `0→200` enter-to-render percentiles):
  - `cache-cold grid_200`: `60.0 fps`, Preview `p50 19.9 / p95 23.3 / p99 23.4 ms`, Final 512px `p50 19.5 / p95 20.9 / p99 21.0 ms`
  - `disk-warm grid_200`: `60.0 fps`, Preview & Final `p50 21.8 / p95 24.0 / p99 25.6 ms`
  - `cache-cold filmstrip_200`: `60.0 fps`, `p50 18.8 / p95 19.9 / p99 20.4 ms`
  - `disk-warm filmstrip_200`: `60.0 fps`, `p50 18.3 / p95 20.0 / p99 24.8 ms`

### M9–M12. Guardrails
- Browse JPEG: dwell `1.3 ms`, rapid tap `1.25 ms`, scrub recovery `82.0 ms`, `0%` blank frames
- NAS `ReadDir`: `paired_medium` `93 ms`, `jpeg_large` `160 ms`, `paired_alt` `271 ms`, `raf_medium` `1594 ms`, `cr3_large` `2399 ms`, sidebar neighbors (48 siblings) `167 ms`
- Inspector: JPEG exif `5.5 ms` / hist `39.3 ms`; ARW exif `47.0 ms` / hist `44.6 ms`
- Resources: idle CPU `0.03%`, idle mem `107 MB`, JPEG browse peak `446 MB`, RAW peak/settled `2824 / 1411 MB`, Grid 300 peak/settled `1450 MB`
