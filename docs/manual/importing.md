---
title: Importing from Cards & Folders
description: Open the Import window from a camera card or a folder, choose where photos and videos go, browse them by day, pick what to import with ticks and filters, check shots with Quick Look, and import them, verified, trying again what failed, with the card ejected when it's done, following the import from the main window.
order: 6
---

# Importing from Cards & Folders

The **Import** window shows everything on a camera card, or in a folder, by the day it was shot, so you can look through a shoot and pick what to import before it leaves the card. Pica then copies what you picked into the folders you choose, checks every copy, and ejects the card. It copies files as they are and changes nothing on the card; it keeps no library, only a list of what it has imported, so it can tell what's new the next time.

![The Import window browsing a camera card: the From, To and Options sections on the left, the filter bar over ticked tiles grouped under day headers that say where each day lands, and what would be imported in the bottom bar beside Cancel and Import 25 Items](./images/importing-window.webp)

## Opening the Import Window

- **From the stage pill**: When you insert a card (or open Pica with one already in), a floating pill appears near the top of the stage for 8 seconds naming the card and how many photos and videos it holds—counting each RAW + JPEG pair as one photo, and staying quiet if the card is empty. Click **Import…** to open the window on that card, hover to keep the pill up, or click **×** to dismiss it. The pill never steals focus or keyboard shortcuts, hides when the card is pulled or ejected or when the Import window opens, and does not appear while the Import window is already open.
- **From a card's sidebar row**: Click the **Import** button on the card's row under **Devices** in the Folders sidebar (it sits just before **Eject**). The window opens with that card as its source. While an import from the card runs, the row shows its progress instead, and clicking it brings the window back (see [While an Import Runs](#while-an-import-runs)).
- **From the menu**: Choose **File → Import…** (`⇧⌘I`). Pica picks the card that's in; with no card, it reopens the folder you last imported from, if it's still there. With neither, the window says there's nothing to import from and offers **Choose Folder…**.

![Floating stage pill showing a newly inserted camera card's name, photo and video counts, and Import button](./images/importing-card-pill.webp)

The Import window is a window of its own. Opening it again brings the same window to the front.

## Choosing a Source

The **From** section at the top of the window's sidebar holds:

- **The source popup**: Every card that's in, the last five folders you chose, and **Choose Folder…** to pick another. Pica remembers your folders between runs.
- **Include subfolders**: On by default, so every folder below the source is read, such as a card's `DCIM/100MSDCF` and its video folders. Turn it off to read only the files directly in the chosen folder.

Changing either one reads the source again. While Pica reads, the window shows how many files it has gone through; switching sources or closing the window stops the read at once. Cards going in or out update the popup, and if you pull the card the window is showing, it says the card is no longer connected.

## Choosing Where Imports Go

The **To** section, under **From**, says where your photos and videos go:

- **Photos**: The folder photos are imported into, on this Mac or on a connected network share. Until you choose one, it reads **Choose Folder…**; the popup then keeps the last five folders you chose.
- **Videos**: Shown when the source holds a video. Videos go **With the photos** until you choose a folder of their own; the popup can always send them back with the photos.
- **Organize**: How the files are sorted inside those folders, for photos and videos alike:

  | Choice | A photo taken on December 6, 2026 lands in |
  | --- | --- |
  | **By year and date** (the default) | `2026/2026-12-06` |
  | **By date** | `2026-12-06` |
  | **In one folder** | the folder named in the field under it, such as `Trip` |

Under the section, Pica shows how much room is left on the drive, with one line for each drive when photos and videos go to different ones. Once a Photos folder is chosen, each day's header shows where that day lands, such as `→ 2026/2026-12-05`.

If something keeps the import from starting, a banner at the top of **To** says so, and **Import** stays off until it's sorted out:

- **"Photos NAS" is not connected**: A folder you chose is on a network share or a drive that isn't connected. Connect it in Finder, and Pica picks it up as soon as it's back, or choose another folder.
- **2.2 MB ticked, 1.6 MB free**: The drive doesn't have room for everything ticked. Untick some, or choose a folder on another drive.

![The Import window with a banner at the top of To saying 2.2 MB are ticked and 1.6 MB are free, and Import turned off](./images/importing-no-room.webp)

Pica checks every file against the folders you chose and against its import history, so it knows what is new, what you've imported before (even if you've since deleted it), and what's already in the destination. It checks again whenever you change a folder or the layout, without holding up the window; with no Photos folder chosen, it goes by the history alone.

## Browsing by Day

Photos and videos are grouped by the day they were taken, oldest first. Each day's header shows its box, its date and how many photos and videos it lists, and stays pinned at the top while you scroll through that day.

- **Tiles** show each item's thumbnail, its box and its file name. A RAW + JPEG pair shows as one tile with a **RAW+J** badge.
- **Videos** show a play mark and their length (or their file size when the clip doesn't record one).
- **Tile size**: Drag the slider at the left of the bottom bar. The columns follow the window's width, and Pica remembers the size.

Thumbnails load only for the rows on screen and just around them, so even a full card scrolls smoothly.

## Picking What to Import

Everything new is ticked when the window opens. What gets imported is what is **ticked and listed**, and the bottom bar always sums it up, such as `412 photos, 6 videos · 18.3 GB`.

- **A tile's box** ticks or unticks it. Unticked tiles turn dim.
- **Several at once**: Highlight tiles (see below), then click the box of any one of them, or press `Space`: every highlighted tile follows, ticked if that tile was unticked and unticked if it was ticked.
- **A whole day**: Click the box in the day's header. It shows whether all, some or none of the day is ticked, and the header counts what's ticked, such as `3 of 8 photos`.
- **Everything listed**: **Tick All** and **Untick All** at the right of the filter bar.

The filter bar over the tiles decides what is listed, without changing any tick:

- **New** lists only what you haven't imported yet; **All** adds what you have. Under **All**, those are dim and marked **Imported**, and start unticked. Tick one to copy it again: to bring back a copy you deleted by mistake, or to import a card to a second place. A photo whose copy is still in its folder can't be ticked: there is nothing to copy.
- **RAW**, **JPEG** and **Video** list each kind; **JPEG** stands for every processed photo, HEIF and PNG too. Turn one off to leave that kind out: with **JPEG** off, a RAW + JPEG pair is imported as its RAW alone.

Each filter shows how many items it would list. If there's nothing new on the source at all, the window says **Everything here is already imported**; click **Show All** to see it all anyway. If the kinds you chose list nothing, it says **Nothing here matches these filters**.

Your ticks stay as you switch filters or change where imports go, except that a photo found to be already in its folder loses its tick. Reading the source again (choosing another source, switching **Include subfolders**, or putting the card back in) starts over with everything new ticked.

![Picking in the Import window under All: photos already in the Photos folder dim and marked Imported, one new photo unticked, the first day's box showing some of it ticked, and what will be imported in the bottom bar](./images/importing-pick.webp)

## Highlighting & Quick Look

Highlight tiles the way you would in Finder:

| Action | How |
| --- | --- |
| Highlight one tile | Click it |
| Highlight a range | Click the first, then `⇧`-click the last |
| Add or remove a tile | `⌘`-click it |
| Move the highlight | `←` `→` `↑` `↓` (up and down keep the column across days) |
| Extend the highlight | `⇧` + arrow keys |
| Highlight everything | `⌘A` |
| Tick or untick the highlighted tiles | `Space`, or a highlighted tile's box |
| Clear the highlight | `Esc` |
| Quick Look | Double-click a tile, or `⌘Y` |

The browser scrolls to keep the highlight in view as the arrow keys move it. Quick Look opens on the highlighted tile (or the first one), with the rest of the source beside it in the panel. For a RAW + JPEG pair it shows the RAW.

Changing the filters keeps only the highlighted tiles that are still listed.

![A range of tiles highlighted in the Import window, with the count in the bottom bar](./images/importing-highlight.webp)

## Importing

The **Options** section, under **To**, sets how an import goes:

- **Verify copies** (on by default): Pica reads each copy back from the destination and checks it against the original, byte for byte, before counting it as imported. It takes about as long again as the copying.
- **Eject card when done** (on by default, shown for a card): Once everything is imported, Pica ejects the card, so you can take it out. If anything failed, the card stays in.

Click **Import N Items** in the bottom bar, or press `Return`. It's off while nothing is ticked, until you choose a Photos folder, while a banner stands in **To**, and while Pica is still reading the source or checking it against the destination. **Cancel** closes the window.

While the import runs:

- Each tile is marked as it goes: a ring while it waits, a filling circle while it's copied, and a tick once it's copied (and verified). Each day's header names the file being copied, then says how much of the day is copied.
- The bottom bar shows how many items and how much of the size are copied, a progress bar, the speed and the time left, and **Stop**.
- The From and To sections and the filter bar are locked, and your Mac stays awake (its display can still sleep).
- You can close the window: the import goes on, and choosing **File → Import…** again (or clicking the card's row) shows it where it is. See [While an Import Runs](#while-an-import-runs).

![An import under way: the first five tiles ticked, the first day's header counting what's copied, the rest waiting, and the progress, speed and time left in the bottom bar](./images/importing-run.webp)

Each file is written beside its destination under a temporary name and renamed into place only once it's complete (and verified), so a folder never holds half a photo. Click **Stop** to end the import early: what's copied stays, and the file being copied is removed. If the card is pulled out, the destination is disconnected or it runs out of room, the import ends the same way, and the bottom bar says what happened and how much was imported.

When it's done, the bottom bar says what was imported, its size and how long it took, that every copy was verified, and that the card was ejected:

![An import done: every tile ticked, each day copied and verified, and the bottom bar saying 12 photos and 1 video imported, verified and the card ejected, with Done, Show Videos and Show Photos](./images/importing-done.webp)

- **Show** opens the newest day you imported in the main window's grid and closes the Import window, and says what it opens:
  - **Show Photos** after an import of only photos, and **Show Videos** after one of only videos.
  - **Show Photos and Videos** when videos go in the same folders as photos: it opens whichever day is newer, a clip's or a photo's.
  - **Show Videos** and **Show Photos** when videos have a folder of their own, each opening its own newest day.

  The thumbnails you saw in the Import window come along with the photos and videos, so the grid shows them at once, and the clips play there.
- **Done** closes the window.

If some files couldn't be copied, the bottom bar says how many failed and that they're still on the card, and the card isn't ejected. A **Failed** chip joins the filter bar, chosen, so the browser lists just those items, each marked; turn it off to see the rest again. Click **Try Again** to copy only the files that failed. Once they're all imported, the chip goes, the card is ejected if **Eject card when done** is on, and the Show is back.

![An import with two photos failed: the Failed chip chosen in the filter bar, the two photos marked with an exclamation point, and the bottom bar saying 6 of 8 imported and 2 failed, still on the card, with Done and Try Again](./images/importing-failed.webp)

Hold the pointer over a failed tile's mark to see why it failed: the copy didn't match the original when it was checked, Pica couldn't read it or write it to its folder (or isn't allowed to), there was no room left for it, or its card or folder was disconnected. VoiceOver reads the same reason on the tile.

Everything you imported is in Pica's import history, so the next time you open this card, **New** lists only what was shot since.

## While an Import Runs

You can close the Import window and go on looking at photos. When you import from a card, its row under **Devices** in the sidebar keeps count of the items done out of all of them, with a ring that fills as they go, in place of the Import and Eject buttons. Click the row to bring the Import window back. The card can't be ejected until the import ends.

![The main window during an import: the card's row under Devices saying 6 / 13 with a ring a little under half full, in place of the Import and Eject buttons](./images/importing-row.webp)

When the import ends with the Import window closed, a pill at the top of the main window says so for a few seconds, like the one that announces a card. Click **Show** to open the newest day you imported in the grid, or **Show Videos** or **Show Photos** when videos went to a folder of their own. If the import was stopped, lost its card or destination, ran out of room or had failures, the pill says what happened, as the Import window would, and **Open Import** opens the window to see it. The row goes back to its buttons, or goes away with the card if it was ejected.

![The pill at the top of the main window after an import: Imported 12 photos and 1 video, with Show Videos, Show Photos and a close button](./images/importing-finished.webp)

### Quitting During an Import

If you quit Pica (**Pica → Quit Pica**, `⌘Q`, or closing its last window) while an import runs, Pica asks first, saying how much is copied:

- **Keep Importing** (or `Return` or `Esc`) goes on with the import.
- **Stop and Quit** stops the import as **Stop** does, so what's copied stays and no half-written file is left behind, then quits.

![The question shown when quitting during an import: An import is running, 6 of 13 items are copied, stopping keeps them and the rest stay on the card, with Keep Importing and Stop and Quit](./images/importing-quit.webp)

If your Mac logs out or shuts down during an import, Pica stops it the same way without asking.

## Speed

Reading a card of 1,000 files takes about half a second, checking 2,000 photos against a folder on this Mac takes about a hundredth of a second, and the browser keeps up with a 60 Hz display while scrolling through 2,000 tiles. Importing to a network share over gigabit Ethernet runs at the network's pace, a little faster than the `cp` command copies the same files, and verifying reads each copy back from the share, which takes about as long again. See [Performance targets](https://github.com/jiaz/pica/blob/main/docs/requirements.md#performance-targets) for how it's measured.
