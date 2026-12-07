#!/usr/bin/env bash
# Builds, attaches and detaches a disk image that looks like a camera card:
# an exFAT volume on an MBR disk, named UNTITLED, holding DCIM/100MSDCF with
# sample JPEGs (some of them RAW+JPEG pairs, over one or more days) and,
# optionally, a clip in PRIVATE/M4ROOT/CLIP with its thumbnail in THMBNL.
# Pica's tests and evidence use it in place of a real card.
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
                             -d DAYS    spread the photos over DAYS days, one
                                        after another from -t (default 1)
                             -t DATE    the first day, YYYYMMDD (default 20261205)
                             -r PAIRS   give the first PAIRS photos a RAW too
                                        (DSC00001.ARW, a small TIFF of the same
                                        picture): RAW+JPEG pairs (default 0)
                             -v         add a 12 s clip, PRIVATE/M4ROOT/CLIP/
                                        C0001.MP4 with C0001M01.XML, and its
                                        thumbnail THMBNL/C0001T01.JPG, on the
                                        last day (ffmpeg makes a playable clip;
                                        without it the clip has only a length)
                             -s SIZE    image size (default 40m)
                           A photo's day is its modification time (09:00 on,
                           a minute apart); the pictures carry no EXIF date.
  attach IMAGE             Attach IMAGE under /Volumes without showing it in
                           Finder (-nobrowse); prints its mount point
  detach TARGET            Eject a mount point or an attached IMAGE: tries
                           again while its volume is busy, then forces it;
                           fails if it is still attached, and does nothing
                           to one that is not attached
  -h, --help               Show this help

Example:
  ./scripts/fake-card.sh create -c 12 -d 3 -r 4 -v /tmp/card.dmg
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

# disk_of prints the whole disk TARGET is on while it is attached: TARGET
# is an attached image, a mount point or a /dev/disk device. It prints
# nothing for one that is not attached.
disk_of() {
  local target="$1" img="" real="" info
  if [[ -f "$target" ]]; then
    img="$(cd "$(dirname "$target")" && pwd)/$(basename "$target")"
    real="$(cd "$(dirname "$target")" && pwd -P)/$(basename "$target")"
  fi
  info="$(hdiutil info)" || die "cannot list attached images"
  printf '%s\n' "$info" | awk -F'\t' -v img="$img" -v real="$real" -v target="${target%/}" '
    /^image-path/ { cur = $0; sub(/^image-path[ \t]*:[ \t]*/, "", cur); next }
    /^\/dev\/disk[0-9]/ && !found {
      dev = $1; sub(/[ \t]+$/, "", dev)
      disk = dev; sub(/s[0-9]+$/, "", disk)
      mnt = $NF; sub(/^[ \t]+/, "", mnt); sub(/[ \t]+$/, "", mnt)
      if (img != "" ? (cur == img || cur == real) : (dev == target || disk == target || mnt == target)) {
        print disk; found = 1
      }
    }'
}

# mounted reports whether DIR is a mount point.
mounted() {
  [[ -d "$1" ]] && [[ "$(stat -f %d "$1" 2>/dev/null)" != "$(stat -f %d "$1/.." 2>/dev/null)" ]]
}

# attached reports whether TARGET is still attached or mounted, and says
# so when hdiutil can't tell.
attached() {
  local disk
  disk="$(disk_of "$1")" || return 0
  [[ -n "$disk" ]] || mounted "$1"
}

# detach ejects TARGET, an attached image, its mount point or its disk.
# While its volume is busy (a file open on it, a process working in it) it
# tries again, three times a second apart, then forces the unmount and the
# detach; it fails when TARGET is still attached after that. A TARGET that
# is not attached is left as it is.
detach() {
  local target="$1" dev err=""
  dev="$(disk_of "$target")"
  if [[ -z "$dev" ]]; then
    mounted "$target" || return 0
    dev="$target"
  fi
  local try
  for try in 1 2 3; do
    err="$(hdiutil detach -quiet "$dev" 2>&1)" && break
    sleep 1
  done
  if attached "$target"; then
    diskutil unmountDisk force "$dev" >/dev/null 2>&1 || true
    err="$(hdiutil detach -quiet -force "$dev" 2>&1)" || true
  fi
  if attached "$target"; then
    die "cannot detach $target ($dev): ${err:-it is still attached}"
  fi
}

# day_stamp prints touch -t's stamp for START (YYYYMMDD) plus DAY days, at
# HOUR o'clock plus MINUTE minutes.
day_stamp() {
  local start="$1" day="$2" hour="$3" minute="$4"
  date -j -v+"${day}"d -v+"${hour}"H -v+"${minute}"M -f %Y%m%d%H%M "${start}0000" +%Y%m%d%H%M
}

# own_bytes makes FILE, a JPEG or a TIFF, a file of its own, as every photo
# a camera writes is: its name after the picture's last byte, where
# readers of the picture stop. Without it, photos made from one picture
# are the same to the byte, and Pica takes them for copies of one photo.
own_bytes() {
  local file="$1"
  case "$(printf '%s' "${file##*.}" | tr '[:lower:]' '[:upper:]')" in
  JPG | JPEG | ARW) printf '%s' "${file##*/}" >>"$file" ;;
  esac
}

# make_clip writes a 12-second MP4 to OUT: a test pattern when ffmpeg is
# installed, else a file holding only what a clip's length is read from
# (ftyp, then moov with an mvhd of 12,000 at a timescale of 1,000).
make_clip() {
  local out="$1"
  if command -v ffmpeg >/dev/null 2>&1 &&
    ffmpeg -nostdin -loglevel error -y -f lavfi -i testsrc2=size=640x360:rate=25 -t 12 \
      -pix_fmt yuv420p "$out" </dev/null; then
    return
  fi
  {
    printf '\x00\x00\x00\x14ftypisom\x00\x00\x02\x00isom'
    printf '\x00\x00\x00\x74moov'
    printf '\x00\x00\x00\x6cmvhd\x00\x00\x00\x00'
    printf '\x00\x00\x00\x00\x00\x00\x00\x00' # created, modified
    printf '\x00\x00\x03\xe8\x00\x00\x2e\xe0'   # timescale 1000, duration 12000
    printf '\x00\x01\x00\x00\x01\x00'             # rate 1.0, volume 1.0
    printf '\x00%.0s' {1..10}                          # reserved
    printf '\x00\x01\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00'
    printf '\x00\x00\x00\x00\x00\x01\x00\x00\x00\x00\x00\x00'
    printf '\x00\x00\x00\x00\x00\x00\x00\x00\x40\x00\x00\x00'   # identity matrix
    printf '\x00%.0s' {1..24}                          # pre-defined
    printf '\x00\x00\x00\x02'                       # next track
  } >"$out"
}

create() {
  local name="UNTITLED" count=4 from="" size="40m" days=1 start="20261205" pairs=0 clip=0
  local OPTIND opt
  while getopts "n:c:p:s:d:t:r:v" opt; do
    case "$opt" in
      n) name="$OPTARG" ;;
      c) count="$OPTARG" ;;
      p) from="$OPTARG" ;;
      s) size="$OPTARG" ;;
      d) days="$OPTARG" ;;
      t) start="$OPTARG" ;;
      r) pairs="$OPTARG" ;;
      v) clip=1 ;;
      *) usage >&2; exit 2 ;;
    esac
  done
  [[ "$days" -ge 1 ]] || die "-d must be at least 1"
  date -j -f %Y%m%d "$start" +%Y%m%d >/dev/null 2>&1 || die "-t must be a date, YYYYMMDD"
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
  trap '(detach "$mnt") 2>/dev/null || true; rmdir "$mnt" 2>/dev/null || true; rm -rf "$work"' EXIT
  local dir="$mnt/DCIM/100MSDCF"
  mkdir -p "$dir"
  # Photos are made on this Mac's disk and copied without extended
  # attributes (cp -X).
  local i src ext dst pic day stamp raw
  for ((i = 0; i < count; i++)); do
    src="${sources[$((i % ${#sources[@]}))]}"
    if [[ -n "$from" ]]; then
      ext="$(printf '%s' "${src##*.}" | tr '[:lower:]' '[:upper:]')"
      dst="$(printf 'DSC%05d.%s' $((i + 1)) "$ext")"
      cp -X "$src" "$dir/$dst"
      own_bytes "$dir/$dst"
      pic="$src"
    else
      dst="$(printf 'DSC%05d.JPG' $((i + 1)))"
      sips -s format jpeg -s formatOptions 80 -Z 1600 "$src" --out "$work/$dst" >/dev/null 2>&1 ||
        die "cannot convert $src"
      cp -X "$work/$dst" "$dir/$dst"
      own_bytes "$dir/$dst"
      pic="$work/$dst"
    fi
    day=$((i * days / count))
    stamp="$(day_stamp "$start" "$day" 9 "$i")"
    touch -t "$stamp" "$dir/$dst"
    if ((i < pairs)); then
      raw="$(printf 'DSC%05d.ARW' $((i + 1)))"
      sips -s format tiff -Z 640 "$pic" --out "$work/$raw" >/dev/null 2>&1 || die "cannot convert $pic"
      cp -X "$work/$raw" "$dir/$raw"
      own_bytes "$dir/$raw"
      touch -t "$stamp" "$dir/$raw"
    fi
  done
  if ((clip)); then
    local m4="$mnt/PRIVATE/M4ROOT"
    mkdir -p "$m4/CLIP" "$m4/THMBNL"
    make_clip "$work/C0001.MP4"
    cp -X "$work/C0001.MP4" "$m4/CLIP/C0001.MP4"
    printf '<?xml version="1.0" encoding="UTF-8"?>\n<NonRealTimeMeta><Duration value="300"/></NonRealTimeMeta>\n' >"$m4/CLIP/C0001M01.XML"
    if ((${#sources[@]} > 0)); then
      sips -s format jpeg -Z 320 "${sources[0]}" --out "$work/C0001T01.JPG" >/dev/null 2>&1 ||
        die "cannot make the clip's thumbnail"
      cp -X "$work/C0001T01.JPG" "$m4/THMBNL/C0001T01.JPG"
    fi
    stamp="$(day_stamp "$start" $((days - 1)) 17 0)"
    touch -t "$stamp" "$m4/CLIP/C0001.MP4" "$m4/CLIP/C0001M01.XML"
  fi
  # macOS keeps extended attributes it adds itself (provenance) in
  # AppleDouble "._" files on exFAT; a camera writes none.
  find "$mnt" -name '._*' -type f -delete
  detach "$mnt"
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
