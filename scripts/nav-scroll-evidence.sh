#!/usr/bin/env bash
# Plays TestNavigationScrollingOnMac in a real window on this Mac and records
# the window (scripts/record-window.swift, ScreenCaptureKit, 60 fps) to
# OUT_DIR/nav-scroll.mov, and to OUT_DIR/nav-scroll.mp4 where ffmpeg is
# installed: a long Navigation list scrolled up and down by trackpad gestures,
# for a PR's evidence. With --ref it records that git ref instead, in a
# temporary worktree with this checkout's sidebar_scroll_evidence_darwin_test.go
# copied in, for the "before" of a before/after pair. ScreenCaptureKit asks
# once for Screen Recording permission.
#
# Usage: ./scripts/nav-scroll-evidence.sh [--ref REF] [OUT_DIR]   (default .nsgo/nav-scroll-evidence)
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ref=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --ref) ref="$2"; shift 2 ;;
    -h|--help) sed -n '2,11p' "$0"; exit 0 ;;
    *) break ;;
  esac
done
OUT="$(mkdir -p "${1:-$ROOT/.nsgo/nav-scroll-evidence}" && cd "${1:-$ROOT/.nsgo/nav-scroll-evidence}" && pwd)"

work="$ROOT"
if [[ -n "$ref" ]]; then
  work="$(mktemp -d "${TMPDIR:-/tmp}/pica-nav-scroll.XXXXXX")"
  git -C "$ROOT" worktree add --detach "$work" "$ref" >/dev/null
  trap 'git -C "$ROOT" worktree remove --force "$work"' EXIT
  cp "$ROOT/sidebar_scroll_evidence_darwin_test.go" "$work/"
fi

RECORDER="$OUT/.record-window"
swiftc -O -o "$RECORDER" "$ROOT/scripts/record-window.swift"
rm -f "$OUT/window.json" "$OUT/recording" "$OUT/done" "$OUT/recorder.json" "$OUT/nav-scroll.mov" "$OUT/nav-scroll.mp4"
"$RECORDER" "$OUT" "$OUT/nav-scroll.mov" >"$OUT/recorder.log" 2>&1 &
rec_pid=$!

rc=0
(cd "$work" && go tool nsgo test -target macos -run 'TestNavigationScrollingOnMac$' -env "PICA_NAV_RECORD=$OUT") | tee "$OUT/test.log" || rc=1
touch "$OUT/done" # stops the recorder if the test ended early
wait "$rec_pid" || { echo "error: the recorder failed; see $OUT/recorder.log" >&2; exit 1; }
cat "$OUT/recorder.log"

if command -v ffmpeg >/dev/null; then
  ffmpeg -hide_banner -loglevel error -y -i "$OUT/nav-scroll.mov" \
    -vf "scale=920:-2:flags=lanczos" -c:v libx264 -crf 20 -pix_fmt yuv420p -an \
    -movflags +faststart "$OUT/nav-scroll.mp4"
  echo "wrote $OUT/nav-scroll.mp4"
else
  echo "wrote $OUT/nav-scroll.mov (ffmpeg is not installed, so no .mp4)"
fi
exit "$rc"
