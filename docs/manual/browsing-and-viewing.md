---
title: Browsing & Viewing
description: Navigate folders, switch views, zoom and pan, and work seamlessly with RAW + JPEG pairs.
order: 1
---

# Browsing & Viewing

## Opening Photos & Folders

Open photos or folders in whichever way fits your workflow:

- Double-click any supported photo in Finder, or choose **Open With → Pica**.
- Drag a photo or folder onto the Pica window or Dock icon.
- Press `⌘O` (**File → Open…**) for a file or `⇧⌘O` (**File → Open Folder…**) for a folder.
- Launch from Terminal: `open -a Pica /path/to/photo.arw`.

Opening a photo automatically loads its folder in Finder's natural sort order (`IMG_2` before `IMG_10`). Pica decodes the two neighboring photos ahead on either side so stepping through a shoot never flashes a blank frame.

## Views & Navigation

- **Single Photo** (`←` / `→` or `Space` / `⇧Space` to step, `Home` / `End` to jump to the first or last photo): displays the current image fitted to the window without upscaling past 100%.
- **Filmstrip** (`T`): toggles a thumbnail strip along the bottom edge for quick scrubbing.
- **All Photos Grid** (`G`): shows the entire folder as a lazy-loaded contact sheet. Use arrow keys to move the selection, press `Return` or double-click to open a photo, and press `G` or `Esc` to return. Your scroll position is preserved when re-entering the grid.
- **Folders Sidebar** (`B` or `⌘B`): toggles the left sidebar with **Places** (Pictures, Desktop, Downloads, plus your own pinned folders) and **Navigation** (parent, sibling folders, and subfolders).
  - Pin any folder by clicking its pin icon, right-clicking it, clicking `+` in **Places**, or dragging a folder from **Navigation** or Finder onto **Places**.
  - Even with the sidebar closed, press `⌘↑` for the parent folder and `⌥⌘←` / `⌥⌘→` to switch sibling folders.

## Zoom & Pan

- Press `1` for **Actual Size (100%)** and `0` for **Zoom to Fit** (double-click toggles between them centered on the clicked point).
- Pinch on a trackpad, hold `⌘` while scrolling, or press `+` / `-` to zoom from fit up to **1600%**.
- Drag or two-finger scroll to pan while zoomed in.
- Zoomed photos automatically re-decode at the displayed resolution so 100% inspection stays tack-sharp.

## Grouping RAW + JPEG Pairs

If your camera shoots RAW + JPEG (or RAW + HEIF), enable **View → Group RAW + JPEG** so each frame appears once across single-photo stepping, the filmstrip, and the grid.

- Choose which file opens first with **View → Default in Pair** (**JPEG** by default, or **RAW**).
- Press `R` (or click the **JPEG / RAW** pill in the bottom floating toolbar) to switch the current frame in place between its RAW and JPEG/HEIF files.
- Moving a grouped photo to the Trash (`⌘⌫`) deletes only the currently displayed file and reveals its companion.

## Quick Actions

- **Rotate view** (`[` / `]`): rotates display orientation without modifying the file on disk.
- **Full Screen** (`F`, `Esc` to exit): hides window chrome for distraction-free viewing.
- **Copy** (`⌘C`): copies both the file reference (for pasting into Finder) and image data (for pasting into other apps).
- **Copy File Path** (`⌥⌘C`): copies the full local file path as plain text.
- **Show in Finder** (`⌘R` / menu) and **Move to Trash** (`⌘⌫`).
