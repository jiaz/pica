#!/usr/bin/env bash
# Plays TestPanelsToggleOnMac in a real window on this Mac, paced for watching,
# and records the window (scripts/record-window.swift, ScreenCaptureKit, 60 fps)
# to OUT_DIR/panels.mp4: the folder sidebar, the inspector and the filmstrip
# opening and closing, for a PR's evidence. With --ref it records that git ref
# instead, in a temporary worktree with this checkout's panels_darwin_test.go
# copied in, for the "before" of a before/after pair. ScreenCaptureKit asks
# once for Screen Recording permission.
#
# Usage: ./scripts/panel-evidence.sh [--ref REF] [OUT_DIR]   (default .nsgo/panel-evidence)
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ref=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --ref) ref="$2"; shift 2 ;;
    -h|--help) sed -n '2,10p' "$0"; exit 0 ;;
    *) break ;;
  esac
done
OUT="$(mkdir -p "${1:-$ROOT/.nsgo/panel-evidence}" && cd "${1:-$ROOT/.nsgo/panel-evidence}" && pwd)"
command -v ffmpeg >/dev/null || { echo "error: ffmpeg is not installed (brew install ffmpeg)" >&2; exit 1; }

work="$ROOT"
if [[ -n "$ref" ]]; then
  work="$(mktemp -d "${TMPDIR:-/tmp}/pica-panels.XXXXXX")"
  git -C "$ROOT" worktree add --detach "$work" "$ref" >/dev/null
  trap 'git -C "$ROOT" worktree remove --force "$work"' EXIT
  cp "$ROOT/panels_darwin_test.go" "$work/"
fi

RECORDER="$OUT/.record-window"
swiftc -O -o "$RECORDER" "$ROOT/scripts/record-window.swift"
rm -f "$OUT/window.json" "$OUT/recording" "$OUT/done" "$OUT/recorder.json" "$OUT/panels.mov" "$OUT/panels.mp4"
"$RECORDER" "$OUT" "$OUT/panels.mov" >"$OUT/recorder.log" 2>&1 &
rec_pid=$!

rc=0
(cd "$work" && go tool nsgo test -target macos -run 'TestPanelsToggleOnMac$' -env "PICA_PANEL_RECORD=$OUT") | tee "$OUT/test.log" || rc=1
touch "$OUT/done" # stops the recorder if the test ended early
wait "$rec_pid" || { echo "error: the recorder failed; see $OUT/recorder.log" >&2; exit 1; }
cat "$OUT/recorder.log"

ffmpeg -hide_banner -loglevel error -y -i "$OUT/panels.mov" \
  -vf "scale=1100:-2:flags=lanczos" -c:v libx264 -crf 20 -pix_fmt yuv420p -an \
  -movflags +faststart "$OUT/panels.mp4"
echo "wrote $OUT/panels.mp4"
exit "$rc"
