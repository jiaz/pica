#!/usr/bin/env bash
# Writes the clips the clip tests play into a folder (.nsgo/clip-samples by
# default) beside four photos, in the order a card names them:
#
#   IMG_0001.jpg  a photo
#   IMG_0002.mp4  H.264 1080p30, 8 s, a 440 Hz tone
#   IMG_0003.jpg  a photo
#   IMG_0004.MOV  HEVC 4K30, 10 s, a 660 Hz tone
#   IMG_0005.jpg  a photo
#   IMG_0006.mp4  text, not a video
#   IMG_0007.mov  FFV1, a codec macOS has no decoder for
#   IMG_0008.mp4  AAC sound alone, no picture
#   IMG_0009.jpg  a photo
#   IMG_0010.m4v  H.264 720p30, 4 s, a 550 Hz tone
#   IMG_0011.MTS  H.264 1080p in MPEG-TS, as AVCHD cameras write, 3 s
#   IMG_0012.avi  Xvid (MPEG-4 Part 2) in AVI, as older cameras wrote: macOS
#                 opens AVI but has no decoder for it there
#
# Usage: ./scripts/gen-clips.sh [OUT_DIR]   (needs ffmpeg)
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT="${1:-$ROOT/.nsgo/clip-samples}"
command -v ffmpeg >/dev/null || { echo "error: ffmpeg is not installed (brew install ffmpeg)" >&2; exit 1; }
mkdir -p "$OUT"
cd "$OUT"

ff() { ffmpeg -hide_banner -loglevel error -y "$@"; }

# HEVC from VideoToolbox where the Mac encodes it, else x265.
hevc=(-c:v hevc_videotoolbox -b:v 20M)
if ! ffmpeg -hide_banner -loglevel error -f lavfi -i testsrc2=size=64x64:rate=1 -frames:v 1 -c:v hevc_videotoolbox -f null - 2>/dev/null; then
  hevc=(-c:v libx265 -preset ultrafast -crf 28)
fi

# The pattern's hue turns half a turn as it plays, so every part of the
# picture changes and the last frame differs from the first.
ff -f lavfi -i "testsrc2=size=1920x1080:rate=30,hue=H=PI*t/8" -f lavfi -i sine=frequency=440:sample_rate=48000 \
  -t 8 -c:v libx264 -pix_fmt yuv420p -c:a aac -shortest IMG_0002.mp4
ff -f lavfi -i "testsrc2=size=3840x2160:rate=30,hue=H=PI*t/10" -f lavfi -i "sine=frequency=660:sample_rate=48000,volume=0.6" \
  -t 10 "${hevc[@]}" -tag:v hvc1 -pix_fmt yuv420p -c:a aac -shortest IMG_0004.MOV
ff -f lavfi -i "testsrc2=size=1280x720:rate=30,hue=H=PI*t/4" -f lavfi -i sine=frequency=550:sample_rate=48000 \
  -t 4 -c:v libx264 -pix_fmt yuv420p -c:a aac -shortest -f mp4 IMG_0010.m4v
ff -f lavfi -i testsrc2=size=1920x1080:rate=30 -f lavfi -i sine=frequency=440:sample_rate=48000 \
  -t 3 -c:v libx264 -pix_fmt yuv420p -c:a aac -shortest -f mpegts IMG_0011.MTS
ff -f lavfi -i testsrc2=size=640x480:rate=25 -t 3 -c:v mpeg4 -vtag XVID -q:v 5 -f avi IMG_0012.avi
printf 'this is not a video\n' >IMG_0006.mp4
ff -f lavfi -i testsrc2=size=640x360:rate=25 -t 3 -c:v ffv1 IMG_0007.mov
ff -f lavfi -i sine=frequency=330:sample_rate=48000 -t 3 -c:a aac IMG_0008.mp4
i=0
for src in "mandelbrot=size=4000x3000" "smptehdbars=size=4000x3000" "rgbtestsrc=size=4000x3000" "testsrc=size=4000x3000"; do
  name=(IMG_0001 IMG_0003 IMG_0005 IMG_0009)
  ff -f lavfi -i "$src:rate=1" -frames:v 1 -q:v 3 "${name[$i]}.jpg"
  i=$((i + 1))
done
echo "wrote $(ls | wc -l | tr -d ' ') files to $OUT"
