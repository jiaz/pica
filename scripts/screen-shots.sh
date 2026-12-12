#!/usr/bin/env bash
# Runs a `-target macos` evidence test in a real window on this Mac and takes
# its shots off the screen with `screencapture`, so they look as the window
# does on the desktop: its sidebar material blending with what is behind it,
# which a capture of the app's own window leaves out. The test writes
# shot.json ({"window_id", "name"}, and "region" for an area of the screen)
# into PICA_SCREEN_CAPTURE and waits for <name>.png beside it
# (TestTopToolbarEvidenceOnMac); the shots land in OUT_DIR. With --ref it runs that git ref instead, in a temporary worktree
# with this checkout's copies of the --test-file files, for the "before" of a
# pair.
# The process running this script needs Screen Recording permission.
#
# Usage: ./scripts/screen-shots.sh [--ref REF] [--test-file FILE]... --run REGEX OUT_DIR
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ref="" run=""
test_files=()
while [[ $# -gt 0 ]]; do
  case "$1" in
    --ref) ref="$2"; shift 2 ;;
    --test-file) test_files+=("$2"); shift 2 ;;
    --run) run="$2"; shift 2 ;;
    -h|--help) sed -n '2,13p' "$0"; exit 0 ;;
    *) break ;;
  esac
done
[[ -n "$run" && $# -eq 1 ]] || { sed -n '13p' "$0" >&2; exit 2; }
OUT="$(mkdir -p "$1" && cd "$1" && pwd)"

work="$ROOT"
hand="$(mktemp -d "${TMPDIR:-/tmp}/pica-shots.XXXXXX")"
cleanup() {
  [[ -n "${watch_pid:-}" ]] && kill "$watch_pid" 2>/dev/null || true
  rm -rf "$hand"
  if [[ "$work" != "$ROOT" ]]; then git -C "$ROOT" worktree remove --force "$work" >/dev/null 2>&1 || true; fi
}
trap cleanup EXIT
if [[ -n "$ref" ]]; then
  work="$(mktemp -d "${TMPDIR:-/tmp}/pica-shots-wt.XXXXXX")"
  git -C "$ROOT" worktree add --detach "$work" "$ref" >/dev/null
  for f in "${test_files[@]+"${test_files[@]}"}"; do cp "$ROOT/$f" "$work/"; done
fi

# Answers each shot.json the test writes with a capture of that window.
# (screencapture won't write a file whose name starts with a dot.)
watch() {
  set +e
  while true; do
    if [[ -f "$hand/shot.json" ]]; then
      local id name region
      id="$(/usr/bin/plutil -extract window_id raw -o - "$hand/shot.json")"
      name="$(/usr/bin/plutil -extract name raw -o - "$hand/shot.json")"
      # "region" ("x,y,w,h" in points) asks for that area of the screen, the
      # window with what shows over it, such as a menu's own window.
      region="$(/usr/bin/plutil -extract region raw -o - "$hand/shot.json" 2>/dev/null || true)"
      rm -f "$hand/shot.json"
      if [[ -n "$region" ]]; then
        /usr/sbin/screencapture -x -R "$region" "$hand/partial-$name.png"
      else
        /usr/sbin/screencapture -x -o -l "$id" "$hand/partial-$name.png"
      fi && mv "$hand/partial-$name.png" "$hand/$name.png"
    fi
    sleep 0.2
  done
}
watch &
watch_pid=$!

(cd "$work" && go tool nsgo test -target macos -run "$run" \
  -env "PICA_EVIDENCE_DIR=$OUT" -env "PICA_SCREEN_CAPTURE=$hand")
echo "wrote $OUT"
