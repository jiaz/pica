#!/usr/bin/env bash
# Plays TestClipPlaybackOnMac in a real window on this Mac, paced for
# watching, and records the window with its sound (scripts/record-window.swift,
# ScreenCaptureKit) to OUT_DIR/clip-playback.mp4 (H.264 and AAC), for a PR's
# evidence, and times each clip's first frame on screen from the recording
# (scripts/clip-first-frames.py, into OUT_DIR/first-frames.txt). The clips
# come from ./scripts/gen-clips.sh, made first when .nsgo/clip-samples has
# none. The Tart VM has no sound card: run this on the host.
# ScreenCaptureKit asks once for Screen Recording permission.
#
# Usage: ./scripts/clip-evidence.sh [OUT_DIR]   (default .nsgo/clip-evidence)
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT="$(mkdir -p "${1:-$ROOT/.nsgo/clip-evidence}" && cd "${1:-$ROOT/.nsgo/clip-evidence}" && pwd)"
CLIPS="$ROOT/.nsgo/clip-samples"
command -v ffmpeg >/dev/null || { echo "error: ffmpeg is not installed (brew install ffmpeg)" >&2; exit 1; }
[[ -f "$CLIPS/IMG_0004.MOV" ]] || "$ROOT/scripts/gen-clips.sh" "$CLIPS"

RECORDER="$OUT/.record-window"
swiftc -O -o "$RECORDER" "$ROOT/scripts/record-window.swift"
rm -f "$OUT/window.json" "$OUT/recording" "$OUT/done" "$OUT/recorder.json" "$OUT/clip-playback.mov" "$OUT/measurements.txt"
"$RECORDER" "$OUT" "$OUT/clip-playback.mov" >"$OUT/recorder.log" 2>&1 &
rec_pid=$!

rc=0
(cd "$ROOT" && go tool nsgo test -target macos -run 'TestClipPlaybackOnMac$' \
  -env "PICA_CLIPS=$CLIPS" -env "PICA_CLIP_RECORD=$OUT" -env "PICA_CLIP_PERF_OUT=$OUT/measurements.txt") | tee "$OUT/test.log" || rc=1
touch "$OUT/done" # stops the recorder if the test ended early
wait "$rec_pid" || { echo "error: the recorder failed; see $OUT/recorder.log" >&2; exit 1; }
cat "$OUT/recorder.log"

ffmpeg -hide_banner -loglevel error -y -i "$OUT/clip-playback.mov" \
  -vf "scale=1600:-2:flags=lanczos" -c:v libx264 -crf 23 -pix_fmt yuv420p -c:a aac -b:a 128k \
  -movflags +faststart "$OUT/clip-playback.mp4"
echo "wrote $OUT/clip-playback.mp4"
/usr/bin/python3 "$ROOT/scripts/clip-first-frames.py" "$OUT/clip-playback.mov" | tee "$OUT/first-frames.txt"
exit "$rc"
