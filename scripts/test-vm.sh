#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VM_NAME="${PICA_VM_NAME:-pica-test}"
VM_DISPLAY="${PICA_VM_DISPLAY:-1600x1000pt}"
STATE_DIR="${TMPDIR:-/tmp}/pica-tart-${VM_NAME}"
MOUNT_FILE="$STATE_DIR/mount.env"
LOG_FILE="$STATE_DIR/vm.log"

usage() {
  cat <<'EOF'
Usage: ./scripts/test-vm.sh [command] [args...]

Runs Pica's native macOS tests (`go tool nsgo test -target macos`) inside a
headless Tart macOS VM so no test windows pop up on the host desktop.

Commands:
  [nsgo test flags...]   Run `go tool nsgo test -target macos [args...]` in the VM (default)
  preview [args...]      Run `./scripts/preview.sh` in the VM (`--open` opens on host)
  exec <cmd...>          Run an arbitrary command in the VM workspace with Go configured
  init                   Clone the Tart VM (APFS copy-on-write) and configure its display
  setup                  Install optional media tools (ffmpeg, webp, imagemagick) in the VM
  up                     Start the headless VM in the background if not already running
  stop                   Stop the running VM
  status                 Print VM state and mounted paths
  -h, --help             Show this help

Environment variables:
  PICA_VM_NAME           Tart VM name (default: pica-test)
  PICA_VM_BASE           Base OCI image for `init` (auto-detects local cached base image)
  PICA_VM_DISPLAY        Virtual display size in points (default: 1600x1000pt)
  TART_HOME              Tart home directory (passed through to `tart`)
EOF
}

need_tart() {
  if ! command -v tart >/dev/null 2>&1; then
    echo "error: tart is not installed (brew install cirruslabs/cli/tart)" >&2
    exit 1
  fi
}

vm_exists() {
  tart list -q --source local | grep -Fxq "$VM_NAME"
}

vm_state() {
  tart list --source local | awk -v name="$VM_NAME" '$2 == name { print $NF; exit }'
}

resolve_base_image() {
  if [[ -n "${PICA_VM_BASE:-}" ]]; then
    echo "$PICA_VM_BASE"
    return
  fi
  local cached
  cached="$(tart list -q --source oci | grep -E 'macos-.*-base:latest$' | head -n 1 || true)"
  if [[ -n "$cached" ]]; then
    echo "$cached"
    return
  fi
  echo "ghcr.io/cirruslabs/macos-sequoia-base:latest"
}

init_vm() {
  need_tart
  if vm_exists; then
    echo "Tart VM '$VM_NAME' already exists."
    return
  fi
  local base
  base="$(resolve_base_image)"
  echo "Cloning '$VM_NAME' from '$base' ..."
  tart clone "$base" "$VM_NAME"
  tart set "$VM_NAME" --display "$VM_DISPLAY"
  echo "VM '$VM_NAME' ready (display $VM_DISPLAY)."
}

stop_vm() {
  need_tart
  if [[ "$(vm_state)" == "running" ]]; then
    echo "Stopping Tart VM '$VM_NAME' ..."
    tart stop "$VM_NAME"
    for _ in $(seq 1 30); do
      [[ "$(vm_state)" != "running" ]] && break
      sleep 1
    done
  fi
  rm -f "$MOUNT_FILE"
}

wait_guest_ready() {
  for _ in $(seq 1 60); do
    if tart exec "$VM_NAME" /usr/bin/true >/dev/null 2>&1; then
      return 0
    fi
    sleep 1
  done
  echo "error: Tart VM '$VM_NAME' did not become ready in time (see $LOG_FILE)" >&2
  exit 1
}

ensure_vm_up() {
  need_tart
  if ! vm_exists; then
    init_vm
  fi

  local goroot gomodcache
  goroot="$(go env GOROOT)"
  gomodcache="$(go env GOMODCACHE)"
  mkdir -p "$gomodcache" "$STATE_DIR"

  local state want_sig cur_sig
  state="$(vm_state)"
  want_sig="ROOT=$ROOT|GOROOT=$goroot|GOMODCACHE=$gomodcache"
  cur_sig=""
  if [[ -f "$MOUNT_FILE" ]]; then
    cur_sig="$(cat "$MOUNT_FILE")"
  fi

  if [[ "$state" == "running" ]]; then
    if [[ "$cur_sig" == "$want_sig" ]] && tart exec "$VM_NAME" /usr/bin/true >/dev/null 2>&1; then
      return 0
    fi
    echo "Restarting '$VM_NAME' to mount current workspace ($ROOT) ..."
    stop_vm
  fi

  echo "Starting headless Tart VM '$VM_NAME' ..."
  python3 - "$LOG_FILE" \
    tart run --no-graphics --no-audio --no-clipboard \
      "--dir=workspace:$ROOT" \
      "--dir=goroot:$goroot:ro" \
      "--dir=gomodcache:$gomodcache:ro" \
      "$VM_NAME" <<'PYEOF'
import subprocess, sys
log_path = sys.argv[1]
cmd = sys.argv[2:]
with open(log_path, "wb") as log:
    subprocess.Popen(cmd, stdin=subprocess.DEVNULL, stdout=log, stderr=subprocess.STDOUT, start_new_session=True)
PYEOF

  printf '%s' "$want_sig" >"$MOUNT_FILE"
  wait_guest_ready
}

run_in_vm() {
  ensure_vm_up
  tart exec "$VM_NAME" /bin/zsh -lc '
    set -euo pipefail
    export GOROOT="/Volumes/My Shared Files/goroot"
    export PATH="$GOROOT/bin:/opt/homebrew/bin:/usr/local/bin:$PATH"
    export GOMODCACHE="/Volumes/My Shared Files/gomodcache"
    export GOCACHE="$HOME/.cache/pica-go-build"
    export GOTOOLCHAIN=local
    cd "/Volumes/My Shared Files/workspace"
    exec "$@"
  ' -- "$@"
}

cmd="${1:-}"
case "$cmd" in
  -h|--help)
    usage
    exit 0
    ;;
  init)
    init_vm
    ;;
  setup)
    run_in_vm /bin/zsh -lc 'HOMEBREW_NO_AUTO_UPDATE=1 brew install ffmpeg webp imagemagick'
    ;;
  up)
    ensure_vm_up
    echo "Tart VM '$VM_NAME' is running headless."
    ;;
  stop)
    stop_vm
    echo "Tart VM '$VM_NAME' stopped."
    ;;
  status)
    need_tart
    if ! vm_exists; then
      echo "VM '$VM_NAME': not created (run ./scripts/test-vm.sh init)"
      exit 0
    fi
    tart get "$VM_NAME"
    if [[ -f "$MOUNT_FILE" ]]; then
      echo "Mount: $(cat "$MOUNT_FILE")"
    fi
    ;;
  exec)
    shift
    if [[ $# -eq 0 ]]; then
      echo "error: exec requires a command" >&2
      exit 1
    fi
    run_in_vm "$@"
    ;;
  preview)
    shift
    open_host=0
    pass_args=()
    for arg in "$@"; do
      if [[ "$arg" == "--open" ]]; then
        open_host=1
      else
        pass_args+=("$arg")
      fi
    done
    if [[ ${#pass_args[@]} -gt 0 ]]; then
      run_in_vm ./scripts/preview.sh "${pass_args[@]}"
    else
      run_in_vm ./scripts/preview.sh
    fi
    if [[ "$open_host" -eq 1 ]]; then
      open "${PICA_PREVIEW_DIR:-$ROOT/.nsgo/preview}/index.html"
    fi
    ;;
  *)
    run_in_vm go tool nsgo test -target macos "$@"
    ;;
esac
