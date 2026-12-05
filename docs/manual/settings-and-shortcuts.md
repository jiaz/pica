---
title: Settings & Keyboard Shortcuts
description: Configure startup behavior, thumbnail cache limits, lens profiles, and look up every keyboard shortcut in Pica.
order: 4
---

# Settings & Keyboard Shortcuts

## Settings

Press `⌘,` (or choose **Pica → Settings…**) to open the Settings window.

### When Pica opens

Controls what appears when you launch Pica directly (opening a photo or folder from Finder or the command line always opens that target directly):

- **Last opened folder** *(default)*: reopens the folder you last browsed.
- **Default folder**: opens your Pictures folder or any custom folder you pick with **Choose…**.
- **Empty window**: starts on the clean "Open a photo" drop screen.

### Thumbnail cache

Pica caches thumbnails locally so large or network-attached folders open quickly.

- **Disk usage**: displays total cache size and thumbnail count, with **Clear Cache** to empty it immediately.
- **Maximum size**: choose `256 MB`, `512 MB` *(default)*, `1 GB`, or `2 GB`; the oldest thumbnails are pruned automatically above the limit.

### Lens profiles

- **Distortion alignment**: choose **Lightroom** *(default)* to match Lightroom Classic or **Camera** to match the camera's in-camera JPEG framing on Sony E-mount metadata distortion tables. See [RAW Rendering & Lens Correction](./raw-and-lens-correction.md#distortion-alignment-lightroom-vs-camera).
- **Lensfun database**: download, update, or remove the optional Lensfun fallback database (~0.5 MB, CC BY-SA 3.0).

## Updates & Release Notes

- **Pica → Check for Updates…**: checks GitHub Releases for signed updates via Sparkle (macOS).
- **Pica → Release Notes…**: opens the in-app Release Notes window listing every version's changes.

---

## Keyboard Shortcuts

### Navigation & Views

| Action | Shortcut |
| --- | --- |
| Next / Previous photo | `→` / `←` or `Space` / `⇧Space` |
| First / Last photo | `Home` / `End` |
| All Photos grid | `G` (`Esc` to exit) |
| Filmstrip | `T` |
| Folders sidebar | `B` or `⌘B` |
| Inspector sidebar | `I` or `⌘I` |
| Parent folder | `⌘↑` |
| Previous / Next sibling folder | `⌥⌘←` / `⌥⌘→` |
| Full Screen | `F` (`Esc` to exit) |

### Zoom & View Controls

| Action | Shortcut |
| --- | --- |
| Zoom to Fit | `0` |
| Actual Size (100%) | `1` |
| Toggle Fit / 100% at pointer | Double-click |
| Zoom In / Out | `+` / `-` (or `⌘+` / `⌘-`, pinch, `⌘`+scroll) |
| Rotate Left / Right (view only) | `[` / `]` |
| Show Shadow / Highlight Clipping | `J` |

### RAW & Pairs

| Action | Shortcut |
| --- | --- |
| Switch RAW / JPEG in grouped pair | `R` |
| Open RAW Profile picker | `P` |

### Files & App

| Action | Shortcut |
| --- | --- |
| Open Photo / Open Folder | `⌘O` / `⇧⌘O` |
| Copy Photo | `⌘C` |
| Copy File Path | `⌥⌘C` |
| Move to Trash | `⌘⌫` |
| Settings | `⌘,` |
| Close Window | `⌘W` |
