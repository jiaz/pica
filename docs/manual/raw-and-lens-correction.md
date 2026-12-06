---
title: RAW Rendering & Lens Correction
description: Progressive camera-profiled RAW rendering, color profiles, automatic lens correction, and Lightroom vs. Camera distortion alignment.
order: 2
---

# RAW Rendering & Lens Correction

Pica develops camera RAW files natively on your GPU via its built-in RAW engine (powered by `rawmakase-core`), pairing instant embedded-preview responsiveness with Lightroom-grade color profiles and lens geometry.

## Progressive RAW Pipeline & Disk Master Cache

1. **Instant preview**: When you step onto a RAW file for the first time, Pica shows the camera's upright embedded preview immediately so navigation never stalls. Smaller previews, such as Fujifilm's and Canon CR3's, fill the window just as the developed photo will.
2. **Progressive GPU develop**: Once you settle on a photo, Pica develops the RAW on GPU with your active camera profile and lens correction, smoothly replacing the preview with zero layout jump.
3. **Cached RAW masters**: Developed masters (up to 4096 px) are cached on disk (`~/Library/Caches/com.flintwright.pica/renders`), keyed by the file's content fingerprint, active camera profile, lens correction state, and distortion alignment mode. Revisiting a developed RAW renders from its cached master in ~40 ms without flashing the camera preview.
4. **Full-resolution zoom**: Zooming past the fitted size automatically upgrades to a full-resolution sensor demosaic.

## Camera Color Profiles

Open the **Inspector** (`I`) or press `P` to jump directly to **Basic Adjustment → Profile** on any RAW photo. Profiles are grouped by source:

- **Built-in**: `RAWmakase Color` and embedded DNG / Apple ProRAW profiles.
- **Adobe Raw**: locally installed Adobe Camera Raw profiles (`Adobe Color`, `Adobe Standard`, `Adobe Landscape`, `Adobe Vivid`, etc.) discovered automatically when Adobe Camera Raw / Lightroom is installed on your Mac.
- **Camera Matching**: camera-specific looks (such as Sony Creative Looks or Fujifilm Film Simulations).
- **Custom**: user `.dcp` / `.xmp` profiles placed in Pica's `camera-profiles` folder.

Switching profiles re-renders on GPU in place without re-decoding the sensor, and Pica remembers your preferred profile per camera model.

## Automatic Lens Correction

Lens distortion and vignetting correction is enabled by default for RAW photos and can be toggled in **Inspector → Lens Correction → Enable Profile Corrections** (or **Photo → Lens Correction**).

Pica resolves lens profiles in priority order:

1. **Adobe Lens Profiles (`.lcp`)**: automatically discovered from your local Adobe Camera Raw installation or Pica's `lens-profiles` folder.
2. **Camera / File Built-in Tables**: distortion, vignetting, and lateral chromatic aberration tables stored inside the RAW file or DNG opcodes (Sony, Canon, Nikon, Fujifilm, Olympus / OM System, Panasonic, Leica, etc.).
3. **Lensfun Fallback**: when neither an Adobe `.lcp` nor a camera built-in table matches, Pica offers a one-click download of the community **Lensfun** database (~0.5 MB, CC BY-SA 3.0) inside the Inspector or Settings. Nothing is downloaded unless you ask.

## Distortion Alignment: Lightroom vs. Camera

Some cameras—most notably **Sony E-mount interchangeable-lens bodies** (such as the Sony α7 V, α7 IV, and α7R series)—embed a 16-knot distortion table (`SubIFD 0x7037`) that Adobe Camera Raw / Lightroom Classic and Sony's in-camera JPEG processor scale differently:

- **Lightroom** *(default)*: applies the table using Adobe Camera Raw's standard `16384` scaling (`100%`), matching **Lightroom Classic** geometry so your RAW framing in Pica matches what you see when editing in Lightroom.
- **Camera**: applies Sony's stronger in-camera ISP scaling (`110.7%`, effective divisor `14800`) on interchangeable-lens Sony `0x7037` metadata distortion tables, aligning wide-angle RAW renders closely with your camera's own JPEG—ideal when comparing RAW + JPEG pairs side by side or culling against in-camera previews.

> **Note:** Fixed-lens Sony compacts (such as RX100 / ZV-1 series), Adobe `.lcp` profiles with their own calibrated polynomial models, and other camera makers (such as Canon RF/EF) are unaffected and keep their native calibration in both modes.

In both modes a photo is framed the same with or without the lens's Adobe `.lcp` profile installed: without it, Pica frames Sony's built-in table the way Lightroom frames the profile, which keeps that same table.

![Comparison of Sony ILCE-7M5 and FE 20-70mm F4 G at 20 mm showing Match Lightroom and Match Camera full frames side by side with 300% outer-right corner detail crops and an alignment grid across Correction Off, Match Lightroom, Match Camera, and In-Camera JPEG](./images/lens-distortion-alignment.webp)

### Changing Distortion Alignment

1. Press `⌘,` (or choose **Pica → Settings…**) to open **Settings**.
2. Under **Lens profiles**, set **Distortion alignment** to **Lightroom** or **Camera**.

![Pica Settings window showing the Distortion alignment control under Lens profiles](./images/settings-lens-profiles.webp)

Switching between **Lightroom** and **Camera** re-renders the open RAW immediately on GPU without re-decoding the sensor. Each mode maintains its own independent disk master cache entry, so toggling back and forth stays instantaneous.
