---
title: Inspector, Live Histogram & Clipping
description: Analyze exposure with Pica's Lightroom-style 7-color histogram, hover tonal zones and pixel RGB values, toggle clipping overlays, and inspect full EXIF & ICC metadata.
order: 3
---

# Inspector, Live Histogram & Clipping

Press `I` (or `⌘I`, or click the circular glass toggle button in the top-right corner, which stays put as the Inspector opens and closes) to slide in Pica's extensible **280 pt Right Inspector Sidebar** from the window's right edge. Its Liquid Glass surface matches the left Folders sidebar, and every section collapses and expands independently with its state remembered between sessions.

![Pica Right Inspector Sidebar showing the 7-color RGB Histogram, Basic Adjustment, Lens Correction, and EXIF File Info on a Sony A7 V RAW](./images/inspector-raw-histogram.webp)

## Live 7-Color Histogram

The **Histogram** section sits at the top of the Inspector and computes lazily only while visible (or while clipping overlays are active), adding zero overhead when closed. On RAW photos it reads directly from the developed GPU frame and updates live whenever you switch RAW profiles or toggle Lens Correction.

- **Additive 7-color RGB + Luminance**: Displays Red, Green, Blue, Yellow (`R+G`), Magenta (`R+B`), Cyan (`G+B`), and neutral overlap curves layered over a soft luminance silhouette.
- **Five interactive tonal zones**: Hover anywhere across the graph to highlight **Blacks**, **Shadows**, **Exposure**, **Highlights**, or **Whites** and see the exact tonal zone and level readout beneath the graph.
- **Live RGB pixel probe**: Move your cursor over the photograph itself to read live `R`, `G`, and `B` channel percentages under the pointer in real time. Moving off the stage returns the strip to the camera's resting exposure summary (`ISO`, focal length, aperture, and shutter speed).

## Shadow & Highlight Clipping Warnings

Check for crushed blacks or blown highlights in an instant using the two triangular clipping indicators in the upper corners of the Histogram:

- **Color-coded warnings**:
  - The **top-left triangle** lights up whenever shadow pixels clip to `0`—tinted in the specific clipped channel color(s), or **white** when all three RGB channels clip.
  - The **top-right triangle** lights up whenever highlight pixels clip to `255`—tinted in the clipped channel color(s), or **white** when all three channels clip.
- **Hover to peek**: Hover either corner triangle to temporarily preview clipped pixels on the stage without changing your persistent toggle.
- **Click or press `J` to toggle overlays**: Click either triangle—or press `J` (**View → Show Clipping**)—to paint **blue shadow clipping** and **red highlight clipping** overlays directly onto the photograph.

![Shadow and highlight clipping warnings active on Mount Rainier RAW with blue shadow and red highlight indicators](./images/inspector-clipping-overlay.webp)

## Basic Adjustment & Lens Correction

When viewing a camera RAW file, the Inspector surfaces two dedicated RAW sections directly beneath the Histogram:

- **Basic Adjustment (`P`)**: The **Profile** field shows the camera color profile in use. Clicking it, or pressing `P`, opens the **profile browser** in its place below the histogram: thumbnails of the photo in every profile, grouped by source (`Built-in`, `Adobe Raw`, `Camera Matching`, `Custom`), to preview with the pointer or `↑` / `↓` and choose with a click or `Return` (see [Browsing Profiles](./raw-and-lens-correction.md#browsing-profiles)). (Omitted on non-RAW photos, where `P` opens the Inspector and expands Basic Adjustment.)
- **Lens Correction**: Toggle **Enable Profile Corrections** on or off on GPU in real time, inspect the matched profile name and source (`Adobe Profile`, `Built-in`, or `Lensfun`), or click **Download Lensfun** when an unsupported lens needs the optional fallback database.

## EXIF, Camera & Color Profile Info

The **Info** section organizes everything the file records about itself into four scannable groups:

| Group | Details Shown |
| --- | --- |
| **File** | File name, folder path, file size on disk, exact pixel dimensions & megapixels, format, paired companion file (when **Group RAW + JPEG** is enabled), active RAW profile, active lens correction, and embedded ICC color profile / color space (`Display P3`, `Adobe RGB`, `sRGB`, etc.). Includes a **one-click Copy File Path icon** in the section header (`⌥⌘C`). |
| **Camera** | Camera make & model, lens model, focal length (with 35 mm equivalent when recorded), aperture, shutter speed, ISO, exposure bias, and flash state. On a RAW whose EXIF leaves out the lens or the ISO, they come from the camera's own notes in the file (an older Canon names its lens only there). |
| **Taken** | Capture date and time, including embedded time zone offset when recorded. |
| **Location** | Embedded GPS coordinates (latitude and longitude) when present. |

On a video clip, the Info section shows what a clip has: its name, folder, size, dimensions (upright, so a phone's portrait clip reads `1080 × 1920`), length and format, and under **Taken** when it was recorded. That's the date the clip records with its time zone, as iPhones write it; a clip without one shows its file's date, the date an import files it by. The camera rows, color profile and location are for photos and don't show on a clip, and neither do the Histogram, Basic Adjustment and Lens Correction sections.

![The Inspector on a 4K clip: its folder, size, 3840 × 2160, a length of 0:10, MOV, and the date it was recorded](./images/inspector-clip-info.webp)

> **Tip:** Both sidebars can stay open together on wide displays—browse your folder tree in the left **Folders** sidebar (`B`) while inspecting live histograms, lens correction, and EXIF in the right **Inspector** (`I`).

![Pica with both Folders Sidebar and Right Inspector open side by side on a 20 mm RAW architectural photograph](./images/inspector-dual-sidebars.webp)
