# AGENTS.md

Pica is a small, fast native photo viewer written in Go with [NSGo](https://github.com/nsgo-dev/nsgo):
Go runs the logic, the reactive graph and layout, and each platform draws with its own views.
**[docs/requirements.md](docs/requirements.md) is what it must do and how fast**; read it before
changing behavior, and change it in the same PR when a decision changes.
**[docs/manual/](docs/manual/README.md) is Pica's user manual** (written in static-site-friendly
Markdown for the official website); update the relevant chapter—and add or refresh visual assets in
`docs/manual/images/` when user-visible behavior changes—in the same PR for every new user-facing
feature or notable optimization.

## Platforms

**Pica is built for macOS only, for now.** Windows and Linux only have to compile: CI vets them
(`go tool nsgo check -target macos_arm64,windows_x64,linux_x64`), and that is all. Don't test them,
run them, or build features or fixes for them; keep platform-specific code behind build tags so
they keep compiling.

## NSGo

- NSGo is early and its API changes between releases. The version is pinned in `go.mod` (the
  `require` and the `tool` lines). Read the pinned source, not memory or `main`'s docs, before using
  an API: `go list -m -f '{{.Dir}}' github.com/nsgo-dev/nsgo` holds `docs/public/en`,
  `docs/architecture` (how each backend does it), `examples/` and `skills/nsgo/SKILL.md`.
- When a bug's root cause lives in NSGo itself (and isn't already fixed on `nsgo-dev/nsgo` `main`),
  use a soft-fork patch-queue workflow on `https://github.com/jiaz/nsgo`: keep `main` as a clean
  mirror of upstream, make each general fix on its own branch off `main` and open a PR upstream to
  `nsgo-dev/nsgo`, stack pending PR commits onto a `pica` integration branch (rebased onto `main`
  as upstream moves), and temporarily point Pica's `go.mod` at that commit via a commented
  `replace github.com/nsgo-dev/nsgo => github.com/jiaz/nsgo <pseudo-version>` so Pica isn't blocked
  by upstream review; drop the `replace` once upstream merges and Pica upgrades.
- Every upstream PR to `nsgo-dev/nsgo` must follow its `.github/pull_request_template.md` and
  include a valid `<!-- local-ci -->` block under `## Verification` (`head` matching the pushed
  head SHA, `base` SHA, `commands` with exit codes written as `→ 0`, `result`, and `not covered`
  with no leftover placeholder text); update `head` and `commands` in the PR body after every push
  so `pr-triage.yml` labels it `local-ci-pass` instead of `local-ci-skipped`.
- Run everything through the tool, never `go build`, `go vet`, `go test` or `go run` directly: it
  generates the catalogs and vets every target's build tags.
- **No cgo and no hand-written C.** Reach system APIs through NSGo's services first, then purego or
  `syscall`. NSGo rejects app packages with cgo files.
- On macOS, NSGo decodes images with ImageIO at the size the image view shows them
  (`internal/platform/apple/image.go`), and decodes again when the view grows past 1.25 times that
  or shrinks to 0.75 times it (a decoded source only, not drawn pixels).
  Pica relies on it: a photo's view mounts at once, hidden, at the stage's size (its fitted size),
  so decoding starts without first reading its size; its load reports its upright pixel size, which
  lays it out, and it shows then. Fitting decodes small and fast, and zooming in makes it sharp.
  Windows and Linux decode in Go (JPEG, PNG, GIF, WebP, SVG).
- NSGo hands ImageIO a file's bytes without its type, so ImageIO reads the TIFF-based camera RAW
  formats (NEF, ARW, CR2, …) as plain TIFF: a thumbnail, or nothing. Pica shows RAW files
  immediately via their embedded JPEG preview (`internal/rawpreview`, `sources.go`), and then
  progressively upgrades the settled photo via `internal/rawengine` + `raw.go` (wrapping
  `rawmakase-core` in `native/pica-raw-ffi` as a prebuilt `libpica_raw` shared library loaded via
  `purego` and `nsgo-natives.yaml`, with no cgo).
- NSGo matches a key binding by the character the current keyboard layout types for the key
  (`keyName` in `internal/platform/macos/macos.go`), so punctuation can differ by layout: Pinyin's
  types `【` and `】` for `[` and `]`. Bind such layouts' characters too, and check a new punctuation
  key in a real window (`nsgo test -target macos`), where headless tests can't tell.
- Every user-visible word lives in `locales/` (ICU MessageFormat YAML) and is reached through the
  generated functions, never a string literal.

## Layout

- `app.go`: `main` and the root view. Beside it in package `main`: `viewer.go` (opening, the folder,
  the stage, decoding ahead), `zoom.go` (zoom and pan gestures), `actions.go` (rotate, full screen,
  Trash, reveal, copy), `info.go` (the info panel; a clip's rows from `internal/clipinfo`), `thumbs.go` (filmstrip and grid), `folders.go`
  (folder sidebar and parent/sibling/subfolder navigation), `titlebar.go` (Windows 11 title bar and
  system menu button), `settings.go` (Settings window and startup folder), `toolbar.go` (floating
  HUD pills and menus), `window.go` (the window's frame between runs), `devices.go` (camera cards
  in the sidebar's Devices section and the stage card-detected pill: watching volumes, counting
  tiles off the main thread, opening and ejecting a card; the row and the pill during and after an
  import come from `import_follow.go`), tested headless in `devices_test.go`.
- `panels.go`: the folder sidebar, the inspector and the filmstrip sliding in and out as they are
  toggled: each mounts in a slot of no size that clips it, which opens at the next frame and closes
  under `AnimateLayout`, the content pinned to the slot's inner edge; anything other than a toggle
  shows or hides them at once. Closed, a panel's content stays built, hidden (`VisibilityHidden`),
  so opening it again shows the views it has: the filmstrip only for the folder it showed (`keep`),
  and the inspector holding the photo it showed (`mark`, `viewer.inspected`), so neither follows a
  step unseen; shown again unchanged, it slides in the same commit, and otherwise catches up in the
  slot of no size first. What a panel loads (EXIF, histograms, folder listings) waits on its
  shown flag (`infoShown`, `sidebarShown`), not on its views being built. `panels_test.go` follows the slides headless frame by frame
  (`ManualFrames`, `ShownFrame`); `panels_darwin_test.go` has `TestPanelsToggleOnMac` (each panel
  in a real window), which `./scripts/panel-evidence.sh` records at 60 fps, on a git ref with
  `--ref` for the before.
- The macOS window's chrome: `folders.go` holds the Liquid Glass surface of the folder sidebar and
  the Inspector (`panelGlass`, over `panelBehind`), the top bar (`topDragBar`, `topBarTint`) and the
  one sidebar toggle sliding between the window controls and the open sidebar
  (`sidebarToggleBar`); `app.go` lets AppKit draw them in their inactive look while the window is
  in the back (`nsgo.WindowNativeInactiveAppearance`). A capture of the app's own window leaves out
  what is behind it, which the glass shows: `./scripts/screen-shots.sh` runs an evidence test in a
  real window and takes its shots off the screen with `screencapture` (`saveWindowShot` in
  `top_toolbar_evidence_darwin_test.go`, with the app in front: `activateTestApp` in
  `panels_darwin_test.go`, which the panel recording uses too), on a git ref with `--ref` for the
  before.
  `TestTopToolbarEvidenceOnMac` saves the top bar with each mix of panels, in the grid and over a
  zoomed photo; `TestManualSidebarGridOnMac` saves the manual's sidebar picture from
  `.nsgo/manual-photos`. `TestNavigationScrollingOnMac` (`sidebar_scroll_evidence_darwin_test.go`)
  scrolls 150 folders in the Navigation list up and down with trackpad gestures in a real window,
  which `./scripts/nav-scroll-evidence.sh` records at 60 fps, on a git ref with `--ref` for the
  before: a capture in the test commits the list's offset first, so only a recording shows the
  frames while it moves.
- The Import window, a second window (`desktop.OpenWindow`, key `import`) opened from File › Import…
  or a card's row: `import.go` (its state: the source and its popup's folders, reading off the main
  thread with `importer.Scan`, what is listed (`pick.Filter` over the plan), the ticks
  (`pick.Marks`, `DefaultMarks` on a read's first plan) and the highlight (`pick.Highlight` by main
  file), Quick Look; the hooks `importScan`, `quickLook` and `closeImportWindow`, the last since a
  headless second window records a close and stays open), `import_view.go` (the window: the
  sidebar's From section, the pane's messages, the bottom bar; the state lives in a scope of the
  viewer's own, `viewer.imp`, kept while an import runs or its result shows with the window closed),
  `import_to.go` (the sidebar's To section: the Photos and Videos folders, the layout and the room
  left; the import history, loaded once off the main thread; and `importer.Plan` run off the main
  thread after each read and each change of destination or layout, a newer plan cancelling one in
  flight; the hooks `importPlan`, `importHistoryPath`, `importToday` and `importFreeBytes`),
  `import_banner.go` (the banner at the top of To: a destination's volume not mounted, or less room
  on a volume than the import set needs; Import off while it stands; a plan again when a volume comes
  back), `import_pick.go` (the filter bar, the Failed chip, the tiles' boxes, the nothing-new state
  and the bottom bar's summary of `pick.ImportSet`), `import_run.go` (the Options section; Import and
  Cancel; the run:
  `importer.Run` off the main thread on the import set, its progress events taken on the main thread
  a post at a time into `runProg`, the tiles' marks and the days' texts, `KeepAwake` while it runs,
  Stop; `runPhase` idle, running, stopping or ended; the result in `outcome`, Show Photos, the
  eject; the failed items as a `pick.Filter` facet and Try Again on just their files, and why each
  failed (`importFailReason`) in its mark's tooltip and the tile's accessible description; the hook
  `importRun`), `import_browser.go` (the browser: day-header and tile rows in a
  `core.List` with sticky headers, the day and tile boxes, the tiles, their thumbnails and keys)
  and `import_follow.go` (the main window following a run: `viewer.importing`, which the card's row
  in Devices shows as a count and a ring in place of Import and Eject, a click bringing the window
  back and eject refused; the finish pill in the card pill's place when a run ends with the window
  closed; the quit question, `desktop.OnQuitRequest`, and stopping the run on a forced quit).
  `import_test.go`, `import_to_test.go`, `import_pick_test.go`, `import_banner_test.go`,
  `import_run_test.go` (an import held by the test: its marks, progress, Stop, endings, result,
  eject, failures and Try Again, closing and opening during it), `import_follow_test.go` (the
  failure reasons, the card's row during and after a run, the pill for each ending, the quit
  question and its answers), `import_show_test.go` (where Show and the pill's Shows land: videos
  with the photos, in a folder of their own, a card of clips only) and `import_thumbs_test.go`
  (thumbnails carried to the copies, and an import going on when they can't be) test it headless
  on fake volumes; `import_show_darwin_test.go` has `TestShowAfterImportingClipsOnMac` (those three
  imports from fake cards in a real window, through Show to the newest clip playing; with
  `PICA_EVIDENCE_DIR` it records each);
  `import_follow_darwin_test.go` has `TestImportFollowedFromTheMainWindowOnMac` (an import from a
  fake card with the window closed: the row counting, the quit question kept, the pill and Show;
  with `PICA_EVIDENCE_DIR` it records them);
  `import_run_darwin_test.go` has `TestImportFromCardOnMac` (a fake card's mount to verified copies
  on disk, the eject and Show Photos; with `PICA_EVIDENCE_DIR` it slows the import to record it);
  `import_banner_darwin_test.go` has `TestImportFailuresOnMac` (both banners, two photos failing,
  the Failed chip and Try Again, then the eject; with `PICA_EVIDENCE_DIR` it records them); `import_darwin_test.go` has `TestImportWindowOnMac` (a fake
  card in a real window: thumbnails, a pinned header, highlighting, Quick Look, where days land;
  with `PICA_EVIDENCE_DIR` it records the PR evidence), `TestImportPickingOnMac` (ticking by a day's
  box, a highlighted range's box and Space, a kind turned off, All and nothing new; with
  `PICA_EVIDENCE_DIR` it records their evidence), and `TestImportReadingSpeedOnMac`,
  `TestImportPlanningSpeedOnMac` and `TestImportScrollingOnMac` (the reading, planning and scrolling
  targets, skipped with `-short`; `PICA_IMPORT_PERF_OUT` names a file their measurements are
  appended to, since target runs don't print logs). `onImportListed` and `onImportPlanned`
  (`perf_hooks.go`) report the browser first showing rows after each read and each plan landing.
- `clip.go`: a folder's video clips on the stage (macOS): the current clip's `core.Video`
  (AVFoundation), opening paused on its first frame and showing once it can, the photo before it
  showing meanwhile; Pica's own HUD controls in place of zoom and rotate (Play/Pause, elapsed time,
  the scrubber, length, Mute); the can't-play message with Open in Default App; leaving a clip
  unmounts its player. `clip_test.go` tests it headless; `clip_darwin_test.go` has
  `TestClipPlaybackOnMac` (every kind of clip `./scripts/gen-clips.sh` writes, in a real window:
  first frames, play, pause, scrub, mute, the end, replay, stepping away, can't-play; skips unless
  `PICA_CLIPS` names a folder of them; `PICA_CLIP_PERF_OUT` names a file its timings are appended
  to), `TestClipOnCardOnMac` and `TestEjectingACardWhileItsClipPlaysOnMac` (a fake card's clip);
  `clip_info_darwin_test.go` has `TestClipBarAndInfoOnMac` (the scrubber at two window widths and
  the info panel on a clip, `PICA_CLIPS`; with `PICA_EVIDENCE_DIR` it saves them).
  Clips' tiles in the grid and filmstrip (`thumbs.go`: `clipMarks`, the play mark and the length or
  size from `sources.clipBadge`; `sources.go`: `clipJob`, `thumbcache.Clip` on the thumbnail
  workers) are tested headless in `clip_test.go`; `clip_thumbs_darwin_test.go` has
  `TestClipThumbnailsOnMac` (`PICA_CLIPS` in the grid and filmstrip of a real window: frames,
  placeholders, badges, Finder's order by `localizedStandardCompare:`; with `PICA_EVIDENCE_DIR` it
  saves both) and `TestGridScrollingWithClipsOnMac` (2,000 photos and 100 clips, cold and warm,
  skipped with `-short`; `PICA_CLIP_PERF_OUT`).
  `./scripts/clip-evidence.sh` records `TestClipPlaybackOnMac` with sound on the host
  (`PICA_CLIP_RECORD`, `scripts/record-window.swift`; the Tart VM has no sound card) and times
  each first frame on screen from the recording (`scripts/clip-first-frames.py`): a capture of
  the window lags the player's layer, so a test can't time it.
- `internal/cardwatch`: the volumes under `/Volumes`, now and after every mount and unmount (kernel
  `EVFILT_FS` events, no timer), which of them are camera cards (local exFAT/FAT with `DCIM` at the
  root, shown in Finder: the tests' fake cards are attached hidden, so a Pica open on a CI runner or
  a dev Mac doesn't list them; `cardwatch.HiddenCards`, which the tests' `TestMain` turns on, lets
  tests see them), and ejecting one with `diskutil`; other targets report none. Its darwin test
  attaches a disk image from `./scripts/fake-card.sh`; `TestCardDevicesOnMac` and `TestCardPillOnMac`
  (`devices_darwin_test.go`) mount one in a real window to verify the sidebar row, the stage pill
  and Import… action, browsing and ejecting.
- `internal/fakecard`: the darwin tests' camera cards. `Create` builds one with
  `./scripts/fake-card.sh`; `Attach` attaches it hidden from Finder and, when the test ends,
  detaches it (the script tries again while the volume is busy, then forces it) and fails the test
  if it is still attached, since a card left over shows in the Mac's Pica and makes the next card
  `UNTITLED 1`. Every test that attaches a card goes through it. Its own tests are
  `fakecard_darwin_test.go` in package main, run with `-target macos` apart from the headless
  tests, whose timing a card's disk work beside them upsets on CI: `TestBusyCardIsDetachedOnMac`
  holds a card's volume busy and sees it detached, and `TestCardLeftAttachedIsAnErrorOnMac` sees a
  detach that does nothing reported.
- `internal/folder`: the photos and clips in a folder, in Finder's order, the formats each platform
  shows (`ListedExtensions`, what File › Open offers), and `IsVideo`, the one list of clip kinds (the
  importer's video kinds too).
- `internal/clipinfo`: a clip's length, upright pixel size and zoned recording date, read with
  AVFoundation through purego (the info panel's rows); other targets read nothing.
  `TestReadsClipsWithAVFoundation` reads `PICA_CLIPS`.
- `internal/importer`: scans camera cards and folders into grouped photo/video items (with sidecars,
  fingerprints, EXIF wall-clock days, and MP4/MOV lengths), counts tiles from directory listings
  only (`Count`), plans dated non-overwriting targets,
  copies and verifies files (`F_NOCACHE` on darwin), and appends to the import history.
  `TestImportSpeedOnVolume` (`speed_darwin_test.go`) times scan and copy against `cp -p` when
  `PICA_IMPORT_BENCH=<source dir>:<dest dir>` is set.
- `internal/pick`: pure import-browser selection model (`Marks` keyed by main-file fingerprint,
  pluggable `Facet`/`Filter` with cross-facet counts, `ImportSet`, `GroupByDay`, and generic grid
  multi-select `Highlight[T]`).
- `internal/viewport`: zoom and pan math (fit, actual size, zoom around a point, clamping, steps).
- `sources.go`: what each photo's views show; `raw.go`: progressive RAW upgrade orchestration on the
  stage; `profile_browser.go`: the profile browser's state for the current RAW photo (the
  highlighted profile, its frames developed straight from the held photo with no master read or
  written, the rows' thumbnails, and the one worker developing them); `profile_browser_view.go`:
  the browser in the sidebar (its header, rows and keys); `internal/rawpreview`: the
  JPEG a camera embedded in a RAW file, turned upright, found by `libpica_raw` and otherwise by
  its own TIFF reader (`tiff.go`); `raw_preview_evidence_darwin_test.go` saves the stage showing
  a RAW's preview, its development held, when `PICA_RAW_PREVIEW_PHOTOS` lists some;
  `internal/rawengine`: cross-platform `purego` bridge to `libpica_raw` (`native/pica-raw-ffi`),
  which also reads a photo's camera EXIF and a RAW's embedded previews without developing it
  (`file_facts.go`, `ReadExif` and `ReadEmbeddedPreview`); headless tests find the library through
  `internal/rawengine/rawenginetest` (`Main` in a package's `TestMain`, `Require` in a test), which
  takes the one `nsgo-natives.yaml` names unless `PICA_RAW_LIB` is set (a Cargo build is named
  there to be tested), and `TestFactsOfRealRAWs` reads the RAWs in `PICA_RAW_TEST_DIR`.
  `TestEngineMemoryOnRAWs` (`memory_darwin_test.go`) reads the engine's physical footprint on real
  RAWs when `PICA_RAW_MEM` lists some: half-size and full-size developments, each in a process of
  its own, developed, idle, evicted and closed.
- `internal/thumbcache`: filmstrip and grid thumbnails on disk, taken from a file's embedded
  thumbnail or preview where it has one and from its full image otherwise; `Carry` gives a copy
  its original's cached thumbnails, which an import does for each photo it copies. A clip's
  thumbnail (`clip.go`, `clip_darwin.go`) is its first frame, read with AVFoundation's
  `AVAssetImageGenerator` through purego, with the clip's length in a JPEG comment
  (`pica.clip.length=`) so a cached clip is never opened again; a clip with no frame is cached
  nowhere, and read again in the next session. `SaveClip` stores a thumbnail made elsewhere (a camera's, which an import carries for a
  clip with none cached). `TestClipFramesFromAVFoundation` reads `PICA_CLIPS`. A full image is decoded
  from bytes read with ordinary file reads: macOS keeps a NAS file read that way in its cache for
  about two minutes, for its next reader (the stage opening the photo), and drops at once a file
  ImageIO opened from its path.
  `TestGridThumbsOnVolume` (`volume_darwin_test.go`) times this on real photos when
  `PICA_THUMB_BENCH` lists some.
- `internal/rendercache`: developed RAW masters on disk (keys, invalidation, file format, and their
  macOS codec: ImageIO JPEG and vImage high-quality shrinking); its package doc is the design.
  `internal/diskcache`: the hex-keyed, atomically written, LRU-within-a-budget file store under it.
  `TestCacheSpeedOnRAWs` times masters on real RAW files when `PICA_RENDER_BENCH` lists some.
  `internal/rawmaster`: the `rawengine.Engine` the viewer uses, serving frames from masters
  (developing and storing them on a miss) and `Probe`, which says whether a photo's master is cached.
  `TestRawMasterSpeedOnRAWs` (`raw_speed_darwin_test.go`) times the viewer on real RAWs when
  `PICA_RAW_PERF` lists some, and `TestProfileSwitchSpeedOnRAWs` times changing a photo's profile
  and lens correction, held ready and as before that, when `PICA_RAW_SWITCH` lists some;
  `TestProfileBrowserSpeedOnRAWs` (`profile_browser_speed_darwin_test.go`) times the profile
  browser's highlights, thumbnails and choices when `PICA_RAW_BROWSE` names a RAW (and optional
  colon-separated neighbours; run `/usr/bin/python3 scripts/gen-synthetic-dng.py [OUT_DIR]` to
  generate three distinct 7008×4672 DNGs in `.nsgo/raw-samples/`), and reads the process's memory
  (plus lifetime peak while open and overall) before it opens, open, after 20 highlights, after a
  choice and sweep, and once closed;
  `TestProfileBrowserEvidenceOnMac` records it in a real window from `.nsgo/raw-samples`
  (`./scripts/pr-evidence.sh capture --run TestProfileBrowserEvidenceOnMac`);
  `TestRawMasterEvidenceOnMac` records before/after evidence from RAWs in
  `.nsgo/raw-samples` (`./scripts/pr-evidence.sh capture --run TestRawMasterEvidenceOnMac`).
- `internal/meta`: a photo's EXIF, read by `libpica_raw` (`rawengine.ReadExif`), and its color
  profile's name, read from the file's own container (`profile.go`);
  `info_evidence_darwin_test.go` has `TestInfoPanelEvidenceOnMac` (the info panel on each photo
  `PICA_INFO_PHOTOS` lists, saved in `PICA_EVIDENCE_DIR`); `internal/exiftest` writes test JPEGs
  with known EXIF and builds ICC profiles; `internal/memtest` reads macOS `ri_phys_footprint` in process via
  `proc_pid_rusage` (`purego`, no cgo) so test suites never shell out to `footprint -p` (which
  takes a Mach corpse, marking dirty anonymous mappings `SM=COW` and stopping XNU from honoring
  subsequent `madvise(MADV_FREE_REUSABLE)` calls).
- `assets/AppIcon.icns`: the app icon, a pixel-art magpie (Pica pica), which NSGo packs into the
  macOS app as is. `assets/Icon.png` is its 1024-pixel image, which the other targets take; replace
  the two together (`iconutil -c iconset` extracts the PNG from the `.icns`).
- Pure logic goes in `internal/` packages with plain `testing` tests; UI behavior is tested with
  `nsgotest` (headless, as a user acts: press, type, read what shows). Headless, nothing decodes:
  report a picture's load with `app.Load` (the tests' `load` and `shown` helpers pass the size
  `photos` registered in `app.ImageSizes`), or its failure with a load of no pixels.
- `target_test.go` and `perf_test.go` run only with `-target macos`, on the system's wallpapers:
  decoding HEIC and the performance targets of `docs/requirements.md`, whose results are written
  there.
- `perf_bench_darwin_test.go` and `perf_stress_darwin_test.go` are the NAS benchmark suites
  `./scripts/perf-bench.sh` runs on the local corpus (`~/.pica-perf`); `./scripts/release-perf.sh`
  runs them all and scores them against `scripts/perf-targets.json` and the last accepted release
  ([docs/performance.md](docs/performance.md)). A new suite's metrics get names in
  `scripts/perf-compare.py`'s `flatten_metrics` and targets in `perf-targets.json`.
- `showcase_darwin_test.go` plays the showcase tour `./scripts/showcase.sh` records
  ([docs/showcase.md](docs/showcase.md)); it skips unless `PICA_SHOWCASE` names a manifest.

## Commands

```sh
go tool nsgo dev .                                   # run with hot reload (opens a window)
./scripts/preview.sh --live windows                  # run live hot-reload preview of Windows chrome on macOS
./scripts/preview.sh --open                          # capture Windows + macOS screenshots & interaction MP4s into .nsgo/preview/
gofmt -l $(git ls-files '*.go')                      # CI fails on unformatted files
go tool nsgo check                                   # vet the host target
go tool nsgo check -target macos_arm64,windows_x64,linux_x64   # vet what CI vets
go tool nsgo test                                    # headless tests, every package
./scripts/test-vm.sh                                 # run `-target macos` tests in a headless Tart VM (no host windows)
./scripts/test-vm.sh preview --open                  # capture preview pack inside the headless Tart VM, open on host
./scripts/pr-evidence.sh capture --ref origin/main --preview macos --out /tmp/ev/before   # capture UI evidence on base or head
./scripts/screen-shots.sh --ref origin/main --test-file top_toolbar_evidence_darwin_test.go --test-file panels_darwin_test.go --run TestTopToolbarEvidenceOnMac .nsgo/shots-before   # shots off this Mac's screen, glass and all
./scripts/pr-evidence.sh upload --pair "Before vs After=/tmp/ev/before.png:/tmp/ev/after.png" --video "Interaction=/tmp/ev/demo.mp4"
go tool nsgo test -target macos                      # the same tests directly on host macOS
go tool nsgo test -target macos -run TestPerformanceOnMac   # the performance targets (~30 s)
./scripts/release-perf.sh --remote test-mac          # before a release: every NAS benchmark on the test Mac, scored (docs/performance.md)
./scripts/showcase.sh                                # play and record the showcase video (docs/showcase.md)
./scripts/fake-card.sh create -c 3 card.dmg && ./scripts/fake-card.sh attach card.dmg   # a fake camera card (exFAT, DCIM/100MSDCF), mounted -nobrowse (only tests see it; `attach -f` shows it in Finder and a running Pica)
./scripts/fake-card.sh create -c 24 -d 3 -r 2 -v card.dmg   # photos over 3 days, 2 RAW+JPEG pairs, a clip (see -h)
./scripts/fake-card.sh detach card.dmg               # unmount it and detach the image
./scripts/push-ci.sh                                 # dual-push current branch to origin + gitlab (triggers gitlab-ci/macos)
./scripts/push-ci.sh --sync-main                     # fast-forward gitlab/main from origin/main (ci.skip)
go tool nsgo build                                   # dist/: the .app, installers in dist/releases
swift scripts/open-with.swift clip.mp4 photo.jpg     # the apps LaunchServices offers for each file, its default marked (in a test VM: installing a build registers the stable app's id)
```

`-target macos` tests and screen captures run on the test Mac, `ssh test-mac` (an alias in your
`~/.ssh/config` for the Mac kept free for window tests), when it answers, so their windows stay off
the desktop of the Mac you work on. Copy the trees there rather than cloning, since git there can
stop on a keychain dialog:
`git archive origin/main | ssh test-mac tar -x -C <dir>` for the before side,
`rsync -a --exclude .git --exclude .nsgo ./ test-mac:<dir>` for the worktree.
`-run 'OnMac' -- -short` runs fine straight over ssh, but a run that brings its window to the front
or captures the screen (`./scripts/screen-shots.sh`, the evidence tests) fails there ("could not
create image from window"). Write such a run into a `.command` file (`#!/bin/zsh -l`, ending by
writing its exit status to a file), start it with `ssh test-mac open -a Terminal <dir>/run.command`
(Terminal holds the test Mac's Screen Recording and System Events grants), wait on that file in one
loop, and copy the results back with `rsync`. When
`ssh test-mac 'lsappinfo info -only name $(lsappinfo front)'` names `loginwindow`, its screen
is locked and no test window can come to the front: the user has to unlock it.

Without the test Mac, prefer `./scripts/test-vm.sh` when `tart` is installed so `-target macos` tests and
preview captures run inside a headless macOS VM without popping windows over the user's desktop;
screenshots still write back to `.nsgo/test/screenshots/` via VirtioFS.

CI is split by who opened the PR. For `jiaz`'s own same-repo PRs (without the `gh-ci` label),
`.gitlab-ci.yml` is the CI: on the self-hosted runners tagged `macos` it builds
`libpica_raw` and runs its Rust unit tests when `native/pica-raw-ffi` changed (staged for the Go
tests with `./scripts/raw-ffi.sh stage-local-macos`), then runs `gofmt`, `nsgo check` and headless
`go tool nsgo test`, and posts commit status `gitlab-ci/macos` back to GitHub
(`GITHUB_STATUS_TOKEN`); `.github/workflows/ci.yml` skips `Build RAW FFI` and `Check & Test (macOS)`
for them. `OnMac` GUI tests run locally via `./scripts/test-vm.sh -run 'OnMac' -- -short`, since
the runners' user can't run Tart VMs. External PRs, `gh-ci`-labeled
PRs and manual `workflow_dispatch` runs take the GitHub route: the RAW FFI build for every target
and hosted `macos-latest` running `go tool nsgo test -target macos -run 'OnMac' -- -short` directly
without Tart (skipping `TestPerformanceOnMac`). A push to `main` runs no hosted tests: it builds
`libpica_raw` for every target when `native/pica-raw-ffi` changed and publishes it ("Publish RAW
FFI & Pin Manifest"); Preview Release and `v*` releases run on GitHub Actions.

## Git workflow

- **This repository is public.** Nothing committed to it, written in its PRs and issues, or shown in
  its evidence images names the home infrastructure it is built and tested on: no host names, machine names,
  ssh aliases beyond `test-mac`, NAS shares, mount points or library paths, internal domains or
  URLs, runner names, accounts, IP addresses or private repositories. Say what a thing is (the
  test Mac, the NAS, the self-hosted GitLab, its `macos` runners) and keep the specifics in local,
  untracked config: `~/.ssh/config`, git remotes, `~/.pica-perf/`. A Mac's chip in a benchmark
  result ("an Apple M5 Pro") is fine. Check a diff and a PR's text for them before pushing.
- Work on a branch, never on `main`: `<kind>-<slug>` with kind `feat`, `fix`, `perf`, `refactor`,
  `chore`, `docs` or `ci`. Stage explicit paths, never `git add -A` or `git add .`.
- One concern per PR, small enough to read in one sitting. Title `<kind>(<area>): <what it does>`
  (area: `viewer`, `zoom`, `info`, `thumbs`, `files`, `build`, `ci`, `docs`); the description says
  what changed and why, and how it was verified.
- **UI evidence is required for every UI change or polish**: any PR that changes what the window
  shows or how it responds must include visual evidence covering every visible change directly in
  the PR description—before/after comparison screenshots for visual tweaks, and a screen recording
  (animated GIF / video) whenever interaction, transitions, or layout stability change. Capture
  matching before/after artifacts via `./scripts/pr-evidence.sh capture` (using the headless Tart
  VM when available; crop/convert with `crop` and `gif`) and publish durable inline links to the
  orphan `pr-evidence` branch via `./scripts/pr-evidence.sh upload`.
- For `jiaz`'s same-repo PRs, push with `./scripts/push-ci.sh` (pushes `origin` then `gitlab`) so
  GitLab runs `.gitlab-ci.yml` and posts `gitlab-ci/macos` back to the GitHub commit; do not treat
  GitHub's skipped `Build RAW FFI` and `Check & Test (macOS)` jobs alone as green—wait for
  `gitlab-ci/macos` to pass on the head commit (and run `./scripts/test-vm.sh -run 'OnMac' -- -short` locally when macOS GUI
  behavior is affected). Add the `gh-ci` label or run `CI` via `workflow_dispatch` whenever hosted
  `macos-latest` verification is wanted.
- Merge once CI checks pass on the head commit; merge `origin/main` into the branch first if it
  moved. Releases and tags only when asked: a `v<version>` tag publishes a GitHub release
  ([docs/releasing.md](docs/releasing.md)). `Preview Release` and `v*` releases stay on GitHub Actions.
- Work left for later goes into a GitHub issue with enough context to pick it up.
