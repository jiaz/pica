#!/usr/bin/env bash
# Builds, attaches and detaches a disk image that looks like a camera card:
# an exFAT volume on an MBR disk, named UNTITLED, holding DCIM/100MSDCF with
# a few sample JPEGs. Pica's tests and evidence use it in place of a real card.
set -euo pipefail

WALLPAPERS="/System/Library/Desktop Pictures"

usage() {
  cat <<'EOF'
Usage: ./scripts/fake-card.sh <command> [options]

Commands:
  create [options] IMAGE   Build IMAGE (a .dmg), overwriting it:
                             -n NAME    volume name (default UNTITLED)
                             -c COUNT   sample photos in DCIM/100MSDCF (default 4)
                             -p DIR     take the photos from DIR instead of
                                        macOS's wallpapers (copied as they are)
                             -s SIZE    image size (default 40m)
  attach IMAGE             Attach IMAGE under /Volumes without showing it in
                           Finder (-nobrowse); prints its mount point
  detach TARGET            Eject a mount point or an attached IMAGE
  -h, --help               Show this help

Example:
  ./scripts/fake-card.sh create /tmp/card.dmg
  mnt="$(./scripts/fake-card.sh attach /tmp/card.dmg)"   # /Volumes/UNTITLED
  ./scripts/fake-card.sh detach "$mnt"
EOF
}

die() {
  echo "fake-card: $*" >&2
  exit 1
}

# attach_at attaches IMAGE, with any extra hdiutil flags, and prints the
# mount point of its volume.
attach_at() {
  local image="$1"
  shift
  local out
  out="$(hdiutil attach -nobrowse -noverify -noautoopen "$@" "$image" 2>/dev/null)" ||
    die "cannot attach $image"
  printf '%s\n' "$out" | awk -F'\t' 'NF >= 3 && $3 ~ /^\// { sub(/^[ \t]+/, "", $3); sub(/[ \t]+$/, "", $3); print $3; exit }'
}

# detach ejects a mount point or an attached image's disk.
detach() {
  local target="$1"
  if [[ -f "$target" ]]; then
    local dev
    dev="$(hdiutil info | awk -v img="$(cd "$(dirname "$target")" && pwd)/$(basename "$target")" '
      $1 == "image-path" { sub(/^image-path[ \t]*:[ \t]*/, ""); cur = $0 }
      /^\/dev\/disk[0-9]+[ \t]/ && cur == img { print $1; exit }')"
    [[ -n "$dev" ]] || die "$target is not attached"
    target="$dev"
  fi
  hdiutil detach -quiet "$target" 2>/dev/null || hdiutil detach -quiet -force "$target" 2>/dev/null ||
    die "cannot detach $target"
}

create() {
  local name="UNTITLED" count=4 from="" size="40m"
  local OPTIND opt
  while getopts "n:c:p:s:" opt; do
    case "$opt" in
      n) name="$OPTARG" ;;
      c) count="$OPTARG" ;;
      p) from="$OPTARG" ;;
      s) size="$OPTARG" ;;
      *) usage >&2; exit 2 ;;
    esac
  done
  shift $((OPTIND - 1))
  [[ $# -eq 1 ]] || { usage >&2; exit 2; }
  local image="$1"
  [[ "$image" == *.dmg ]] || die "IMAGE must end in .dmg"

  local sources=()
  if [[ -n "$from" ]]; then
    while IFS= read -r f; do sources+=("$f"); done < <(find "$from" -maxdepth 1 -type f ! -name '.*' | sort)
  else
    while IFS= read -r f; do sources+=("$f"); done < <(find "$WALLPAPERS" -maxdepth 1 -type f -name '*.heic' | sort)
  fi
  [[ ${#sources[@]} -gt 0 || "$count" -eq 0 ]] || die "no photos to put on the card"

  hdiutil create -quiet -ov -size "$size" -fs ExFAT -volname "$name" -layout MBRSPUD "$image" ||
    die "cannot create $image"

  # Fill it at a private mount point, so nothing watching /Volumes sees a
  # card that isn't ready yet.
  local mnt work
  mnt="$(mktemp -d "${TMPDIR:-/tmp}/fake-card.XXXXXX")"
  work="$(mktemp -d "${TMPDIR:-/tmp}/fake-card-photos.XXXXXX")"
  attach_at "$image" -mountpoint "$mnt" >/dev/null
  trap 'hdiutil detach -quiet -force "$mnt" 2>/dev/null || true; rmdir "$mnt" 2>/dev/null || true; rm -rf "$work"' EXIT
  local dir="$mnt/DCIM/100MSDCF"
  mkdir -p "$dir"
  # Photos are made on this Mac's disk and copied without extended
  # attributes (cp -X).
  local i src ext dst
  for ((i = 0; i < count; i++)); do
    src="${sources[$((i % ${#sources[@]}))]}"
    if [[ -n "$from" ]]; then
      ext="$(printf '%s' "${src##*.}" | tr '[:lower:]' '[:upper:]')"
      dst="$(printf 'DSC%05d.%s' $((i + 1)) "$ext")"
      cp -X "$src" "$dir/$dst"
    else
      dst="$(printf 'DSC%05d.JPG' $((i + 1)))"
      sips -s format jpeg -s formatOptions 80 -Z 1600 "$src" --out "$work/$dst" >/dev/null 2>&1 ||
        die "cannot convert $src"
      cp -X "$work/$dst" "$dir/$dst"
    fi
  done
  # macOS keeps extended attributes it adds itself (provenance) in
  # AppleDouble "._" files on exFAT; a camera writes none.
  find "$mnt" -name '._*' -type f -delete
  hdiutil detach -quiet "$mnt" || hdiutil detach -quiet -force "$mnt"
  rmdir "$mnt" 2>/dev/null || true
  rm -rf "$work"
  trap - EXIT
}

case "${1:-}" in
  create)
    shift
    create "$@"
    ;;
  attach)
    [[ $# -eq 2 ]] || { usage >&2; exit 2; }
    mnt="$(attach_at "$2")"
    [[ -n "$mnt" ]] || die "$2 attached with no volume"
    printf '%s\n' "$mnt"
    ;;
  detach)
    [[ $# -eq 2 ]] || { usage >&2; exit 2; }
    detach "$2"
    ;;
  -h | --help | help)
    usage
    ;;
  *)
    usage >&2
    exit 2
    ;;
esac
