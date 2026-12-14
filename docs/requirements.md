# Pica requirements

Pica is a small, fast photo viewer: double-click a photo and it is on screen at once, arrow keys move
through the folder, and nothing else gets in the way. It shows pictures and never edits them.

It is built with [NSGo](https://github.com/nsgo-dev/nsgo), so each platform draws it with its own
native views and one Go code base builds every target.

## Phases

| Phase | What it is |
| --- | --- |
| v1 | The everyday viewer below, polished on macOS. |
| v2 | Culling for photographers: star ratings and pick/reject flags, two photos side by side with zoom kept in sync. Planned in GitHub Issues, not in v1. |

## Platforms

- **macOS** is the only platform built for now: every feature and performance target is checked on
  it.
- **Windows and Linux** only have to compile, which CI checks on every change; their features and
  performance haven't been fully tested. They show what NSGo's decoders read there (JPEG, PNG, GIF,
  WebP, SVG). Each release carries a Windows x64 installer and Linux x64 packages (`.deb`,
  `.pkg.tar.gz`, `.AppImage`) as untested previews ([releasing.md](releasing.md)).
- Phones and the web are out of v1's scope.

## Formats

Pictures decode with the system's decoders, so the app stays small and gets hardware decoding and
color management for free.

| Format | macOS (ImageIO) |
| --- | --- |
| JPEG, PNG, GIF, WebP | Yes |
| Animated GIF, animated WebP, APNG | Plays |
| HEIC/HEIF, AVIF | Yes |
| TIFF, BMP | Yes |
| RAW (CR2, CR3, NEF, ARW, RAF, ORF, RW2, DNG) | Yes |
| SVG | Yes |

- Camera RAW files use a three-stage progressive pipeline so opening and stepping remain instant
  while delivering full Lightroom-style RAW rendering:
  1. **Instant preview (0–15 ms)**: show the camera's embedded JPEG preview (`internal/rawpreview`)
     at once so cold launches and rapid arrow-key stepping never wait for demosaicing. A CR3
     shows the full-size JPEG the camera stores in it. A RAF or DNG preview under 2560 px on its
     long side (Fujifilm X-T2's 1920 px) shows while the engine develops its RAW, at the developed
     photo's fitted size, when it is 1280 px or more; otherwise, and without the engine, ImageIO
     reads the file itself.
  2. **Developed masters, camera profile switching & directional prefetch**: on deliberate opens
     or settled steps (deferring briefly only during rapid stepping, and never during scrubbing),
     `internal/rawengine` (wrapping `rawmakase-core` via a prebuilt `libpica_raw` shared library
     and `purego`, with Metal/DX12/Vulkan GPU acceleration) develops each RAW once, from its
     full-resolution decode, into a **master** 4096 px on its long side (the photo's own size when
     smaller). `internal/rawmaster` keeps masters on disk (`internal/rendercache`: a JPEG of 1.3–5
     MB each, 4 GiB by default, the least recently used dropped first) and shrinks one to the
     photo's exact fitted display size (up to 4096 px, enough for 5K and 6K displays) with vImage's
     high-quality resampling: at fit that keeps 0.97–0.98 of the fine detail Lightroom Classic
     shows, where developing directly at screen size kept 0.84–0.92. A photo developed before shows
     from its master in about 40 ms without the engine, and when nothing of it shows yet its
     embedded preview waits for the master, up to 250 ms, so the camera's look doesn't flash
     first (not while stepping fast or scrubbing). A master stays valid when its file is renamed,
     moved or copied: its key is the file's size and first and last 64 KiB, with the profile,
     lens correction, engine library, and the installed Adobe and Pica profiles, lens profiles
     and Lensfun database it was developed with. Outside macOS, frames come from the engine (a
     half-size decode at up to 2560 px). Developments use
     Adobe-calibrated baseline exposure (Sony A7 V lossless-compressed and uncompressed ARWs take
     Adobe's +0.35 EV, which matches Lightroom Classic, in place of rawmakase's fitted +0.5 EV;
     compressed RAW 2 files keep +0.5 EV), per-unit white balance, automatic lens distortion and
     vignetting correction (matching locally installed Adobe Camera Raw `.lcp` lens profiles,
     user-installed `.lcp` files in Pica's `lens-profiles` folder, camera-embedded lens tables
     and DNG opcodes, and—only as a fallback when neither an Adobe `.lcp` nor a camera/file
     built-in correction exists—the optional user-downloaded Lensfun database), and
     Lightroom-compatible camera profiles (built-in `RAWmakase
     Color`/`Standard`, embedded DNG profiles, user-installed `.dcp`/`.xmp` profiles in Pica's
     `camera-profiles` folder, plus auto-discovered local Adobe Camera Raw `Adobe Raw` and
     `Camera Matching` profiles when installed). Background thumbnail
     workers pause while the hero RAW develops so NAS/SMB bandwidth stays uncontended; opening
     another folder stops developing the RAW shown and develops nothing until the folder is
     listed, so the new folder's first photo and filmstrip don't wait behind a whole RAW's read; and
     the frame swaps in place with no blank frame while updating Info and zoom math to the true
     full-resolution dimensions. When a RAW has camera profiles, the right sidebar's **Basic
     Adjustment** section shows its **Profile** field; clicking it or `P` opens the **profile
     browser** in the sidebar below the histogram: the photo's profiles grouped by source
     (`Built-in`, `Adobe Raw`, `Camera Matching`, `Custom`), each with a thumbnail of the photo in
     it and the chosen one checked and scrolled into view. The pointer over a profile, or `↑`/`↓`,
     highlights it: the photo and the histogram show it without choosing it (median about 47 ms
     on 33-megapixel ARWs, about 90 ms for the first after a pause of 1 s or more; one of the last
     four highlights again at once), developed from the decode the engine holds for the current
     photo only, with no master read or written and no other photo developed. The pointer leaving
     the list shows the chosen profile again. A click or `Return` chooses the highlighted profile,
     keeping its frame on screen, and the browser stays open; its 4096 px master is stored in the
     background once the browser closes (only the last choice is stored; if you step away, enter
     the grid, or quit first, that photo's master is created normally the next time it is
     developed). `Esc`, `P` or its **‹ Profile** button close it, `←`/`→` step to the next photo
     with it open, `I` closes it and shows Info, and hiding the sidebar closes it. Thumbnails come
     in at about 21 ms each, the rows in view first, never ahead of a highlight; the last four
     highlight frames (at most 128 MiB) and the thumbnails are kept for the current photo. `Photo >
     RAW Profile` chooses a profile directly. Each profile has its own master; the chosen profile
     is remembered per camera model across runs and used by directional prefetching. **A change of
     profile shows in under 100 ms** (measured on 33-megapixel ARWs: 70–85 ms for a profile not
     developed before and 60–65 ms from a cached master, against the 520–550 ms of opening and
     decoding the RAW again; a change of lens correction, about 100 ms against 510), because the
     engine holds the current photo ready: opening the browser or moving the pointer over the
     **Profile** field completes the full-resolution decode and prepares the GPU renderer at
     thumbnail size (256 px at 2×). Measured live with in-process `proc_pid_rusage`, Pica uses
     about 1.8 GB once open with thumbnails, up to about 2.7 GB while browsing, about 3.1 GB for a
     moment on close after a choice while storing the 4096 px master, and about 1.1–1.2 GB once let
     go (synthetic 7008×4672 DNGs from `scripts/gen-synthetic-dng.py`; CC0 14.2-megapixel 4608×3072
     `Sony ILCE-7M4` ARW: about 1.0 / 1.8 / 2.2 GB). After a change from `Photo > RAW Profile` or
     the lens correction switch, the photo stays held at master size for 4 s, using about 2.5 GB.
     The photo stays held from the moment the browser opens or the pointer comes over the
     **Profile** field, where the photo is opened and decoded if the engine no longer has it (about
     half a second, while the list is read), until 4 s after the last change or the browser's
     closing, and for at most 30 s after the last highlight or choice under an open browser.
     Neighbours wait that long before following a change, since developing one would take the
     engine from the current photo. A first change from `Photo > RAW Profile` or the lens
     correction switch starts from what the engine has then:
     60–65 ms from a cached master, 220–550 ms otherwise; the ones after it are as fast as the
     browser's. Pica keeps recent fitted RAW frames in a bounded 192 MiB LRU and quietly
     prefetches the next 1–2 RAWs in the user's travel direction (from their masters, or developing
     them; promoting an in-flight prefetch if the user steps onto it) so stepping forward and back
     is often instant.
  3. **Full-resolution zoom refinement**: zooming past 1.25× the rendered pixels shrinks the master
     again, up to its 4096 px; past that it immediately cancels any background prefetch, lazily
     triggers a full-resolution demosaic, and sharpens in place, releasing oversized zoomed frames
     on navigation and retaining at most one active decoded RAW.
  The prebuilt `libpica_raw` library is part of Pica on every target: it also reads every photo's
  EXIF (the info panel, the importer's dates) and finds the JPEGs a camera embeds in its RAWs,
  with Pica's own TIFF reader looking in the TIFF-based RAWs it doesn't (Sony's SRF).
- Photos turn upright as their EXIF orientation says.
- An embedded color profile (Display P3 from an iPhone, Adobe RGB) is honored, so colors match
  Preview's.

### Clips

A folder's clips are the eight kinds an import copies as video (`internal/folder`'s one list,
which the importer uses too): MP4, MOV, M4V, MTS, M2TS, AVI, MXF and CRM, by extension in any case.
On macOS they are listed with the photos and play on the stage in AVFoundation's player, which
decodes them with the system's codecs: on macOS 27.2, H.264 and HEVC in MP4, MOV and M4V, H.264
and MPEG-2 in AVCHD's MTS and M2TS, and MJPEG in AVI. A clip macOS can't decode (Xvid, DivX or
H.264 in AVI, FFV1, a file with only sound, a broken one) says so on the stage, `Pica can't play
“name”.`, with **Open in Default App**, which opens it in the app macOS gives its type. Elsewhere a
folder lists no clips. On macOS File › Open and the empty window's Open offer the clips with the
pictures, in a panel titled `Choose a photo or video`, and a clip opened so opens with its folder as
a photo does. On macOS Finder's Open With offers Pica for MP4, MOV, M4V and AVI, as a viewer that
is never their default app: QuickTime Player, or whatever app macOS gives the type, stays the
default, and double-clicking a clip still opens it there. MTS, M2TS, MXF and CRM are not offered:
macOS makes the only app that names a type its default, and QuickTime Player names none of them, so
offering Pica would make it their default app. A clip opened with Pica from Open With, the Dock icon
(the four kinds offered), the window or `open -a Pica clip.mov` (every kind) opens paused on its
first frame with its folder, as a photo does, or says it can't play as it would in its folder.
Windows and Linux register no clip kinds.

## v1 features

### Opening

- Double-click in Finder (Pica registers the picture formats above, and on macOS MP4, MOV, M4V and
  AVI clips, as a viewer), Open With, drag onto the window or the Dock icon, File > Open (a photo,
  or a clip on macOS) or File > Open Folder…, both also buttons in the empty window, and
  `open -a Pica photo.jpg` from a terminal. A clip opens in Pica from Open With, a drag or a
  terminal, never on a double-click, since Pica is never a clip's default app.
- When launched without a photo or folder, Pica follows its startup setting: **Last opened folder**
  (the default; falls back to the empty window on first launch or if the folder was moved),
  **Default folder** (the system Pictures folder by default, customizable to any folder), or
  **Empty window**. Opening a photo or folder from Finder or the command line always opens it
  directly.
- Opening a folder shows its first photo.
- Opening a photo makes its folder the set to move through, sorted by name as Finder sorts it
  (case-insensitive, numbers by value: `IMG_2` before `IMG_10`).
- The window's title metadata tracks the file's name (or the browsed folder's name when it holds
  no photos) for the Window menu and Mission Control, and the window opens at its last size. On
  macOS the system title bar is hidden: the Folders sidebar runs full height under the window
  controls, and a `52 pt` top bar spans the stage and the Inspector, holding the sidebar toggle, the
  folder's title, the view switch, the `•••` menu and the Inspector toggle, with the stage starting
  under it. The bar is
  translucent, a blur of what lies under it with the stage's color over it, so over the bare stage
  it is the stage and a photo zoomed past the stage's top shows blurred beneath it; while the window
  is in the back it is solid and a shade lighter, as AppKit's toolbars are. In full screen it floats
  over the photo and fades with the HUD. On Windows, a dedicated full-width Windows 11 title bar (`40 pt`, hidden in full
  screen) sits above the sidebar, stage, and info panel with native full-height caption buttons
  (`46×40 pt`) flush at the top-right, a system menu button (`☰`, opening the same native dark
  application menu as Alt/F10), a Fluent sidebar toggle, inline view switcher and folder dropdown,
  and the current filename (or `Pica` when empty) in the draggable title region. On Linux, a
  dedicated GNOME / Libadwaita style header bar (`46 pt`, hidden in full screen) sits above the
  sidebar, stage, and info panel with left sidebar/view/folder controls, a centered draggable
  filename title, and a right-aligned primary menu button (`☰`) beside circular Adwaita window
  controls (`24 pt` Minimize, Maximize, Close). Because these top bars own the top edge, the
  sidebar starts directly below them with no blank top header, photos need no top scrim, and the
  info panel keeps standard top padding.
- The Folders sidebar, the Inspector and the filmstrip slide in from their edge of the window and
  back out over a quarter of a second as they are toggled, the stage and the photo on it moving and
  resizing with them. Whatever else shows or hides them (the grid taking the stage, the last photo
  going) does so at once, as every toggle does with the system's Reduce Motion on.
- On macOS the Folders sidebar and the Inspector are Liquid Glass (a blur where the system has no
  Liquid Glass) over a slightly translucent layer of the stage's color, darkened in dark mode, so
  they sit close to the stage, as Finder's and Preview's sidebars do, with a little of what is
  behind the window showing through. While the window is in the back AppKit draws the glass flat
  and the window controls gray, as it does for its own apps.

### Viewing

- The photo fits the window on a dark background, never upscaled past 100% when fitting.
- ← / → (and Space / Shift+Space) go to the next and previous photo; Home / End to the first and last.
- The two photos on each side of the current one are decoded ahead, so moving to them shows no blank
  frame. With the filmstrip open they wait until its cells in view have their thumbnails: both read
  from the same disk or server, and a photo's whole file would hold up the strip's small reads.
- Animated pictures play.
- **Clips** (see [Clips](#clips)) are stepped to like photos, in their name's place in the folder.
  Arriving at a clip shows its first frame, paused, the photo before it showing until the frame
  can, with no blank frame and no autoplay. Space (or a click on the picture, or the HUD's Play)
  plays and pauses it, in place of stepping (Shift+Space still steps back, and on a clip that
  can't play Space steps as on a photo); the bottom HUD shows Play/Pause, the elapsed time, a scrubber (half the stage's
  width, so a long clip can be placed finely, and never under 200 pt while the HUD fits), the length
  and Mute (`M`, remembered between runs, for every clip) in place of zoom and rotate, and fades
  2 s after playing starts, as it does over a photo. Dragging the scrubber moves the clip there,
  playing on if it played. A clip ends paused on its last frame; playing it again starts it over.
  ← / → (and Home / End) always step, from a playing clip too: leaving a clip (another item, the
  grid, another folder, a held arrow key sweeping past it) stops its picture and sound and lets go
  of its file, and only the current clip has a player. Move to Trash, Show in Finder, Copy (the
  file alone), Copy File Path and the info panel work as on a photo; zoom, rotate, the histogram,
  clipping warnings and RAW profiles are hidden or off on a clip. No trimming, speed, looping or
  editing; Windows and Linux play no clips.
- **Group RAW + JPEG** (optional, persisted; in the View menu, the top bar's `•••` menu, and context menu)
  collapses matching same-name RAW + JPEG/HEIF pairs into a single entry showing either the
  JPEG/HEIF (default) or the RAW file (configurable via **Default in Pair** in the View menu and
  `•••` menu once grouping is enabled, persisted) so cameras set to RAW+JPEG don't duplicate
  every frame while stepping, browsing the filmstrip, or viewing the grid. On any grouped pair, a
  floating pair switcher menu in the bottom photo toolbar (`JPEG` / `HEIC` / `RAW`), the Photo and
  context menus, and `R` toggle that photo in place between its RAW and JPEG/HEIF files. Trashing
  the displayed file removes only that file and reveals its unpaired companion.

### Zoom and pan

- Fit to window and actual size (100%, one image pixel per screen pixel): `0` fits, `1` shows actual
  size, double-click toggles between them at the clicked point. Moving to another photo fits it.
- Trackpad pinch and Command+scroll zoom around the pointer; `+` / `-` (and Command+`+` / `-`) zoom
  in steps. Zoom ranges from the fit to 1600%; zooming out to the fit fits again, following the
  window's size.
- When zoomed in, drag or two-finger scroll pans, kept inside the photo's edges.
- Zoomed-in photos decode at the resolution shown, so 100% is sharp.

### Actions

- Rotate the view left or right (`[` / `]`); the file is not changed.
- Full screen (`F`, or the green button), Escape leaves it.
- Move to Trash (Command+Delete) and go to the next photo.
- Show in Finder (Explorer, the file manager), Copy (Command+C): on macOS the file and its image
  data, so Finder pastes a copy and other apps paste the picture; elsewhere JPEG, PNG, GIF and WebP
  as an image; and Copy File Path (Option+Command+C), which copies the current photo's full local
  path as plain text with a brief confirmation pill.

### Right sidebar (Inspector)

`I` (or Command+`I`, or the circular glass toggle button at the right end of the top bar, which
stays in place as the Inspector opens and closes) shows and hides a full-height, Lightroom-style
extensible right sidebar (`280 pt`, Liquid Glass on macOS like the left Folders sidebar): an
extensible vertical stack of independently collapsible/expandable sections, starting right under
the top bar, whose open/closed states persist between runs:

- **Histogram**: Lightroom-style RGB + luminance histogram at the top of the right sidebar,
  computed lazily only while visible (or while clipping warnings are active) from a color-managed
  sRGB sample or directly from the developed RAW frame (recomputing live when switching RAW
  profiles or toggling Lens Correction). Draws additive 7-color RGB overlap curves (Red, Green,
  Blue, Yellow, Magenta, Cyan, neutral overlap) over a soft luminance silhouette across five tonal
  zones (**Blacks**, **Shadows**, **Exposure**, **Highlights**, **Whites**). Corner shadow and
  highlight clipping indicator triangles light up in the clipped channel color(s) (or white when
  all three channels clip); clicking either triangle or pressing `J` (also `View > Show Clipping`)
  toggles blue shadow / red highlight clipping overlays on the photo stage (hovering a triangle
  temporarily previews its overlay). The strip beneath the graph displays the camera exposure
  summary (`ISO`, focal length, aperture, shutter speed) at rest, live `R G B` percentages when
  hovering the photo, and the hovered tonal zone and level when hovering the graph.
- **Basic Adjustment** (`P` opens and expands): extensible photo adjustment controls, starting with
  a **Profile** field on RAW photos showing the chosen profile; clicking it or `P` opens the
  profile browser in its place below the histogram (see RAW above), which re-renders the current
  RAW on GPU in place and remembers the choice per camera model. On non-RAW photos the
  **Profile** option is omitted, and `P` opens the sidebar and expands Basic Adjustment.
- **Lens Correction** (shown on RAW photos; also in `Photo > Lens Correction`, no keyboard
  shortcut): automatic Lightroom-style lens distortion and vignetting correction (enabled by
  default, persisted between runs) using auto-discovered local Adobe `.lcp` lens profiles, user
  `lens-profiles`, camera-embedded lens tables / DNG opcodes, or—when none of those match—the
  optional user-downloaded Lensfun database (~0.5 MB, CC BY-SA 3.0), with an **Enable Profile
  Corrections** toggle that re-renders the current RAW on GPU in place and displays the matched
  profile and source. A Sony E-mount photo is framed the same whether its distortion table renders
  through an Adobe `.lcp` profile or as the camera's built-in correction. When no Adobe or built-in
  profile matches and Lensfun is not yet installed,
  the section offers a one-click **Download Lensfun** button that installs the database and
  refreshes the current RAW in place.
- **Info**: what the file says about itself:
  - File: name, folder, size on disk, pixel dimensions, format, paired file (when Group RAW + JPEG is
    enabled), RAW profile, lens correction (when active on a RAW), color profile (the embedded ICC
    profile's name, or the color space a HEIC, AVIF or PNG names), plus a one-click Copy File Path
    button in the File section header.
  - Camera: make and model, lens, focal length, aperture, shutter speed, ISO, exposure compensation,
    flash.
  - When: date taken (with its time zone when the file has one).
  - Where: GPS coordinates when present.
  - On a clip: folder, size on disk, its upright pixel dimensions, its length and format, and when
    it was recorded: the recording date the clip carries with its time zone (QuickTime's
    `com.apple.quicktime.creationdate`, as phones write it), or else its file's modification time,
    the date an import files it by. A date without a zone (the movie header's) is not used: many
    cameras write local time there as if it were UTC. Nothing only a photo has shows (camera,
    color profile, paired file, RAW profile, GPS). AVFoundation reads it off the main thread.

### Filmstrip

`T` shows and hides a strip of thumbnails of the folder along the bottom: the current photo is
selected and kept in view, and clicking another goes to it.

A clip's thumbnail, here and in the grid, is its first frame (the frame the stage shows on arriving
at it) with a play mark and its length (its file's size when it has none), as a video's tile in
the Import window. A filmstrip cell is too small for both apart, so there the play mark sits beside
the length in one badge in the corner, leaving the frame clear. The frame is read with AVFoundation off the main thread, by the same workers and
in the same order as photos' thumbnails, and kept in the thumbnail cache on disk with the length in
it, so a clip whose thumbnail is cached is never opened again for its tile. A clip with no frame
macOS can read (one it can't play) shows the placeholder with its play mark and its length or size,
and is read again in the next session rather than cached.

### Folder grid

`G` shows the whole folder as a grid of thumbnails with the current photo selected; arrow keys move
the selection and scroll the grid minimally only when the selection would leave the viewport,
clicking a thumbnail selects it in place without scrolling, Return or a double-click opens one, and
`G` or Escape returns to the photo. Returning to the grid in the same folder restores its previous
scroll position (scrolling minimally only if the current photo moved out of view). Thumbnails load
only as they scroll into view. The folder's grid stays built while the photo shows, hidden at the
size it last showed at, so `G` shows it again without the window server drawing every cell anew,
and resizing the window or toggling a panel meanwhile lays none of it out: its keys and its sharper
thumbnails wait until it shows, its cells' first thumbnails still loading wait behind every other
one, it takes the window's size and column count at once when it shows, and opening another folder
takes it down. The toolbar counts the folder, its photos and its clips apart when it holds clips
(`4 photos, 8 videos`).

### Folder browsing

- `B` (or Command+`B`, or the circular glass sidebar toggle button—one button at the window
  controls' height, at the sidebar's top-right while it is open, like macOS Photos, and beside the
  window controls while it is closed, sliding between the two as the sidebar opens and closes)
  toggles a collapsible full-height left **Folders** sidebar (remembered between runs, Liquid Glass
  on macOS) in both single-photo and grid modes. It places quick
  **Places** (Pictures, Desktop, Downloads, plus user-pinned favorite folders persisted between
  runs) fixed at the top, followed by **Navigation**: a header naming the folder the list is in
  (the open folder's parent, or the open folder at the top of a volume; **Navigation** while no
  folder is open), with an up-arrow button beside its Open Folder button, over an independently
  scrollable list of the current folder and its siblings in Finder's natural order, flush with the
  header's name, the current folder highlighted and its immediate subfolders indented beneath it.
  The header's name comes from the open folder's path, so it shows as soon as a folder, or a photo
  opened on its own, opens, before the siblings are read. The list follows at once too, from what
  is already known while the folder is read: a sibling or subfolder of the folder open before
  lists its siblings with no new read, the folder open before goes beneath its parent, and any
  other folder shows alone until its siblings are read, so the list never shows the rows of the
  folder open before under the new header. Only the arrow (or Command+↑) goes up,
  and the highlighted row is always the open folder. As the list scrolls, macOS lets rows glide
  beneath the header and soften there as AppKit's soft scroll edge softens them (Finder's sidebar
  under its title bar): the header is the bar of NSGo's soft edge (`EdgeEffectSoft`), which blurs
  the rows and fades them into the sidebar's material, most under the header and only a little
  past it, so a row passing under the header softens as a whole instead of being cut across. The
  edge shows only once rows scroll under the header, growing over their first 24 pt, so at rest
  the first row stays sharp. Every row in view stays drawn while the list moves, however long
  the list and however fast the scroll, with no blank band or flash as the scroll comes to rest;
  Windows and Linux soften the top scroll edge with a
  scroll-triggered alpha fade (also used when **Places** overflows). The sidebar's section
  headings (Devices, Places, Navigation) and the folder name in Navigation's header share one
  title-case style, as in Finder's sidebar.
- Folders can be pinned to **Places** in several ways: clicking the hover pin button or right-click
  context menu (`Pin to Places` / `Remove from Places`) on any folder in **Navigation**, clicking
  the `+` (`Pin Folder…`) button in the **Places** header, dragging any folder row from
  **Navigation** directly onto **Places**, or dragging a folder from Finder onto **Places**; pinned
  folders can be reordered by dragging within **Places** and removed via their hover remove button
  or context menu. Right-clicking any folder row also offers **Copy Path** and **Show in Finder**.
- Even with the sidebar closed, Command+↑ opens the parent folder, Command+Option+← / → switches to
  the previous or next sibling folder (also in the Go menu), and the top bar's `•••` menu offers
  Parent Folder, Previous/Next Folder, and Sibling Folders / Subfolders submenus.
- Navigating into a folder that contains no photos directly keeps the folder open in the sidebar and
  navigation bar and shows a quiet empty-state message with an icon on the stage.
- Neighbor directories are read lazily off the main thread only when browsing UI is open, keeping
  cold double-click launch latency unaffected.

### Importing

- A camera card (a local exFAT or FAT volume under `/Volumes` with a `DCIM` folder at its root,
  shown in Finder; a volume mounted hidden from Finder, as test disk images are, is no card) shows
  in a **Devices** section at the top of the Folders sidebar, above **Places**, while it is
  mounted: one row per card with its volume name, a card icon and an Eject button (tooltip
  **Eject**). The section is absent while no card is mounted.
- Pica notices cards from the kernel's mount and unmount events, with no timer and no polling. It
  first lists the volumes off the main thread once the first photo shows (or 1.5 s after the window
  opens without one), so launch is unchanged.
- When a card goes in while Pica runs, and at launch for a card already in (once the watcher
  reports after the first photo shows), a floating glass pill centered near the top of the stage
  names it for 8 s with its tile counts (for example `UNTITLED · 430 photos, 14 videos · Import…`,
  with a dismiss button). Counts run off the main thread from directory listings only using the
  same skipping, pairing and sidecar rules as the Import window (a RAW and JPEG pair counts as one
  photo; videos are omitted when there are none; an empty card shows no pill). Clicking **Import…**
  opens the Import window on that card. Hovering holds the pill open; it vanishes after 8 s, when
  dismissed, when the card is pulled or ejected, or when the Import window opens. A second card
  replaces it, no pill shows while the Import window is open, and it takes no focus or keys.
- Clicking a card's row opens the first folder in its `DCIM` (in Finder's natural order) that holds
  photos, or `DCIM` itself when none does. The row shows selected while the open folder is on the
  card.
- Eject (the row's button, or **Eject** in its context menu, which also offers **Show in Finder**)
  leaves the card's folder first, then ejects the card off the main thread. When the card is in use
  and isn't ejected, a brief notice says so; its row stays.
- Pulling a card without ejecting it leaves its folder if it was open, and its row goes away.
- **File › Import…** (Shift+Command+I) opens the Import window, a window of its own opened like
  Settings; opening it again brings the same window forward. A card's row also has an Import button,
  before Eject, that opens the window with that card as its source. From the menu, the source is the
  card that is in, else the last folder chosen if it still exists, else nothing: the window then
  says there is nothing to import from and offers **Choose Folder…**.
- The window's sidebar has a **From** section: a source popup listing the cards that are in, the last
  five folders chosen (those that still exist) and **Choose Folder…**, and an **Include subfolders**
  switch, on by default. Both are remembered between runs (`import.sources`, `import.subfolders`);
  changing either reads the source again.
- Below From, a **To** section says where an import goes. **Photos** is a popup of the last five
  folders chosen (`import.photoDestinations`, most recent first) and **Choose Folder…**; until one is
  chosen it is a button that asks for one, and the browser still lists the source. **Videos**, shown
  when the source holds a video, reads **With the photos** until a folder is chosen, then that
  folder (`import.videoDestination`); its popup can go back to With the photos. **Organize** is by
  year and date (`2026/2026-12-06`, the default), by date (`2026-12-06`), or in one folder named in
  a field under it (`import.layout`, `import.folderName`; a slash in the name becomes a dash);
  photos and videos use the same layout. Under the section, the room left on the destination, read
  off the main thread: one line per volume when photos and videos go to different ones.
- A banner at the top of To says what keeps an import from starting, and Import is off while it
  stands: a Photos or Videos folder on a volume under `/Volumes` that isn't mounted (`“Photos NAS”
  is not connected` · Connect it in Finder or choose another folder), or a volume with less room
  than what is ticked needs on it (`2.2 MB ticked, 1.6 MB free` · Untick some or choose another
  folder). Volumes mounting and unmounting update it; once a folder's volume is back, the files are
  judged again.
- After each read, and again whenever a destination or the layout changes, every file is judged
  off the main thread: already there when its target holds the same content, already imported
  when its fingerprint is in the import history and its target doesn't hold it, and new otherwise.
  The import history is a list of the fingerprints of the files imported, in a file in the app's
  data folder: it holds no photos, names or places, and is not a library. A file in the history counts as there when its target folder
  holds its name, or its name with a `-N` an earlier import gave it, at its size, so no target of
  it is opened. A file already imported can be copied again: its target is free, as a new file's.
  A newer judgement cancels one in flight, and while one runs the list stays as it is. With no
  Photos folder chosen, or one that can't be read, files are judged by the history alone. Once a
  Photos folder is chosen, each day's header says where the day lands (`→ 2026/2026-12-05`).
- Reading a source runs off the main thread and shows its progress (files read of the total). It
  stops when the source changes or the window closes. A source that can't be read says so plainly,
  and a card pulled while the window shows it says it is no longer connected; cards going in or out
  update the popup.
- The browser lists the source's photos and videos by day, oldest first, under a header per day
  (a box, its date, how many photos and videos it lists, and where it lands) that stays pinned at
  the top while its day scrolls. It shows once the first judgement after a read lands. A tile shows
  the item's thumbnail, a box at its top left, and its file name, with a `RAW+J` badge for a RAW and
  JPEG pair; a video shows a play mark and its length, or its size when it has none. Thumbnails load
  only for rows near the screen. A tile-size slider at the left of the bottom bar (80–240 points,
  128 by default, remembered as `import.tileSize`) sets the tiles' size, and the columns follow the
  window's width. The bottom bar also says how many tiles are highlighted and what would be
  imported: the photos and videos ticked and listed and the size of their files (**Nothing to
  import** when there are none).
- A filter bar over the browser lists **New** (items with a new file, the default) or **All**, and
  the kinds **RAW**, **JPEG** (every processed still, HEIF and PNG too) and **Video**, all three on
  by default; each choice shows how many items it would list under the others. A pair is listed
  while either of its kinds is. **Tick All** and **Untick All** take what is listed. The filter lasts
  while the window is open, and changing it never changes a tick; the highlight keeps only the
  tiles still listed.
- What is imported is what is ticked and listed and not already there, with the sidecars of what
  is: with JPEG off, a pair is its RAW alone. Under New only new files are listed, so a file
  imported before is copied again only when it is ticked under All; that brings back a copy deleted
  by mistake, or imports a card to a second destination. A read's first judgement ticks everything
  with a new file. Ticks stay through filter changes and later judgements, but an item found wholly
  at its target loses its tick; reading the source again (another source, Include subfolders, a
  card put back) ticks everything new again. Ticks are kept by file content, so files the same to
  the byte share one. Unticked tiles are dim. Under All, an item with nothing new is dim too and
  says **Imported**; its box ticks it, to be copied again, unless the item is wholly at its target,
  where its box doesn't respond. **Tick All** under All ticks everything that can be ticked.
- A tile's box ticks or unticks it; on a highlighted tile it sets every highlighted tile to the
  opposite of that tile's state, and Space does the same from the tile the highlight moved to last.
  A day's box shows all, some or none of what is listed of the day ticked, and ticks it all from
  none or some and unticks it from all; the day's counts then say how many of each kind are ticked
  (`3 of 8 photos, 1 video`), counting what can be ticked. With the whole day at its targets the
  box doesn't respond.
- Listing New with nothing new in the source, the browser says **Everything here is already
  imported** and offers **Show All**, which lists All. When the kinds chosen list nothing, it says
  **Nothing here matches these filters**.
- Tiles are highlighted as in Finder: a click highlights one, Shift-click a range from the last one
  clicked, Command-click adds or removes one; the arrow keys move the highlight (up and down keep
  the column across days) and keep it in view, Shift-arrows extend it, Command-A highlights all and
  Escape clears it. Letters and digits do nothing. A double-click or Command-Y opens Quick Look on
  the listed items, starting at the highlighted one; for a RAW and JPEG pair it shows the RAW.
- Below To, an **Options** section: **Verify copies** (`import.verify`, on by default) reads each
  copy back, bypassing the cache, and compares it with the source's checksum before it counts as
  imported; **Eject card when done** (`import.eject`, on by default) shows while the source is on a
  card.
- The bottom bar ends with **Cancel**, which closes the window, and **Import N Items**, the default
  button (Return), N being the tiles that would be imported. Import is off while nothing would be
  imported, while no Photos folder is chosen, while a banner stands, and while the source is read
  or judged.
- An import copies what would be imported off the main thread. Each file is written beside its
  target under a temporary name, verified when Verify copies is on, renamed into place, and added
  to the import history. While it runs, the Mac doesn't sleep (the display may), the sidebar, the
  filter bar and the boxes are locked, and the browser keeps listing what it listed when the import
  started until the filter changes. Each tile's mark says it is waiting (a ring), being copied (a
  filling circle), copied (a tick) or failed; each day's header names the file being copied and its
  place in the day (`DSC01702.ARW · 4 of 94`), then how much of the day is copied (`5 of 6 copied`,
  `copied and verified`, `2 failed`). The bottom bar shows the items and the size copied of the
  whole, a progress bar, the speed and the time left once a second has passed, and **Stop**.
- Each photo copied (a RAW or a processed photo) takes the grid and filmstrip thumbnails Pica has
  cached for its original, from the Import window or the main window, as they are: nothing is
  decoded or read again, on a goroutine the copy never waits for, so the grid of the folder it went
  to shows them without making them again. A photo with none cached takes none, and a thumbnail
  that can't be saved changes nothing about the import. Each video copied takes its original's
  cached thumbnail the same way, or else the thumbnail the Import window showed for it (the
  camera's own, such as a Sony card's `THMBNL` JPEG) with the length the import read; one with
  neither takes none and is read from the copy when it first shows. The result shows once they are
  carried.
- The window can close while an import runs: the import goes on, and opening the window again shows
  it as it is, or how it ended. Closing the window after it ended starts the next one afresh.
- **Stop**, the source going away, a destination going away, or a full destination ends the import:
  what was copied stays, the file being copied is removed, and the bottom bar says what happened
  (`Stopped · 3 of 13 imported`, `“UNTITLED” was disconnected · …`, `“Photos” is full · …`).
- Once it ends, the bottom bar says what was imported, its size and how long it took, that every
  copy was verified when it was, and that the card was ejected (`156 photos and 5 videos imported ·
  15.9 GB in 5 min 20 s · every copy verified · card ejected`), or how many failed (`3 failed, still
  on the card`). The files are judged again. **Done** closes the window; a Show opens the folder of
  the newest day the import copied to in the main window's grid and closes the window, named for
  what it opens: **Show Photos** after only photos, **Show Videos** after only videos, **Show Photos
  and Videos** when videos go with the photos (the newer of their newest days), and **Show Videos**
  beside **Show Photos** when videos have a folder of their own (each its newest day). With Eject card when done on and nothing failed, the card is ejected as from the sidebar,
  and an eject that fails says so in the main window.
- When files failed in an import that ran to its end, a **Failed** chip joins the filter bar,
  chosen, and the browser lists the items that failed, each marked; turning it off lists the rest.
  **Try Again** takes the Show's place and copies only the failed files of those items that
  aren't at their targets yet; the card isn't ejected while anything failed. Once nothing failed,
  the chip goes and the Show is back. An import shorter than a second took `1 s`.
- A failed tile's mark says why in its tooltip, and the tile says it to VoiceOver: the copy didn't
  match the original when it was checked; Pica couldn't read it, isn't allowed to read it, or it's
  no longer where it was read; Pica couldn't write it to its folder or isn't allowed to; there was
  no room left for it; its card or folder, or its destination folder, was disconnected.
- While an import from a card runs, the card's row in Devices shows how many items are done (copied
  or failed) of all (`61 / 161`) and a ring that fills as they go, in place of Import and Eject.
  Clicking the row brings the Import window back instead of browsing the card, and the card can't
  be ejected (its context menu's Eject is off). Once the import ends the row is as it was, or gone
  with the card when it was ejected.
- An import that ends while the Import window is closed says so in a pill in the card pill's place
  and manner (8 s, held while hovered, one pill at a time, no focus or keys): `Imported 156 photos
  and 5 videos` and **Show**, which does what the window's Show does (**Show Videos** and **Show
  Photos** when videos went to a folder of their own). An import that was stopped, lost its
  source or a destination, filled a volume, or had failures says how in one line, in the words of
  the window's own result, and offers **Open Import** instead. No pill shows while the Import window
  is open; a card that goes in while an import runs with the window closed is announced as usual.
- Quitting while an import runs (Pica › Quit, Command-Q, or closing the last window) asks first:
  `An import is running`, `61 of 161 items are copied. Stopping keeps them; the rest stay on the
  card.` (or in the folder, by name), with **Keep Importing**, the default, and **Stop and Quit**,
  which stops the import as Stop does and quits once it has. Escape keeps importing. A quit the
  system forces, such as logging out, stops the import as Stop does without asking. With no import
  running, quitting is as before.

### Settings

- Command+`,` (or Pica > Settings…, or Settings… in the navigation and context menus) opens a
  standalone Settings window on macOS (falling back to an in-window dialog where secondary windows
  are unavailable).
- **When Pica opens**: choose between Last opened folder (default), Default folder (system Pictures
  by default, with Choose… and Pictures reset), or Empty window.
- **Toolbar**: where the photo toolbar sits, remembered between runs: **Floating** (default), near
  the bottom of the stage, or **Top Bar**, in the macOS top bar (see Floating toolbar and menus).
- **Thumbnail cache**: shows local disk cache usage and thumbnail count with a **Clear Cache**
  button, plus a persisted maximum cache size limit (`256 MB`, `512 MB` default, `1 GB`, or `2 GB`)
  that prunes the oldest thumbnails automatically when exceeded.
- **Lens profiles**: lets the user choose **Distortion alignment** (**Lightroom** default to match
  Lightroom Classic, or **Camera** to match the camera's in-camera JPEG on Sony E-mount metadata
  distortion tables), and shows whether the optional Lensfun fallback database is installed (with
  lens count and database date) alongside **Download** / **Update** / **Remove** controls. Nothing
  is bundled or fetched until the user asks.
- View toggles (**Folders Sidebar**, **Inspector**, **All Photos**, **Filmstrip**, **Show
  Clipping**, **Keep Toolbar Visible**, **Group RAW + JPEG**, and **Default in Pair**) live in the
  **View** menu bar rather than in Settings.

### Updates

- A released Pica keeps itself up to date from its GitHub releases, starting with the first one:
  Sparkle on macOS and WinSparkle on Windows check daily, offer a newer version with that release's
  notes from `CHANGELOG.md` (embedded into the appcasts via `nsgo build -release-notes`), and
  install it once its signature matches the key in `nsgo.yaml` ([releasing.md](releasing.md)).
- Pica > Check for Updates… checks at once. Development builds update nothing and leave the item out.
- **Release Notes** (`Pica > Release Notes…` in the application menu and `Release Notes…` in the
  top bar's `•••` menu) opens a standalone Release Notes window (falling back to a modal dialog where
  secondary windows are unavailable) displaying the embedded `CHANGELOG.md` history with per-version
  filtering and a link to the web releases page (`pica.flintwright.com/releases`). It is menu-only and
  never pops up automatically on launch.

### Floating toolbar and menus

So users never have to remember keyboard shortcuts, Pica puts the folder, the view switch and one
menu in the top bar, and the photo's controls in a floating glass pill:

- **Top bar: sidebar toggle, title, view switch and `•••`**: anchored along the top bar in the same vertical
  alignment as the window controls. The circular glass Folders sidebar toggle (`B`) is one button,
  at the open sidebar's top-right and right beside the window controls while the sidebar is closed,
  sliding between the two at the same height as the sidebar opens and closes (staying visible in
  windowed mode, including on an empty window, and auto-hiding with the HUD in full screen while
  the sidebar is closed). Beside it, in the exact same position across single-photo and grid
  modes, the folder's name is the window's title, plain text as a document's title is in Preview
  and not a control, with the position under it (`3 / 24` in photo view, `24 photos` in grid
  view); the title keeps room for the widest of those, so switching views or stepping never moves
  what follows it. After the title, a glass pill holds the segmented Single Photo / All Photos
  switcher (`G`), and the row's last pill the window's one `•••` menu: the photo's Copy, Copy File
  Path, Show in Finder and Move to Trash (in single-photo view), Parent Folder, Previous/Next
  Folder, Sibling Folders, Subfolders, Folders Sidebar, Inspector, Filmstrip, Full Screen, Keep
  Toolbar Visible, Group RAW + JPEG, Default in Pair, First/Last Photo, Open, Open Folder, Settings
  and Release Notes.
- **Bottom photo toolbar**: centered near the bottom of the photo stage (centered under the photo
  when either sidebar is open, and above the filmstrip when it is open). It holds previous/next
  navigation, zoom out / Fit↔100% toggle / zoom in, rotate left/right, and a paired RAW ↔ JPEG/HEIF
  switcher menu (`R`) when viewing a grouped pair. The filmstrip (`T`) and the photo's actions are
  in the top bar's `•••`; Windows' and Linux's title bars have no `•••`, so there the toolbar ends
  in a photo actions menu (`•••`) with Copy, Copy File Path, Show in Finder, Keep Toolbar Visible,
  and Move to Trash. Narrow windows fold rotate into `•••` and narrow the title so the bar never
  overflows. Info and RAW profile controls live in the right Inspector sidebar rather than the
  floating bottom bar.
- With **Toolbar** set to **Top Bar** in Settings, the photo toolbar sits in the macOS top bar
  instead, left-aligned in the top bar's row between the view switch and `•••`, split into pills of
  the view switch's height and shape `8 pt` apart: previous/next, zoom (or a clip's controls),
  rotate and the RAW + JPEG switcher. Their tooltips and menus open below them, and they fade in
  and out with the title and the view switch; the photo is then free of controls. A clip's
  scrubber there fits the room the bar leaves it, from `80 pt` to `200 pt`. Where the bar is too
  narrow for the title, the view switch and the whole toolbar, rotate folds into `•••` and the
  title narrows; where it is too narrow even for all compact, the toolbar floats over the stage as
  by default. Windows' and Linux's own
  title bars keep it over the stage.
- On a clip, the bottom toolbar holds previous/next, Play/Pause (`Space`), the elapsed time, a
  scrubber, the clip's length and Mute (`M`) in place of zoom and rotate, all off on a clip that
  can't play; the Photo and context menus hold Play/Pause and Mute in place of rotate. While a clip
  plays the toolbar fades as it does over a photo.
- Tooltips on buttons and rows in the menus show their keyboard shortcuts.
- In single-photo view, the top bar's title, view switch and `•••` and the bottom pill fade in
  together on pointer movement over the stage and fade out after 2 seconds of stillness (leaving
  zero timers running while idle), stay visible while any of their pills is hovered, focused, or has
  a menu open, and can be pinned visible via Keep Toolbar Visible (remembered between runs, also in
  the View menu). In grid view, the title, the view switch and `•••` stay visible and no bottom bar
  is shown.
- Right-clicking the stage opens a context menu for the photo's actions (or Open / Open Folder when
  empty).

## Performance targets

Measured on an Apple silicon Mac with a 24-megapixel JPEG unless stated. `TestPerformanceOnMac`
measures what a test inside the app can (`go tool nsgo test -target macos -run
TestPerformanceOnMac`, 60 JPEGs of 6016×4000 in a 1200×800 window); the last column is its result on
an M5 Pro on 2026-11-26.

| What | Target | Measured |
| --- | --- | --- |
| Launch from a double-click to the photo on screen | ≤ 300 ms | 275–304 ms (median 280) from the process's start, launched by `open -a` on an Apple silicon Mac (Apple M6) with a 4500×3000 JPEG; 220–236 ms when the executable runs directly. Of that, NSGo's start (main to the window's root) is 150 ms, and LaunchServices adds 40–60 ms before main |
| Next or previous photo when it was decoded ahead | ≤ one frame (16 ms) | decoded 260–290 ms before moving to it, so moving only changes which photo shows |
| Next or previous photo when it was not (a jump) | ≤ 150 ms | 51–64 ms |
| A clip's first frame after stepping to it | ≤ 0.5 s | 50–100 ms (median 83) from the step showing on screen to the first frame of a 10-second 4K HEVC MOV, ten arrivals, timed from a recording of the window at 60 fps (`./scripts/clip-evidence.sh`), on an M5 Pro on 2026-12-08; the player opens 102–106 ms after the key, on the host and in a Tart VM (`TestClipPlaybackOnMac`). A clip macOS can't decode says so in 226–250 ms |
| CPU while idle | ~0 (no timers, no redraws) | 0.02–0.04% of a core |
| Memory while moving through a folder of 1,000 photos | flat: only the current photo and its neighbors stay decoded | 106–261 MB physical footprint over 60 photos, without growing |
| Grid of 1,000 photos | scrolls at the display's frame rate; thumbnails appear as they come into view | not measured yet |
| Grid of 2,000 photos with 100 clips | scrolls at the display's frame rate, its thumbnails not yet made (cold) and made (warm); clips' tiles never wait on the main thread | cold 58.9–59.5 fps, warm 59.6 fps at 60 Hz (p95 19.2–20.7 ms, 1.0–4.8% of frames dropped), down through cells never shown and back up with every clip's thumbnail on disk; main without clip thumbnails on the same folder 59.7–59.8 and 59.8–59.9 fps. In the folder of the 12 test files, the 8 clips' tiles all show 325–370 ms after the grid opens cold. `TestGridScrollingWithClipsOnMac` and `TestClipThumbnailsOnMac`, two runs each in a Tart VM on an M5 Pro on 2026-12-08 |
| Import: reading a source | ≤ 3 s per 1,000 files | 0.54–0.59 s from Import on the card's row to the browser for 1,000 files (900 JPEGs, 100 with a RAW beside them) on a fake exFAT card, first read; 0.17–0.19 s read again. `TestImportReadingSpeedOnMac` in a Tart VM on an M5 Pro on 2026-12-07 |
| Import: judging what is new | ≤ 1 s for 2,000 items against a local folder | 1–14 ms for 2,000 photos against a local Photos folder that holds 1,000 of them (the plan alone, after the read and again after a change of layout); 128–144 ms from choosing a layout in the Organize popup to the plan landing, its ticks taken and the list listed again. `TestImportPlanningSpeedOnMac`, three runs in a Tart VM on an M5 Pro on 2026-12-07 |
| Import: copying | where the card or the network is the limit, an import without verification is at least 90 % of `cp -p`; verification reads every copy back, so it costs about as much again | to a share over gigabit Ethernet, 81.6 MB/s without verification and 43.8 MB/s with it, against 64.6 MB/s for `cp -p`; to the internal SSD, where neither is the limit, 817 and 649 MB/s against 1,889 MB/s. 80 files (629 MB) from an exFAT disk image. On a share, verification reads from the server: reading back a 128 MiB copy received 133.9 MiB, where reopening it without bypassing the cache received none. `TestImportSpeedOnVolume` on 2026-12-07 |
| Import: scrolling the browser | the display's frame rate | 59.4–59.7 fps at 60 Hz over 2,000 tiles with their boxes across 20 days (p95 19.3–19.5 ms, 0.8–1.5% of frames dropped). `TestImportScrollingOnMac`, same VM and date |
| Download size (macOS) | ≤ 30 MB (including GPU-accelerated RAW engine) | 13.2 MB base app (~4 MB DMG) + ~16 MB `libpica_raw.dylib` (~7.6 MB compressed) |

Camera RAW photos are measured with `TestRawMasterSpeedOnRAWs` (headless, the viewer's own
scheduling with the real engine; `PICA_RAW_PERF` lists RAWs, `PICA_RAW_PERF_BASELINE=1` measures
without masters): 33-megapixel Sony A7 V ARWs read from a NAS over SMB, in a 1512×900 window at 2×
(fits of about 2730 px), on an M5 Pro on 2026-12-03. "Before" is the same run without masters
(half-size developments at up to 2560 px, as before 2026-12-03). Every first read of a file is cold.

| What | Target | Measured with masters | Before masters |
| --- | --- | --- | --- |
| RAW developed before (its master cached), first photo at launch | ≤ 150 ms | 101–105 ms | 517 ms (developed again) |
| RAW developed before, stepping on as soon as the last one shows | ≤ 150 ms | 0–118 ms (median 41–44) | 432–436 ms |
| Next RAW after a moment on the current one | ≤ one frame | 0–10 ms: developed ahead | 0 ms |
| RAW never developed, first photo at launch | ≤ 1.5 s to the developed photo; its preview at once | 1.30–1.56 s, sharp | 1.06 s, softer |
| Stepping through RAWs every 100–300 ms, cached | each shows developed as it lands | 4 of 4 developed as they landed; the last 0 ms after the last step | none developed while stepping; the last 505–519 ms after it |
| Stepping through RAWs every 100–300 ms, never developed | previews while stepping; the last developed after the last step | the last 1.25–1.30 s after it | the last 1.00–1.27 s after it |
| Memory while developing new RAWs | flat | 0.99–1.01 GB physical footprint once settled (4 s after the last photo): a second after its last development the engine gives back what it made of the photo and keeps only its decode | 1.2–1.5 GB |
| Memory while browsing cached RAWs | flat | 0.60–0.68 GB physical footprint, in the same run after the sessions that developed | 1.2–1.5 GB |

Jumps to RAWs whose previews are small are measured with the showcase's `jumps` scene
([showcase.md](showcase.md), `jump_waits_ms`): 24-megapixel Fujifilm X-T2 RAFs (1920 px previews)
never developed, read into the system cache beforehand, in a 1760×990-point window at 2×, on an M5
Pro on 2026-12-05.

| What | Target | Measured | Before 2026-12-05 |
| --- | --- | --- | --- |
| Jump to a RAW never developed whose preview is small | ≤ 150 ms, its preview filling the window | 30–45 ms | 302–497 ms: ImageIO developed the RAF |

## Not in v1

Editing of any kind (crop, adjust, metadata, trimming clips), playing clips on Windows and Linux,
libraries, albums or catalogs, cloud sync, sharing to services, printing, slideshows (an issue),
and the v2 culling features.
