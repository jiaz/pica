---
title: Inspector & Histogram
description: Analyze exposure, tonal zones, shadow/highlight clipping, color profiles, and EXIF metadata in Pica's right sidebar.
order: 3
---

# Inspector & Histogram

Press `I` (or `⌘I`, or click the top-right inspector button) to toggle Pica's right sidebar. Each section collapses and expands independently, and its open/closed state is remembered between sessions.

## Histogram & Clipping Warnings

The **Histogram** section at the top of the Inspector displays a Lightroom-style RGB + luminance histogram computed lazily from the displayed color-managed image (or directly from the developed RAW frame, updating live when you change RAW profiles or lens correction).

- **Additive 7-color RGB curves**: Red, Green, Blue, Yellow, Magenta, Cyan, and neutral overlap drawn over a soft luminance silhouette.
- **Five tonal zones**: hovering over the graph highlights **Blacks**, **Shadows**, **Exposure**, **Highlights**, or **Whites** along with the level percentage.
- **Live RGB pixel probe**: hovering over the photo displays live `R`, `G`, and `B` percentages beneath the histogram; moving away returns to the camera exposure summary (`ISO`, focal length, aperture, and shutter speed).
- **Shadow & highlight clipping overlays**:
  - The upper-left and upper-right triangles light up in the clipped channel color(s) (or white when all three channels clip).
  - Hover either triangle to preview clipped areas temporarily on the photo.
  - Click either triangle—or press `J` (**View → Show Clipping**)—to toggle blue shadow and red highlight clipping overlays on the stage.

## Basic Adjustment & Lens Correction

On RAW photos, the Inspector provides quick access to:

- **Basic Adjustment** (`P`): switch camera color profiles in place.
- **Lens Correction**: toggle **Enable Profile Corrections** on or off, inspect the matched profile name and source (`Adobe Profile`, `Built-in`, or `Lensfun`), or download the optional Lensfun fallback database when no profile matches.

## Info

The **Info** section summarizes what the file records about itself:

- **File**: folder, file size, pixel dimensions (and megapixels), format, paired file (when RAW + JPEG grouping is enabled), active RAW profile, active lens correction, and embedded ICC color profile / color space—plus a one-click **Copy File Path** icon in the section header.
- **Camera**: camera make and model, lens, focal length (with 35 mm equivalent when recorded), aperture, shutter speed, ISO, exposure bias, and flash state.
- **Taken**: capture date and time (with time zone when present).
- **Location**: GPS coordinates when embedded in the file.
