---
title: Importing from Cards & Folders
description: Open the Import window from a camera card or a folder, choose where photos and videos go, browse them by day, highlight a range, and check shots with Quick Look.
order: 6
---

# Importing from Cards & Folders

The **Import** window shows everything on a camera card, or in a folder, by the day it was shot, so you can look through a shoot before it leaves the card.

![The Import window browsing a camera card: the From and To sections on the left, and tiles grouped under day headers that say where each day lands](./images/importing-window.webp)

## Opening the Import Window

- **From the stage pill**: When you insert a card (or open Pica with one already in), a floating pill appears near the top of the stage for 8 seconds naming the card and how many photos and videos it holds—counting each RAW + JPEG pair as one photo, and staying quiet if the card is empty. Click **Import…** to open the window on that card, hover to keep the pill up, or click **×** to dismiss it. The pill never steals focus or keyboard shortcuts, hides when the card is pulled or ejected or when the Import window opens, and does not appear while the Import window is already open.
- **From a card's sidebar row**: Click the **Import** button on the card's row under **Devices** in the Folders sidebar (it sits just before **Eject**). The window opens with that card as its source.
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

Pica checks every file against the folders you chose and against its import history, so it knows what is new, what you've imported before (even if you've since deleted it), and what's already in the destination. It checks again whenever you change a folder or the layout, without holding up the window; with no Photos folder chosen, it goes by the history alone.

## Browsing by Day

Photos and videos are grouped by the day they were taken, oldest first. Each day's header shows its date and how many photos and videos it holds, and stays pinned at the top while you scroll through that day.

- **Tiles** show each item's thumbnail and file name. A RAW + JPEG pair shows as one tile with a **RAW+J** badge.
- **Videos** show a play mark and their length (or their file size when the clip doesn't record one).
- **Tile size**: Drag the slider at the left of the bottom bar. The columns follow the window's width, and Pica remembers the size.
- **What's there**: The bottom bar sums up the source, such as `412 photos, 6 videos · 18.3 GB`, and how many tiles are highlighted.

Thumbnails load only for the rows on screen and just around them, so even a full card scrolls smoothly.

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
| Clear the highlight | `Esc` |
| Quick Look | Double-click a tile, or `⌘Y` |

The browser scrolls to keep the highlight in view as the arrow keys move it. Quick Look opens on the highlighted tile (or the first one), with the rest of the source beside it in the panel. For a RAW + JPEG pair it shows the RAW.

![A range of tiles highlighted in the Import window, with the count in the bottom bar](./images/importing-highlight.webp)

## Speed

Reading a card of 1,000 files takes about half a second, checking 2,000 photos against a folder on this Mac takes about a hundredth of a second, and the browser keeps up with a 60 Hz display while scrolling through 2,000 tiles. See [Performance targets](https://github.com/jiaz/pica/blob/main/docs/requirements.md#performance-targets) for how it's measured.
