#!/usr/bin/env bash
set -euo pipefail

# Plays Pica's showcase (TestShowcaseOnMac) in a real window and records the
# window with ScreenCaptureKit (scripts/record-window.swift), for videos.

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
MANIFEST="${PICA_SHOWCASE:-$HOME/.pica-showcase/showcase.json}"
OUT=""
RECORD=1
COMPARE=0

usage() {
  cat <<'EOF'
Usage: ./scripts/showcase.sh [options]

Plays the showcase in a window on the main display and records it to
<out>/showcase.mov (HEVC, the display's pixels, 60 fps) and showcase.mp4
(H.264, 1920 px wide). The window comes to the front for about a minute after
the photos are read into the system cache; keep the Mac idle while it plays.

The manifest names the folders the showcase opens (their names show in the
window):

  {"photos": "/path/Landscapes", "hero": "IMG_0042.JPG",
   "reflow": "/path/Canyons", "raw": "/path/RAW"}

  photos  shown and flung through as a grid, then swept through and jumped across
          (200 photos or more); hero is the file the window opens on
  reflow  opened as a grid while the window resizes (60 photos or more)
  raw     camera RAW files to open, zoom into and inspect (10 or more)

Options:
  --manifest <file>  Showcase manifest (default: $PICA_SHOWCASE or ~/.pica-showcase/showcase.json)
  --out <dir>        Output folder (default: ~/Movies/Pica Showcase/<timestamp>)
  --no-record        Play without recording; scenes.json still has each scene's frame pacing
  --compare          Play twice, without and with the recorder, and compare frame pacing per scene
  -h, --help         Show this help
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --manifest) MANIFEST="$2"; shift 2 ;;
    --out) OUT="$2"; shift 2 ;;
    --no-record) RECORD=0; shift ;;
    --compare) COMPARE=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "error: unknown option: $1" >&2; usage >&2; exit 1 ;;
  esac
done

[[ -f "$MANIFEST" ]] || { echo "error: no showcase manifest at $MANIFEST" >&2; exit 1; }
MANIFEST="$(cd "$(dirname "$MANIFEST")" && pwd)/$(basename "$MANIFEST")"
OUT="${OUT:-$HOME/Movies/Pica Showcase/$(date +%Y%m%d-%H%M%S)}"
mkdir -p "$OUT"
OUT="$(cd "$OUT" && pwd)"

# The recorder, compiled once per run so it starts at once.
RECORDER="$OUT/.record-window"
if [[ $RECORD -eq 1 || $COMPARE -eq 1 ]]; then
  swiftc -O -o "$RECORDER" "$ROOT/scripts/record-window.swift"
fi

# play <dir> <record 0|1>: one run of the showcase into dir.
play() {
  local dir="$1" record="$2" rec_pid="" rc=0
  mkdir -p "$dir"
  rm -f "$dir/window.json" "$dir/recording" "$dir/done" "$dir/recorder.json"
  if [[ $record -eq 1 ]]; then
    "$RECORDER" "$dir" "$dir/showcase.mov" >"$dir/recorder.log" 2>&1 &
    rec_pid=$!
  fi
  (cd "$ROOT" && go tool nsgo test -target macos -activate -timeout 20m \
    -env "PICA_SHOWCASE=$MANIFEST" -env "PICA_SHOWCASE_OUT=$dir" -env "PICA_SHOWCASE_RECORD=$record" \
    -run '^TestShowcaseOnMac$' .) >"$dir/test.log" 2>&1 </dev/null || rc=$?
  if [[ -n "$rec_pid" ]]; then
    touch "$dir/done" # stops the recorder if the test ended early
    wait "$rec_pid" || { echo "error: the recorder failed; see $dir/recorder.log" >&2; rc=1; }
  fi
  [[ $rc -eq 0 ]] || { echo "error: the showcase failed (exit $rc); see $dir/test.log" >&2; return "$rc"; }
}

# scenes <dir>: the scene table of one run.
scenes() {
  python3 - "$1" <<'PY'
import json, os, sys
d = sys.argv[1]
s = json.load(open(os.path.join(d, "scenes.json")))
print(f"{'scene':<12} {'start':>6} {'end':>6} {'fps':>6} {'p95 ms':>7} {'max ms':>7} {'dropped':>8}")
for sc in s["scenes"]:
    f = sc["frames"]
    print(f"{sc['name']:<12} {sc['start_s']:>6.1f} {sc['end_s']:>6.1f} {f.get('effective_fps', 0):>6.1f} "
          f"{f.get('frame_interval_p95_ms', 0):>7.1f} {f.get('frame_interval_max_ms', 0):>7.1f} {f.get('dropped_frame_pct', 0):>7.1f}%")
rec = os.path.join(d, "recorder.json")
if os.path.exists(rec):
    r = json.load(open(rec))
    print(f"recorded {r['width']}x{r['height']} px, {r['frames']} frames with new content in {r['seconds']:.1f} s")
PY
}

if [[ $COMPARE -eq 1 ]]; then
  play "$OUT/plain" 0
  play "$OUT/recorded" 1
  python3 - "$OUT/plain" "$OUT/recorded" <<'PY'
import json, os, sys
a, b = (json.load(open(os.path.join(d, "scenes.json")))["scenes"] for d in sys.argv[1:3])
print(f"{'scene':<12} {'fps plain':>10} {'fps recorded':>13} {'dropped plain':>14} {'dropped recorded':>17}")
for x, y in zip(a, b):
    fx, fy = x["frames"], y["frames"]
    print(f"{x['name']:<12} {fx.get('effective_fps', 0):>10.1f} {fy.get('effective_fps', 0):>13.1f} "
          f"{fx.get('dropped_frame_pct', 0):>13.1f}% {fy.get('dropped_frame_pct', 0):>16.1f}%")
PY
  RUN="$OUT/recorded"
else
  play "$OUT" "$RECORD"
  RUN="$OUT"
  scenes "$RUN"
fi

if [[ -f "$RUN/showcase.mov" ]] && command -v ffmpeg >/dev/null; then
  ffmpeg -loglevel error -y -i "$RUN/showcase.mov" -vf "fps=60,scale=1920:-2:flags=lanczos" \
    -c:v h264_videotoolbox -b:v 16M -pix_fmt yuv420p -movflags +faststart "$RUN/showcase.mp4"
fi
rm -f "$RECORDER"
echo "showcase: $RUN"
