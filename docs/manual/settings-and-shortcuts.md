---
title: Settings, Updates & Keyboard Shortcuts
description: Configure startup behavior, thumbnail cache limits, lens profiles, automatic updates, Pica Preview on macOS and Windows, and look up every keyboard shortcut.
order: 5
---

# Settings, Updates & Keyboard Shortcuts

## Settings Window (`⌘,`)

Press `⌘,` (or choose **Pica → Settings…**, or open **Settings…** from the top bar's `•••` menu or the context menu) to configure Pica's core behavior. View toggles (`Folders Sidebar`, `Inspector`, `All Photos`, `Filmstrip`, `Show Clipping`, `Keep Toolbar Visible`, `Group RAW + JPEG`, and `Default in Pair`) live in the **View** menu bar so Settings stays clean and focused.

### When Pica Opens

Controls what appears when you launch Pica directly from Spotlight, Launchpad, or the Dock (double-clicking a photo in Finder or passing a path on the command line always opens that target directly):

- **Last opened folder** *(default)*: Reopens the folder you last browsed (falls back to the clean drop screen if that folder is no longer mounted).
- **Default folder**: Opens your `Pictures` folder or any custom folder chosen with **Choose…**.
- **Empty window**: Always starts on the quiet "Open a photo" drop screen.

### Toolbar

- **Photo toolbar**: **Floating** *(default)* shows the toolbar (previous/next, zoom and rotate) over the bottom of the photo as you move the pointer. **Top Bar** puts it in the bar across the top of the window, as a row of small pills between the Single Photo / All Photos switch and `•••`, so nothing covers the photo; it still fades with the rest of the top bar. In a narrow window rotate moves into `•••`, and in a very narrow one the toolbar floats over the photo again.

### Thumbnail Cache

- Displays current local disk usage and cached thumbnail count.
- **Maximum size**: Pick `256 MB`, `512 MB` *(default)*, `1 GB`, or `2 GB`. Oldest unused thumbnails are pruned automatically.
- **Clear Cache**: Empties the thumbnail cache immediately without affecting your photos.

### Lens Profiles

- **Distortion alignment**: Switch between **Lightroom** *(default, matches Lightroom Classic)* and **Camera** *(matches in-camera Sony JPEG framing on E-mount `0x7037` metadata tables)*. See [Distortion Alignment](./raw-and-lens-correction.md#distortion-alignment-lightroom-vs-camera).
- **Lensfun database**: Displays installation status, lens count, and database date, with one-click **Download**, **Update**, and **Remove** controls (~0.5 MB, CC BY-SA 3.0). Nothing is downloaded unless you ask.

## Updates, Release Notes & Pica Preview

- **Automatic Signed Updates**: Installed copies check daily for signed updates via **Sparkle** (macOS) or **WinSparkle** (Windows), showing curated release notes before installing. Choose **Pica → Check for Updates…** to check immediately.
- **In-App Release Notes**: Choose **Pica → Release Notes…** (or **Release Notes…** in the top bar's `•••` menu) to browse every version's changelog with version filtering and direct links to [pica.flintwright.com/releases](https://pica.flintwright.com/releases/).
- **Pica Preview (rolling builds for macOS and Windows)**: Want to test new features as soon as they merge to `main`? Install **Pica Preview** side-by-side (`Pica Preview.app`, mint icon, isolated preferences and silent background Sparkle updates) without touching your stable `Pica.app`:
  ```sh
  curl -fsSL https://github.com/jiaz/pica/releases/download/preview/install.sh | sh
  ```
  On Windows (x64), Pica Preview is an early **Testing** build whose features and performance have not been fully tested. It installs for your user beside a stable Pica and updates itself through WinSparkle. It is not code-signed, so SmartScreen asks before the first run (**More info → Run anyway**). Install it in PowerShell, or download [`pica-preview-windows-x64-setup.exe`](https://github.com/jiaz/pica/releases/download/preview/pica-preview-windows-x64-setup.exe):
  ```powershell
  irm https://github.com/jiaz/pica/releases/download/preview/install.ps1 | iex
  ```

## Privacy & Local-Only Guarantee

Pica runs entirely offline on your machine. It never uploads photos, never builds hidden cloud libraries, never writes sidecar files into your folders, and collects zero analytics or telemetry. Network requests occur **only** when checking GitHub Releases for app updates (Sparkle) or when you explicitly click **Download Lensfun**.

---

## Complete Keyboard Shortcuts

On Windows and Linux, use `Ctrl` in place of `⌘` and `Alt` in place of `⌥`.

> **Chinese / Pinyin keyboard layouts:** Pica also binds `【` and `】` for view rotation so `[` and `]` work seamlessly even when a Chinese input method is active.

### Navigation & Views

| Action | Shortcut |
| --- | --- |
| Next / Previous photo | `→` / `←` or `Space` / `⇧Space` |
| First / Last photo | `Home` / `End` |
| All Photos grid | `G` (`Return` to open, `Esc` to exit) |
| Bottom Filmstrip | `T` |
| Folders sidebar | `B` or `⌘B` |
| Right Inspector sidebar | `I` or `⌘I` |
| Parent folder | `⌘↑` |
| Previous / Next sibling folder | `⌥⌘←` / `⌥⌘→` |
| Full Screen | `F` (`Esc` to exit) |

### Zoom & View Controls

| Action | Shortcut |
| --- | --- |
| Zoom to Fit | `0` |
| Actual Size (100%) | `1` |
| Toggle Fit / 100% at pointer | Double-click |
| Zoom In / Out (up to 1600%) | `+` / `-`, `⌘+` / `⌘-`, pinch, `⌘` + scroll |
| Rotate View Left / Right (non-destructive) | `[` / `]` (or `【` / `】`) |
| Toggle Shadow / Highlight Clipping Overlay | `J` |

### Clips

| Action | Shortcut |
| --- | --- |
| Play / Pause the clip | `Space` or a click on the picture |
| Mute / Unmute clips | `M` |
| Previous / next item from a clip | `←` / `→` or `⇧Space` |

### RAW & Pairs

| Action | Shortcut |
| --- | --- |
| Switch RAW / JPEG in grouped pair | `R` |
| Open / close the RAW profile browser (Basic Adjustment) | `P` |
| Preview the previous / next profile (profile browser) | `↑` / `↓` |
| Choose the previewed profile (profile browser) | `Return` |
| Close the profile browser | `Esc` |

### Files & Application

| Action | Shortcut |
| --- | --- |
| Open Photo / Open Folder | `⌘O` / `⇧⌘O` |
| Import… (the [Import window](./importing.md)) | `⇧⌘I` |
| Copy Photo & File | `⌘C` |
| Copy File Path | `⌥⌘C` |
| Move to Trash | `⌘⌫` |
| Settings | `⌘,` |
| Close Window | `⌘W` |

### Import Window

| Action | Shortcut |
| --- | --- |
| Move / extend the highlight | Arrow keys / `⇧` + arrow keys |
| Highlight a range / add or remove a tile | `⇧`-click / `⌘`-click |
| Highlight all / clear | `⌘A` / `Esc` |
| Quick Look | `⌘Y` or double-click |
