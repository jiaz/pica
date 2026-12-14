---
title: Browsing, Views & Folder Management
description: Open folders directly, master the auto-hiding HUD, pin favorite folders to Places, browse and eject camera cards, scrub with Filmstrip and Grid, zoom up to 1600%, manage RAW + JPEG pairs, and play video clips.
order: 1
---

# Browsing, Views & Folder Management

Pica treats every folder on your drive or NAS as a ready-to-browse shoot. No catalog import is required, and Pica never writes sidecar files into your photo directories.

## Opening Photos & Folders

Open images in whichever way fits your workflow:

- **Finder / File Manager**: Double-click any supported photo, or right-click and choose **Open With → Pica**. On a Mac, **Open With** offers Pica for MP4, MOV, M4V and AVI clips too; double-clicking a clip still opens it in QuickTime Player, or whichever app your Mac opens that kind of video with, since Pica never takes over as a clip's default app. AVCHD's MTS and M2TS, MXF and CRM clips aren't in **Open With**, because listing Pica there would make it their default app; open them from Pica's window instead.
- **Drag and Drop**: Drag a single photo, a clip on a Mac, or an entire folder onto the Pica window or Dock icon.
- **File Menu & Shortcuts**: Press `⌘O` (**File → Open…**, or **Open…** in an empty window) to pick a photo, or on a Mac a video clip, or `⇧⌘O` (**File → Open Folder…**) to open a directory.
- **Command Line**: Run `open -a Pica /path/to/photo.arw` or `open -a Pica /path/to/folder`.

When you open a single photo, Pica automatically loads all supported photos in its folder in **Finder's natural sort order** (`IMG_2` comes before `IMG_10`, case-insensitive). Two neighboring photos on each side are decoded ahead of time so stepping with arrow keys never flashes a blank frame. With the filmstrip open, they wait until its thumbnails have loaded, so on a NAS the strip fills first.

## Single Photo Stage & Floating HUD

Single Photo mode opens full-bleed on a neutral dark canvas with nothing obscuring the frame:

- **Stepping**: Press `→` / `←` (or `Space` / `⇧Space`) to move one photo at a time, and `Home` / `End` to jump to the first or last photo in the folder.
- **The top bar**: After the sidebar button, the folder's name is the window's title, as a document's is in Preview, with your place under it (`1 / 8`, or `8 photos` in the grid). Beside it are the Single Photo / All Photos switch and the **`•••` menu**, the one menu for the window: the photo's Copy, Copy File Path, Show in Finder and Move to Trash; Parent, Previous and Next Folder, Sibling Folders and Subfolders; the Folders sidebar, Inspector, Filmstrip, Full Screen, Keep Toolbar Visible and Group RAW + JPEG; First and Last Photo; Open, Open Folder, Settings and Release Notes.
- **Auto-hiding floating HUD**: Move the pointer over the stage to reveal the top bar's controls and the bottom Liquid Glass **Photo Action toolbar** (previous/next, zoom, rotate, and the RAW/JPEG switch on a pair). Both fade away cleanly after **2 seconds** of stillness (leaving zero timers running while idle).
- **Toolbar in the top bar**: Prefer the photo clear of controls? In **Settings → Toolbar**, choose **Top Bar** and the Photo Action toolbar moves into the bar across the top of the window, between the Single Photo / All Photos switch and `•••`, as a row of small pills (previous/next, zoom and rotate), its menus opening downward.
- **Pinning the HUD**: If you prefer controls always visible, enable **View → Keep Toolbar Visible** (also in the top bar's `•••` menu). Your preference persists across restarts.
- **Right-click Context Menu**: Right-clicking anywhere on the photo opens quick access to Copy, Copy File Path, Show in Finder, Group RAW + JPEG, Switch RAW/JPEG, Rotate, Settings, and Move to Trash.

## Folders Sidebar & Pinned Places

Press `B` (or `⌘B`, or click the circular sidebar button at the top left) to toggle the left **Folders** sidebar in both Single Photo and Grid modes. It slides in from the window's left edge, and the photo eases to its new size beside it; the sidebar button slides along with it, from beside the window controls to the sidebar's top-right corner, and back as it closes. The Inspector (`I`) and the Filmstrip (`T`) slide in from their own edges the same way. With **Reduce Motion** turned on in System Settings › Accessibility › Display, they appear and go at once.

On macOS the sidebar and the Inspector are Liquid Glass, close in tone to the photo area, with a little of what is behind the window showing through. Across the top of the window runs a translucent bar holding the sidebar button, the folder's title, the view switch, `•••` and the Inspector button: zoom into a photo and the part above the photo area shows blurred under it. When you switch to another app, the bar turns solid and the glass goes flat, as in Finder and Preview.

The sidebar is split into up to three zones:

1. **Devices** (only while a camera card is mounted): One row per card, named after its volume (for example `UNTITLED`). See [Camera Cards](#camera-cards) below.
2. **Places** (fixed at the top): Quick shortcuts to **Pictures**, **Desktop**, **Downloads**, plus any **pinned favorite folders** you add (persisted between sessions).
   - **Pin a folder**: Hover any folder in **Navigation** and click its pin icon, right-click a folder and choose **Pin to Places**, click the `+` button in the **Places** header, or drag a folder straight from **Navigation** or **Finder** into **Places**.
   - **Reorder or remove**: Drag pinned items within **Places** to reorder them; hover and click remove (or right-click → **Remove from Places**) to unpin.
3. **Navigation** (independently scrollable): Lists the open folder and its sibling folders in natural Finder order, the open folder highlighted and its immediate subfolders indented beneath it. The section's header names the folder they are all in (the open folder's parent; with no folder open it reads **Navigation**), with an **up arrow** button beside the Open Folder button: click the arrow (or press `⌘↑`) to go up into that folder. A photo opened on its own, from Finder for example, opens its folder, so the header names that folder's parent at once. The list moves with it as soon as you click, even on a slow network drive, and never shows the previous folder's list in between. The header stays put as you scroll: on macOS the folders slide under it with a soft blur, and on Windows and Linux they fade out at the top edge. Right-clicking any folder, or the name in the header, also offers **Pin to Places**, **Copy Path** and **Show in Finder**.

> **Tip:** Even with the Folders sidebar closed, you can climb to the parent folder with `⌘↑` and step across sibling folders with `⌥⌘←` / `⌥⌘→`—or pick any sibling/subfolder from the top bar's **`•••` menu**.

![Pica All Photos contact grid with the left Folders sidebar: Places with a pinned folder, and Navigation headed by the parent folder Field Notes with its up arrow beside Open Folder, the open Yellowstone folder highlighted among its siblings](./images/browsing-sidebar-grid.webp)

### Camera Cards

Insert an SD or CFexpress card (or connect a camera that mounts as a disk) and a **Devices** section appears at the top of the sidebar, above **Places**. Pica recognizes a card as a local exFAT or FAT volume with a `DCIM` folder at its root that Finder shows, and notices it the moment macOS mounts it, without polling.

- **Browse a card**: Click its row to open the first folder inside `DCIM` that holds photos (such as `DCIM/100MSDCF`), or `DCIM` itself when none does. The row stays highlighted while you browse anywhere on the card, and **Navigation** shows the card's other folders.
- **Import**: Click the import button on the row, just before eject, to open the card in the [Import window](./importing.md).
- **Eject**: Click the eject button at the end of the row (or right-click the row and choose **Eject**). Pica leaves the card's folder first, so it never holds the card open, then ejects it. If another app is still using the card, a brief notice says it wasn't ejected and the row stays.
- **Show in Finder**: Right-click the row and choose **Show in Finder** to reveal the card's root.
- **Pulling a card**: If you remove a card without ejecting it, Pica closes its folder and the row disappears.

![The Folders sidebar with a camera card under Devices, browsing its DCIM/100MSDCF folder](./images/browsing-devices.webp)

## All Photos Grid & Filmstrip

- **All Photos Grid (`G`)**: Displays the entire folder as a responsive contact sheet with lazy-loaded thumbnails. Move selection with arrow keys, press `Return` or double-click to open a photo, and press `G` or `Esc` to return. Pica preserves your exact Grid scroll position when jumping back and forth within the same folder, and keeps the folder's Grid ready while you look at a photo, so `G` brings it back at once.
- **Bottom Filmstrip (`T`, or Filmstrip in the `•••` menu)**: Keeps a horizontal thumbnail strip along the bottom edge in Single Photo view with the current frame centered, making visual scrubbing across a shoot effortless.

![Single photo stage with the bottom Filmstrip and floating Liquid Glass toolbar](./images/browsing-filmstrip.webp)

![Animated walkthrough of instant arrow-key stepping, Filmstrip scrubbing, and All Photos Grid navigation](./images/demo-browse-grid.webp)

## Precision Zoom & Pan

Pica keeps zoomed pixels tack-sharp by automatically re-decoding the photograph at the exact displayed resolution (and upgrading camera RAWs to full-resolution sensor demosaicing past 1.25×). While you zoom, it decodes one size at a time and prepares each decode for your display's colors in the background, so even a 33-megapixel photo zooms and pans smoothly and sharpens as each decode lands:

| Action | Control |
| --- | --- |
| **Zoom to Fit** | `0` (never upscales small images past 100%) |
| **Actual Size (100%)** | `1` (one image pixel per screen pixel) |
| **Toggle Fit ↔ 100% at pointer** | Double-click anywhere on the photo |
| **Smooth zoom (Fit to 1600%)** | Trackpad pinch, `⌘` + scroll wheel, or `+` / `-` (`⌘+` / `⌘-`) |
| **Pan while zoomed** | Click-drag or two-finger trackpad scroll (edge-clamped) |

Moving to the next or previous photo automatically resets zoom to Fit.

## Grouping RAW + JPEG Pairs

If your camera writes both a RAW file and a companion JPEG or HEIF (`DSC01061.ARW` + `DSC01061.JPG`), enable **View → Group RAW + JPEG** (also in the top bar's `•••` menu and right-click context menu) so each shot appears once across Single Photo stepping, the Filmstrip, and the Grid.

- **Choose your default view**: Under **View → Default in Pair**, pick **JPEG** (default, fastest on cold folders) or **RAW** (opens straight into GPU RAW rendering).
- **Switch in place (`R`)**: Press `R`—or click the floating **`RAW` / `JPEG` / `HEIC` pill** in the bottom toolbar—to toggle the current frame immediately between its RAW and JPEG/HEIF files without losing your place or zoom.
- **Safe Move to Trash**: Pressing `⌘⌫` on a grouped pair trashes **only the currently displayed file** and reveals its companion file, so you never delete a RAW by accident when cleaning up JPEGs (or vice versa).

## Playing Clips

On a Mac, a folder's video clips sit among its photos in name order, so a card's or an import's clips are a step away: MP4, MOV and M4V, AVCHD's MTS and M2TS, AVI, MXF and Canon's CRM, the same kinds the [Import window](./importing.md) copies as video. A clip you find in Finder, Spotlight or Downloads opens in Pica with **Open With → Pica** or a drop on the Dock icon (MP4, MOV, M4V and AVI), a drop on the window or `⌘O` (every kind), and brings its folder along, as a photo does.

- **Arriving at a clip** shows its first frame, paused: the photo before it stays on screen until the frame is ready (about a tenth of a second for a 4K HEVC clip), so nothing flashes and nothing starts playing on its own.
- **Play and pause** with `Space`, a click on the picture, or **Play** in the bottom toolbar, which over a clip holds Play/Pause, the time played, a scrubber, the clip's length and **Mute** (`M`) in place of zoom and rotate. The toolbar fades 2 seconds after playing starts; move the pointer to bring it back.
- **Scrub** by dragging the scrubber: the picture follows, and a playing clip plays on from where you let go. The scrubber takes half the stage's width (the window beside its sidebars), so the wider the window, the finer you can place a long clip.
- **The end** leaves the clip paused on its last frame; play it again to start over.
- **Mute** holds for every clip, and between runs.
- **Stepping**: `→` / `←`, `Home` / `End` and `⇧Space` step from a clip as from a photo, playing or not; leaving a clip stops its picture and sound.
- **What works as on a photo**: Move to Trash, Show in Finder, Copy File Path, the Inspector and full screen. `⌘C` copies the clip's file, for pasting in Finder. Zoom, rotate, the histogram, clipping warnings and RAW profiles are for photos and are hidden or off on a clip.
- **A clip macOS can't play** (an Xvid or DivX AVI, a professional codec, a file with only sound, a damaged file) says **Pica can't play “name”.** with **Open in Default App**, which opens it in the app macOS gives that kind of file. `Space` then steps to the next item, as on a photo.

![A 4K clip paused on the stage with Play, the time played, the scrubber, its length and Mute in the bottom toolbar](./images/browsing-clip.webp)

In the Grid and the Filmstrip, a clip's thumbnail is its first frame with a play mark and its length, so clips stand out among the photos. In the Grid the play mark sits in the middle; in the Filmstrip, whose thumbnails are small, it sits beside the length in the corner, so the frame stays clear. A clip macOS can't play shows a gray tile with the play mark and its length (or its file size when it has none). Thumbnails of clips are made in the background as they scroll into view and kept with the photos' thumbnails, so a folder of clips scrolls as smoothly as one of photos, and clips you import keep the thumbnail the Import window showed. With clips in the folder, the Grid's toolbar counts them apart, such as `4 photos, 8 videos`.

![The Grid with photos and clips: clips show their first frame, a play mark and their length, and clips macOS can't play show a gray tile](./images/browsing-clip-grid.webp)

## Quick Actions

| Action | Shortcut | Behavior |
| --- | --- | --- |
| **Rotate Left / Right** | `[` / `]` | Non-destructive display rotation; never modifies the file on disk. |
| **Full Screen** | `F` (`Esc` to exit) | Hides window chrome for distraction-free viewing. |
| **Copy Photo & File** | `⌘C` | On macOS, copies both the file reference (paste into Finder) and image pixels (paste into chat/editors). |
| **Copy File Path** | `⌥⌘C` | Copies the full local path as plain text and shows a brief confirmation pill. Also available via the copy icon in **Inspector → File**. |
| **Show in Finder** | Menu / Context menu | Highlights the current file in Finder (or File Explorer / Linux file manager). |
| **Move to Trash** | `⌘⌫` | Moves the active file to Trash and advances smoothly to the next photo. |
