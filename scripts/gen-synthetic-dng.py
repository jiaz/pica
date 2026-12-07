#!/usr/bin/env python3
"""Generate synthetic 7008x4672 (32.7 MP) 14-bit Bayer RGGB DNG files for RAW benchmarks.

Each file (~65.5 MB, uncompressed) is tagged SONY ILCE-7M4 with lens FE 24-70mm F2.8 GM,
an approximate D65 ColorMatrix1, daylight AsShotNeutral, a mild Sony 0x7037 distortion
table (so lens correction runs even without an Adobe LCP match), and 3% partially clipped
highlight rows (so highlight recovery runs). Each generated variant adjusts the exposure
time (1/(100+i)) and midtone R/B values slightly so render-cache fingerprints differ.

Why this script exists:
  The public CC0 Sony ILCE-7M4 sample is a 4608x3072 (14.2 MP) APS-C crop (raw 4692x3132).
  Because 4692 / 2 < 3072, both 3072 px browser previews and 4096 px masters render from
  the same pyramid level (k=0). At full-frame 7008x4672 (32.7 MP), 7008 / 2 = 3504 >= 3072,
  so 3072 px previews render on k=1 and 4096 px masters render on k=0—reproducing the
  dual-level GPU memory footprint without personal photos or network downloads. Flat
  synthetic rows develop slightly faster than textured photos, so pair them with real RAWs
  when checking timing targets.

Uses only the Python standard library and works with macOS /usr/bin/python3 (3.9+).

Usage:
  /usr/bin/python3 scripts/gen-synthetic-dng.py [OUT_DIR] [--count N] [--bright-frac F]

Writes synth-ILCE-7M4-33mp-{0..N-1}.dng into OUT_DIR (default: .nsgo/raw-samples, which
is gitignored).
"""

import argparse
import os
import struct


def write_dng(
    path: str,
    w: int = 7008,
    h: int = 4672,
    bright_frac: float = 0.03,
    variant: int = 0,
) -> None:
    make_b = b"SONY\0"
    model_b = b"ILCE-7M4\0"
    lens_b = b"FE 24-70mm F2.8 GM\0"

    # Mild barrel distortion table in Sony SubIFD 0x7037 so built-in lens
    # correction runs even when no Adobe LCP profile is matched.
    sony_dist = [11] + [int(i * i * 2) for i in range(11)] + [0] * 4

    ifd0_count = 20
    ifd0_size = 2 + ifd0_count * 12 + 4
    exif_off = 8 + ifd0_size
    exif_count = 4
    exif_size = 2 + exif_count * 12 + 4
    sub_off = exif_off + exif_size
    sub_size = 2 + 12 + 4
    extra_base = sub_off + sub_size

    extra = bytearray()

    def push(data: bytes) -> int:
        off = extra_base + len(extra)
        extra.extend(data)
        if len(extra) & 1:
            extra.append(0)
        return off

    make_off = push(make_b)
    model_off = push(model_b)
    lens_off = push(lens_b)
    # Approximate Sony ILCE-7M4 D65 ColorMatrix1.
    cm1 = struct.pack(
        "<18i",
        7032, 10000, -1877, 10000, -562, 10000,
        -4945, 10000, 12770, 10000, 2418, 10000,
        -883, 10000, 1806, 10000, 6208, 10000,
    )
    cm1_off = push(cm1)
    # Daylight AsShotNeutral (~R=2.5, G=1.0, B=1.8 white-balance multipliers).
    asn = struct.pack("<6I", 4000, 10000, 10000, 10000, 5556, 10000)
    asn_off = push(asn)
    focal_off = push(struct.pack("<2I", 35, 1))
    fnum_off = push(struct.pack("<2I", 28, 10))
    exp_off = push(struct.pack("<2I", 1, 100 + variant))
    sony_off = push(struct.pack(f"<{len(sony_dist)}h", *sony_dist))

    strip_bytes = w * h * 2
    strip_off = extra_base + len(extra)

    hdr = bytearray()
    hdr.extend(b"II")
    hdr.extend(struct.pack("<HI", 42, 8))

    def ent(tag: int, ty: int, cnt: int, val: int) -> None:
        hdr.extend(struct.pack("<HHII", tag, ty, cnt, val))

    # IFD0 in strictly ascending tag order.
    hdr.extend(struct.pack("<H", ifd0_count))
    ent(254, 4, 1, 0)                      # NewSubfileType
    ent(256, 4, 1, w)                      # ImageWidth
    ent(257, 4, 1, h)                      # ImageLength
    ent(258, 3, 1, 16)                     # BitsPerSample
    ent(259, 3, 1, 1)                      # Compression = uncompressed
    ent(262, 3, 1, 32803)                  # PhotometricInterpretation = CFA
    ent(271, 2, len(make_b), make_off)     # Make
    ent(272, 2, len(model_b), model_off)   # Model
    ent(273, 4, 1, strip_off)              # StripOffsets
    ent(277, 3, 1, 1)                      # SamplesPerPixel
    ent(278, 4, 1, h)                      # RowsPerStrip
    ent(279, 4, 1, strip_bytes)            # StripByteCounts
    ent(330, 4, 1, sub_off)                # SubIFDs
    ent(33421, 3, 2, (2 << 16) | 2)        # CFARepeatPatternDim
    ent(33422, 1, 4, struct.unpack("<I", bytes([0, 1, 1, 2]))[0])  # CFAPattern RGGB
    ent(34665, 4, 1, exif_off)             # ExifIFD
    ent(50706, 1, 4, struct.unpack("<I", bytes([1, 4, 0, 0]))[0])  # DNGVersion
    ent(50717, 4, 1, 16383)                # WhiteLevel (14-bit)
    ent(50721, 10, 9, cm1_off)             # ColorMatrix1
    ent(50728, 5, 3, asn_off)              # AsShotNeutral
    hdr.extend(struct.pack("<I", 0))       # next IFD

    assert len(hdr) == exif_off, (len(hdr), exif_off)
    hdr.extend(struct.pack("<H", exif_count))
    ent(0x829A, 5, 1, exp_off)             # ExposureTime
    ent(0x829D, 5, 1, fnum_off)            # FNumber
    ent(0x920A, 5, 1, focal_off)           # FocalLength
    ent(0xA434, 2, len(lens_b), lens_off)  # LensModel
    hdr.extend(struct.pack("<I", 0))

    assert len(hdr) == sub_off, (len(hdr), sub_off)
    hdr.extend(struct.pack("<H", 1))
    ent(0x7037, 8, len(sony_dist), sony_off)
    hdr.extend(struct.pack("<I", 0))

    assert len(hdr) == extra_base, (len(hdr), extra_base)

    # Reusable midtone and partially clipped highlight rows (RGGB).
    mid_r_g = struct.pack("<2H", 1800 + variant * 17, 3200) * (w // 2)
    mid_g_b = struct.pack("<2H", 3200, 2100 + variant * 13) * (w // 2)
    # R near 14-bit white with mid-high G/B so highlight recovery triggers.
    hi_r_g = struct.pack("<2H", 16380, 9500) * (w // 2)
    hi_g_b = struct.pack("<2H", 9500, 7200) * (w // 2)
    hi_rows = int(h * bright_frac) & ~1

    parent = os.path.dirname(path)
    if parent:
        os.makedirs(parent, exist_ok=True)
    with open(path, "wb") as f:
        f.write(hdr)
        f.write(extra)
        for _ in range(0, hi_rows, 2):
            f.write(hi_r_g)
            f.write(hi_g_b)
        for _ in range(hi_rows, h, 2):
            f.write(mid_r_g)
            f.write(mid_g_b)


def main() -> None:
    ap = argparse.ArgumentParser(
        description="Generate synthetic 7008x4672 (32.7 MP) 14-bit SONY ILCE-7M4 DNG files."
    )
    ap.add_argument(
        "out_dir",
        nargs="?",
        default=".nsgo/raw-samples",
        metavar="OUT_DIR",
        help="output directory (default: .nsgo/raw-samples)",
    )
    ap.add_argument(
        "--count",
        type=int,
        default=3,
        help="number of distinct variant files to write (default: 3)",
    )
    ap.add_argument(
        "--bright-frac",
        type=float,
        default=0.03,
        help="fraction of top rows with partially clipped highlights (default: 0.03)",
    )
    args = ap.parse_args()
    if args.count < 1:
        ap.error("--count must be at least 1")
    if not (0.0 <= args.bright_frac <= 1.0):
        ap.error("--bright-frac must be between 0.0 and 1.0")

    os.makedirs(args.out_dir, exist_ok=True)
    for i in range(args.count):
        out = os.path.join(args.out_dir, f"synth-ILCE-7M4-33mp-{i}.dng")
        write_dng(out, bright_frac=args.bright_frac, variant=i)
        print(f"wrote {out} ({os.path.getsize(out)} bytes)")


if __name__ == "__main__":
    main()
