---
title: RAW Engine, Color Profiles & Lens Correction
description: Three-stage GPU RAW rendering, 4096 px disk master caching, Lightroom-compatible camera profiles, automatic lens correction, and Lightroom vs. Camera distortion alignment.
order: 2
---

# RAW Engine, Color Profiles & Lens Correction

Pica develops camera RAW files natively on your GPU via its built-in RAW engine (powered by `rawmakase-core` over Metal on macOS, DX12 on Windows, and Vulkan on Linux). It pairs instant embedded-preview responsiveness with Lightroom-grade color profiles and automatic optical lens correction—all with zero library import.

## Three-Stage Progressive RAW Pipeline

Opening and browsing high-resolution RAW shoots stays fluid because Pica separates immediate navigation from full-sensor development:

1. **Stage 0 — Instant Embedded Preview (0–45 ms)**: On your very first visit to a RAW file, Pica extracts and displays the camera's upright embedded JPEG preview immediately so stepping and scrubbing never stall. A Canon CR3 shows the full-size JPEG the camera stores in it, sharp from the first frame. Smaller previews (such as Fujifilm RAF's 1920 px preview) automatically scale to fill the window at the exact fitted size of the final developed photo—cutting cold jump waits from ~300–500 ms down to **30–45 ms** with zero layout jump. Grid and Filmstrip thumbnails of a Nikon NEF or NRW come from the small preview the camera keeps beside its full-size one, so they are quick to make.
2. **Stage 1 — GPU Master Develop & Disk Cache**: Once you settle on a photo, Pica develops the full-resolution RAW on GPU using your active camera color profile, Adobe-calibrated baseline exposure, and lens correction into a crisp **4096 px master** (or native sensor size if smaller) and stores it in Pica's disk render cache. Pica resamples the master to your exact viewport size with Apple vImage high-quality scaling—preserving **0.97–0.98 fine-detail parity with Lightroom Classic** and swapping in place seamlessly.
3. **Stage 2 — Full-Resolution Zoom Refinement**: Zooming past 1.25× first resamples from the 4096 px master; zooming past 4096 px cancels background prefetching and lazily triggers a full-resolution sensor demosaic so 100%–1600% pixel peeping stays razor sharp.

### 40 ms Cached RAW Revisits & Smart Prefetch

- **Instant revisit**: A RAW file you have developed before loads from its disk-cached master in **~41–44 ms** (down from ~430–517 ms to re-develop), without flashing the camera's embedded JPEG first.
- **Move- and rename-safe keys**: Each master is keyed by the file's size plus its first and last 64 KiB, combined with the active camera profile, lens correction state, distortion alignment mode, and installed profile set. Renaming or moving a RAW file keeps its cache hit intact.
- **Directional prefetch & flat memory**: Pica quietly prefetches the next 1–2 RAWs in your stepping direction, pauses background thumbnail workers while the hero RAW develops so NAS/SMB bandwidth stays uncontended, and releases the GPU renderer once idle (~1 s, or a few seconds after you change a photo's profile) so memory stays flat (~0.6–1.0 GB).

![Animated demo of Pica Inspector, live Histogram clipping, RAW/JPEG pair toggle, and instant GPU Lens Correction](./images/demo-raw-inspector.webp)

## Camera Color Profiles

Click **Basic Adjustment → Profile** in the **Inspector** (`I`), or press `P`, on any RAW photo to open the **profile browser** in the sidebar, below the histogram (**Photo → RAW Profile** chooses a profile directly). Each profile shows as a thumbnail of your photo in it, the one in use checked, grouped by source:

- **Built-in**: `RAWmakase Color`, `Standard`, and embedded DNG / Apple ProRAW profiles.
- **Adobe Raw**: Locally installed Adobe Camera Raw profiles (`Adobe Color`, `Adobe Standard`, `Adobe Landscape`, `Adobe Portrait`, `Adobe Vivid`, `Adobe Monochrome`, etc.), automatically discovered when Adobe Camera Raw or Lightroom is installed on your Mac.
- **Camera Matching**: Manufacturer-specific looks discovered from Adobe Camera Raw (such as Sony Creative Looks or Fujifilm Film Simulations).
- **Custom**: Your own `.dcp` or `.xmp` camera profiles placed in Pica's user profile directory:
  ```text
  ~/Library/Application Support/Pica/camera-profiles/
  ```

> **Tip:** Switching profiles re-renders on GPU in place without re-decoding the sensor. Each profile gets its own disk master cache entry, and Pica remembers your preferred profile per camera model across sessions.

![The profile browser in Pica's sidebar: thumbnails of the photo in each camera profile, the one in use checked](./images/raw-profile-browser.webp)

### Browsing Profiles

- **Preview without choosing**: Move the pointer over a profile, or press `↑` / `↓`, and the photo and histogram show it at once—about 47 ms on a 33-megapixel RAW, about 90 ms for the first after a pause of a second or more. Nothing is saved, and no other photo is developed. Going back to one of the last four profiles you previewed is instant.
- **Back to your profile**: Move the pointer off the list and the photo shows the profile in use again.
- **Choose**: Click a profile or press `Return`. The frame on screen stays (no flash), Pica remembers the profile for that camera, and the browser stays open so you can keep comparing.
- **Close**: Press `Esc` or `P`, or click **‹ Profile** at the top. `←` / `→` step to the next photo with the browser still open; `I` closes it and shows Info.
- **Thumbnails** come in at about 21 ms each, the rows in view first, and never hold up the preview you are looking at.

### Instant Profile Switching

Opening the profile browser (or moving the pointer over the **Profile** field) readies the photo on the GPU while you read the list, so previews and the profile you pick show in **under 100 ms** instead of the ~530 ms a fresh RAW develop takes. The photo stays ready while the browser is open (up to 30 seconds after your last preview or choice) and for 4 seconds after it closes or after a change from **Photo → RAW Profile**, so trying one profile after another stays instant, and toggling **Lens Correction** right after is just as fast. While it is ready Pica keeps the photo's GPU renderer in memory (for a 33-megapixel RAW, about 1 GB more once the browser is open and up to about 1.8 GB more while you preview; for a moment, about 2.3 GB more as the browser closes after a choice) and releases it once you stop; neighboring photos pick up the new profile right after.

## Automatic Lens Correction

Optical distortion, vignetting, and lateral chromatic aberration correction are **enabled by default** for RAW files. Toggle them live in **Inspector → Lens Correction → Enable Profile Corrections** (or **Photo → Lens Correction**).

Pica resolves lens profiles in strict priority order:

| Priority | Source | How It Works |
| --- | --- | --- |
| **1** | **Adobe Lens Profiles (`.lcp`)** | Automatically discovered from local Adobe Camera Raw installations or `~/Library/Application Support/Pica/lens-profiles/`. When an `.lcp` omits chromatic aberration models, Pica preserves the camera's built-in lateral CA correction. |
| **2** | **Camera / File Built-in Tables** | Reads distortion, vignetting, and lateral CA metadata embedded directly inside RAW files and DNG opcodes (Sony, Canon, Nikon, Fujifilm, OM System / Olympus, Panasonic, Leica, and more). |
| **3** | **Lensfun Database (Opt-in Fallback)** | If neither an Adobe `.lcp` nor a camera built-in table matches your lens, Pica offers a one-click **Download Lensfun** button (~0.5 MB, CC BY-SA 3.0) in the Inspector or Settings. Nothing is fetched unless you ask. |

![Side-by-side comparison of 20 mm Sony FE 20-70mm F4 G RAW with Lens Correction Off vs On](./images/lens-correction-comparison.webp)

## Distortion Alignment: Lightroom vs. Camera

Some cameras—most notably **Sony E-mount interchangeable-lens bodies** (such as the Sony α7 V, α7 IV, and α7R series)—embed a 16-knot distortion table (`SubIFD 0x7037`) that Adobe Camera Raw / Lightroom Classic and Sony's in-camera JPEG processor scale differently:

- **Lightroom** *(default)*: Applies the table using Adobe Camera Raw's standard `16384` scaling (`100%`), matching **Lightroom Classic** geometry so your RAW framing in Pica matches what you see when editing in Lightroom.
- **Camera**: Applies Sony's stronger in-camera ISP scaling (`110.7%`, effective divisor `14800`) on interchangeable-lens Sony `0x7037` metadata distortion tables, aligning wide-angle RAW renders closely with your camera's own JPEG—ideal when comparing RAW + JPEG pairs side by side or culling against in-camera previews.

> **Note:** Fixed-lens Sony compacts (such as RX100 / ZV-1 series), Adobe `.lcp` profiles with their own calibrated polynomial models, and other camera makers (such as Canon RF/EF) are unaffected and keep their native calibration in both modes.

In both modes a Sony E-mount photo is framed identically whether or not the lens's Adobe `.lcp` profile is installed: without it, Pica frames Sony's built-in distortion table the same way Lightroom frames the `.lcp` profile.

![Animated GIF rapidly switching RAW and JPEG in a grouped pair (press R) across Lens Correction Off, Lightroom alignment, and Camera alignment, with live RAW and JPEG badges showing framing consistency](./images/lens-pair-consistency.gif)

![Comparison of Sony ILCE-7M5 and FE 20-70mm F4 G at 20 mm showing Match Lightroom and Match Camera full frames side by side with 300% outer-right corner detail crops and an alignment grid across Correction Off, Match Lightroom, Match Camera, and In-Camera JPEG](./images/lens-distortion-alignment.webp)

### Changing Distortion Alignment

1. Press `⌘,` (or choose **Pica → Settings…**) to open **Settings**.
2. Under **Lens profiles**, set **Distortion alignment** to **Lightroom** or **Camera**.

![Pica Settings window showing the Distortion alignment control under Lens profiles](./images/settings-lens-profiles.webp)

Switching between **Lightroom** and **Camera** re-renders the open RAW immediately on GPU without re-decoding the sensor. Each mode maintains its own independent disk master cache entry, so toggling back and forth stays instantaneous.

## Troubleshooting RAW & Lens Profiles

- **RAW opens as a preview and doesn't upgrade**: Verify you are running a signed macOS release (or a build with `libpica_raw.dylib` bundled). Very fast arrow-key scrubbing intentionally stays on embedded previews until you pause on a frame.
- **No lens profile matched**: Open **Inspector → Lens Correction** to see the detected lens name. If your lens has no Adobe `.lcp` or camera built-in table, click **Download Lensfun** (or copy a custom `.lcp` file into `~/Library/Application Support/Pica/lens-profiles/`).
- **Want Adobe Color / Camera Matching profiles**: Pica automatically reads profiles from `/Library/Application Support/Adobe/CameraRaw/CameraProfiles` when Lightroom or Adobe Camera Raw is installed on your Mac, or from `~/Library/Application Support/Pica/camera-profiles/`.
