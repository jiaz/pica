#!/usr/bin/env bash
set -euo pipefail

# Build a deterministic local standard test corpus manifest from a real NAS photo library.
# All generated state lives under ~/.pica-perf (strictly outside git — never committed).

NAS_ROOT="${PICA_NAS_ROOT:-}"
PERF_HOME="${PICA_PERF_HOME:-$HOME/.pica-perf}"
FORCE=0

usage() {
  cat <<'EOF'
Usage: ./scripts/perf-corpus.sh [options]

Scans a local NAS photo collection and generates a deterministic benchmark corpus
manifest under ~/.pica-perf/corpus.json plus lightweight symlink folders under
~/.pica-perf/sets/ (zero file duplication; all reads hit the real NAS over SMB).

Options:
  --nas-root <path>   NAS photo root (or set $PICA_NAS_ROOT; reuses corpus.json nas_root if already generated)
  --perf-home <path>  Local perf workspace (default: ~/.pica-perf or $PICA_PERF_HOME)
  --force             Rebuild corpus manifest and reset cold epoch counter
  -h, --help          Show this help
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --nas-root) NAS_ROOT="$2"; shift 2 ;;
    --perf-home) PERF_HOME="$2"; shift 2 ;;
    --force) FORCE=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "error: unknown option: $1" >&2; usage >&2; exit 1 ;;
  esac
done

if [[ -z "$NAS_ROOT" && -f "$PERF_HOME/corpus.json" ]]; then
  NAS_ROOT="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("nas_root",""))' "$PERF_HOME/corpus.json" 2>/dev/null || true)"
fi

if [[ -z "$NAS_ROOT" ]]; then
  echo "error: specify --nas-root <path> or set PICA_NAS_ROOT" >&2
  exit 1
fi

if [[ ! -d "$NAS_ROOT" ]]; then
  echo "error: NAS root not mounted or missing: $NAS_ROOT" >&2
  exit 1
fi

mkdir -p "$PERF_HOME/sets" "$PERF_HOME/baselines" "$PERF_HOME/runs"

python3 - "$NAS_ROOT" "$PERF_HOME" "$FORCE" <<'PYEOF'
import collections
import json
import os
import shutil
import sys
import time

nas_root = os.path.abspath(sys.argv[1])
perf_home = os.path.abspath(sys.argv[2])
force = sys.argv[3] == "1"
manifest_path = os.path.join(perf_home, "corpus.json")
state_path = os.path.join(perf_home, "state.json")
sets_root = os.path.join(perf_home, "sets")

RAW_EXTS = {".arw", ".cr3", ".cr2", ".raf", ".nef", ".dng", ".orf", ".rw2"}
PROC_EXTS = {".jpg", ".jpeg", ".heic", ".heif", ".png", ".webp"}

def natural_key(s):
    import re
    return [int(p) if p.isdigit() else p.lower() for p in re.split(r"(\d+)", s)]

def scan_dir_files(path):
    """Return sorted list of regular image filenames in dir (single scandir pass)."""
    files = []
    try:
        for e in os.scandir(path):
            if e.name.startswith(".") or not e.is_file(follow_symlinks=False):
                continue
            ext = os.path.splitext(e.name)[1].lower()
            if ext in RAW_EXTS or ext in PROC_EXTS:
                files.append(e.name)
    except OSError:
        return []
    files.sort(key=natural_key)
    return files

def discover_candidates(root):
    """Find rich representative folders without walking millions of deep files."""
    candidates = []
    def visit(path, depth):
        try:
            entries = list(os.scandir(path))
        except OSError:
            return
        exts = collections.Counter()
        stems = collections.defaultdict(set)
        subdirs = []
        for e in entries:
            if e.name.startswith("."):
                continue
            if e.is_dir(follow_symlinks=False):
                subdirs.append(e.path)
            elif e.is_file(follow_symlinks=False):
                stem, ext = os.path.splitext(e.name)
                ext = ext.lower()
                if ext in RAW_EXTS or ext in PROC_EXTS:
                    exts[ext] += 1
                    stems[stem.lower()].add(ext)
        total = sum(exts.values())
        if total >= 25:
            pairs = sum(
                1 for v in stems.values()
                if (v & RAW_EXTS) and (v & PROC_EXTS)
            )
            candidates.append({
                "path": path,
                "total": total,
                "exts": dict(exts),
                "pairs": pairs,
                "arw": exts.get(".arw", 0),
                "cr3": exts.get(".cr3", 0),
                "raf": exts.get(".raf", 0),
                "jpg": exts.get(".jpg", 0) + exts.get(".jpeg", 0),
            })
        if depth < 4:
            # Prefer newest years/folders first (e.g., Lightroom/Photos/2026, 2025, 2024)
            # while bounding SMB scandir count so corpus discovery finishes in a few seconds.
            subdirs.sort(key=lambda p: natural_key(os.path.basename(p)), reverse=True)
            limit = 16 if depth == 3 else (4 if depth == 2 else 12)
            for d in subdirs[:limit]:
                visit(d, depth + 1)

    visit(root, 0)
    return candidates

print(f"Scanning NAS photo library under {nas_root} ...")
cands = discover_candidates(nas_root)
if not cands:
    sys.exit(f"error: no photo folders with >=25 images found under {nas_root}")

def pick_best(filter_fn, sort_fn):
    matches = [c for c in cands if filter_fn(c)]
    if not matches:
        return None
    matches.sort(key=sort_fn, reverse=True)
    return matches[0]

# Minimum file sizes to guarantee realistic, full-resolution camera workloads
# (no tiny web exports, thumbnails, or low-res snapshots).
MIN_JPG_BYTES = 6 * 1024 * 1024   # >= 6 MB full-res camera JPEG
MIN_ARW_BYTES = 20 * 1024 * 1024  # >= 20 MB Sony RAW
MIN_CR3_BYTES = 20 * 1024 * 1024  # >= 20 MB Canon RAW
MIN_RAF_BYTES = 35 * 1024 * 1024  # >= 35 MB Fujifilm RAW

# Pick canonical representative real NAS folders:
# 1. Paired ARW+JPG folder (largest with >= 40 pairs)
paired_dirs = sorted(
    [c for c in cands if c["pairs"] >= 40 and c["arw"] >= 40],
    key=lambda c: c["pairs"],
    reverse=True,
)
# 2. All folders with ARWs (for 80-file canonical ARW + disjoint cold epochs)
arw_dirs = sorted(
    [c for c in cands if c["arw"] >= 25],
    key=lambda c: c["arw"],
    reverse=True,
)
# 3. Large JPEG folder for M10 ReadDir benchmark (prefer RAW-free large folder)
jpeg_dirs = sorted(
    [c for c in cands if c["jpg"] >= 60 and c["arw"] == 0 and c["cr3"] == 0 and c["raf"] == 0],
    key=lambda c: c["jpg"],
    reverse=True,
)
# 4. All folders containing JPEGs (we filter individual JPEGs by >= MIN_JPG_BYTES
# so canonical & cold sets use genuine high-res camera JPEGs, never tiny exports)
any_jpeg_dirs = sorted(
    [c for c in cands if c["jpg"] >= 25],
    key=lambda c: (c["arw"] == 0 and c["cr3"] == 0 and c["raf"] == 0, c["jpg"]),
    reverse=True,
)
# 5. Large CR3 folder
cr3_dirs = sorted(
    [c for c in cands if c["cr3"] >= 60],
    key=lambda c: c["cr3"],
    reverse=True,
)
# 6. Large RAF folder
raf_dirs = sorted(
    [c for c in cands if c["raf"] >= 40],
    key=lambda c: c["raf"],
    reverse=True,
)

if not paired_dirs or not any_jpeg_dirs:
    sys.exit("error: expected at least one ARW+JPG paired folder and one JPEG folder on NAS")

canonical_paired = paired_dirs[0]
canonical_jpeg = jpeg_dirs[0] if jpeg_dirs else any_jpeg_dirs[0]
canonical_cr3 = cr3_dirs[0] if cr3_dirs else None
canonical_raf = raf_dirs[0] if raf_dirs else None

def file_size(p):
    try:
        return os.stat(p).st_size
    except OSError:
        return 0

# Collect pools of full-resolution real files across discovered folders.
def collect_pairs(dirs, min_arw=MIN_ARW_BYTES, min_jpg=3 * 1024 * 1024):
    out = []
    seen = set()
    for d in dirs:
        files = scan_dir_files(d["path"])
        by_stem = collections.defaultdict(dict)
        for name in files:
            stem, ext = os.path.splitext(name)
            el = ext.lower()
            if el == ".arw":
                by_stem[stem.lower()]["arw"] = os.path.join(d["path"], name)
            elif el in (".jpg", ".jpeg"):
                by_stem[stem.lower()]["jpg"] = os.path.join(d["path"], name)
        for stem in sorted(by_stem.keys(), key=natural_key):
            entry = by_stem[stem]
            if "arw" in entry and "jpg" in entry:
                if entry["arw"] in seen:
                    continue
                if file_size(entry["arw"]) >= min_arw and file_size(entry["jpg"]) >= min_jpg:
                    seen.add(entry["arw"])
                    out.append(entry)
    return out

def collect_by_ext(dirs, ext_set, min_bytes=0, exclude=None):
    out = []
    seen = set(exclude or ())
    for d in dirs:
        for name in scan_dir_files(d["path"]):
            if os.path.splitext(name)[1].lower() in ext_set:
                p = os.path.join(d["path"], name)
                if p in seen:
                    continue
                if min_bytes <= 0 or file_size(p) >= min_bytes:
                    seen.add(p)
                    out.append(p)
    return out

all_pairs = collect_pairs(paired_dirs[:10])
pair_arw_set = {p["arw"] for p in all_pairs}
pair_jpg_set = {p["jpg"] for p in all_pairs}

# Build full-res ARW pool: paired ARWs first, then standalone ARWs
all_arws = [p["arw"] for p in all_pairs] + collect_by_ext(arw_dirs[:12], {".arw"}, MIN_ARW_BYTES, exclude=pair_arw_set)

# Build full-res JPEG pool (>= 6 MB): prefer standalone high-res JPEGs first, then
# supplement with high-res camera JPEGs from paired folders (kept disjoint per epoch).
all_jpegs = collect_by_ext(any_jpeg_dirs[:24], {".jpg", ".jpeg"}, MIN_JPG_BYTES, exclude=pair_jpg_set)
if len(all_jpegs) < 460:
    all_jpegs += collect_by_ext(any_jpeg_dirs[:24], {".jpg", ".jpeg"}, MIN_JPG_BYTES, exclude=set(all_jpegs))
if len(all_jpegs) < 300:
    # Fallback only if library lacks enough >=6MB JPEGs
    all_jpegs += collect_by_ext(any_jpeg_dirs[:24], {".jpg", ".jpeg"}, 3 * 1024 * 1024, exclude=set(all_jpegs))

all_cr3s = collect_by_ext(cr3_dirs[:6], {".cr3"}, MIN_CR3_BYTES)
all_rafs = collect_by_ext(raf_dirs[:6], {".raf"}, MIN_RAF_BYTES)

# Grid thumbnails take a JPEG's embedded MPF preview when it has one, reading a
# few hundred KB, and decode the whole file otherwise. has_grid_preview mirrors
# that check (extractJPEGGridFast in internal/thumbcache/exif_thumb.go): an MPF
# Large Thumbnail (class 1 or 2) of at most 4 MiB inside the file, a color JPEG
# whose long side is at least 512 pixels.
HEAD_BYTES = 128 << 10
MAX_MPF_PREVIEW = 4 << 20
GRID_MIN_SIDE = 512

def jpeg_segments(buf):
    """Yield (marker, payload offset, payload) for a JPEG's header segments."""
    if buf[:2] != b"\xff\xd8":
        return
    i = 2
    while i + 4 <= len(buf) and buf[i] == 0xFF:
        while i < len(buf) and buf[i] == 0xFF:
            i += 1
        if i >= len(buf):
            return
        marker = buf[i]
        i += 1
        if marker in (0xDA, 0xD9):
            return
        if marker == 0x01 or 0xD0 <= marker <= 0xD7:
            continue
        if i + 2 > len(buf):
            return
        seg_len = int.from_bytes(buf[i:i + 2], "big")
        if seg_len < 2 or i + seg_len > len(buf):
            return
        yield marker, i + 2, buf[i + 2:i + seg_len]
        i += seg_len

def mpf_preview(tiff, base):
    """Return (file offset, length) of an MPF index's best display preview."""
    if tiff[:4] == b"II*\x00":
        order = "little"
    elif tiff[:4] == b"MM\x00*":
        order = "big"
    else:
        return None
    u16 = lambda b: int.from_bytes(b[:2], order)
    u32 = lambda b: int.from_bytes(b[:4], order)
    ifd = u32(tiff[4:8])
    if ifd < 8 or ifd + 2 > len(tiff):
        return None
    count = u16(tiff[ifd:ifd + 2])
    if ifd + 2 + count * 12 > len(tiff):
        return None
    n_images = entries = 0
    for k in range(count):
        e = tiff[ifd + 2 + k * 12:ifd + 14 + k * 12]
        tag = u16(e[0:2])
        if tag == 0xB001:
            n_images = u32(e[8:12])
        elif tag == 0xB002:
            entries = u32(e[8:12])
    if n_images < 2 or entries < 8 or entries + n_images * 16 > len(tiff):
        return None
    best, found = 0, None
    for k in range(1, n_images):
        ent = tiff[entries + k * 16:entries + (k + 1) * 16]
        mp_type = u32(ent[0:4]) & 0x00FFFFFF
        size, rel = u32(ent[4:8]), u32(ent[8:12])
        if rel <= 0 or size <= 4 or size > MAX_MPF_PREVIEW:
            continue
        score = {0x010002: 3, 0x010001: 2}.get(mp_type, 0)
        if score > best:
            best, found = score, (base + rel, size)
    return found

def mpf_preview_slice(head):
    """Return (file offset, length) of the MPF preview grid thumbnails would use."""
    for marker, start, payload in jpeg_segments(head):
        if marker == 0xE2 and payload.startswith(b"MPF\x00"):
            found = mpf_preview(payload[4:], start + 4)
            if found:
                return found
    return None

def jpeg_frame(buf):
    """Return (width, height, components) from a JPEG's start-of-frame, or None."""
    for marker, _, payload in jpeg_segments(buf):
        if marker in (0xC0, 0xC1, 0xC2) and len(payload) >= 6:
            return int.from_bytes(payload[3:5], "big"), int.from_bytes(payload[1:3], "big"), payload[5]
    return None

def has_grid_preview(path):
    try:
        with open(path, "rb") as f:
            found = mpf_preview_slice(f.read(HEAD_BYTES))
            if not found or found[0] + found[1] > file_size(path):
                return False
            f.seek(found[0])
            frame = jpeg_frame(f.read(found[1]))
    except OSError:
        return False
    return bool(frame) and frame[2] != 1 and max(frame[0], frame[1]) >= GRID_MIN_SIDE

def first_by_preview(pool, want_preview, count):
    out = []
    for p in pool:
        if len(out) == count:
            break
        if has_grid_preview(p) == want_preview:
            out.append(p)
    return out

# Reserve canonical slices (completely disjoint from cold epochs!).
# CANON_ARWS=80 ensures filmstrip open (0..21 + overscan 22..43) and scroll-to-end
# (58..79) have zero overlap.
CANON_PAIRS = 48
CANON_ARWS = 80
CANON_JPEGS = 80
CANON_JPEG_PLAINS = 80
CANON_CR3S = 36
CANON_RAFS = 36
LARGE_JPGS = 150
LARGE_ARWS = 75
LARGE_CR3S = 45
LARGE_RAFS = 30

canon_pairs = all_pairs[:CANON_PAIRS]
canon_arws = all_arws[:CANON_ARWS]
# Two canonical JPEG sets, one per grid thumbnail path: camera JPEGs with an MPF
# preview, and JPEGs whose only embedded image is the small EXIF thumbnail.
canon_jpegs = first_by_preview(all_jpegs, True, CANON_JPEGS)
canon_jpeg_plains = first_by_preview(all_jpegs, False, CANON_JPEG_PLAINS)
canon_cr3s = all_cr3s[:CANON_CR3S]
canon_rafs = all_rafs[:CANON_RAFS]

canon_arw_used = set(canon_arws) | {p["arw"] for p in canon_pairs}
canon_jpg_used = set(all_jpegs[:LARGE_JPGS]) | set(canon_jpegs) | set(canon_jpeg_plains) | {p["jpg"] for p in canon_pairs}

rem_pairs = [p for p in all_pairs[CANON_PAIRS:] if p["arw"] not in canon_arw_used]
rem_arws = [p for p in all_arws if p not in canon_arw_used]
rem_jpegs = [p for p in all_jpegs if p not in canon_jpg_used]
rem_cr3s = all_cr3s[max(CANON_CR3S, LARGE_CR3S):]
rem_rafs = all_rafs[max(CANON_RAFS, LARGE_RAFS):]

def make_symlink_dir(rel_name, entries):
    """Create a deterministic symlink directory pointing to real NAS files."""
    target = os.path.join(sets_root, rel_name)
    if os.path.exists(target):
        shutil.rmtree(target)
    os.makedirs(target, exist_ok=True)
    links = []
    for i, item in enumerate(entries):
        if isinstance(item, tuple):
            link_name, src = item
        else:
            src = item
            ext = os.path.splitext(src)[1]
            link_name = f"img_{i+1:04d}{ext}"
        dst = os.path.join(target, link_name)
        os.symlink(src, dst)
        links.append(dst)
    return target, links

# Build canonical symlink sets (anonymized names, real NAS symlink targets!)
canon_jpeg_dir, canon_jpeg_links = make_symlink_dir("canonical/jpeg", canon_jpegs)
canon_jpeg_plain_dir, canon_jpeg_plain_links = make_symlink_dir("canonical/jpeg_plain", canon_jpeg_plains)
canon_arw_dir, canon_arw_links = make_symlink_dir("canonical/arw", canon_arws)
canon_pair_entries = []
for i, p in enumerate(canon_pairs):
    stem = f"pair_{i+1:04d}"
    canon_pair_entries.append((stem + os.path.splitext(p["jpg"])[1], p["jpg"]))
    canon_pair_entries.append((stem + os.path.splitext(p["arw"])[1], p["arw"]))
canon_paired_dir, _ = make_symlink_dir("canonical/paired", canon_pair_entries)

canon_cr3_dir, canon_cr3_links = ("", [])
if canon_cr3s:
    canon_cr3_dir, canon_cr3_links = make_symlink_dir("canonical/cr3", canon_cr3s)
canon_raf_dir, canon_raf_links = ("", [])
if canon_rafs:
    canon_raf_dir, canon_raf_links = make_symlink_dir("canonical/raf", canon_rafs)

# Large mixed canonical grid set (300 full-res photos: 150 JPG + 75 ARW + 45 CR3 + 30 RAF)
large_grid_sources = []
large_grid_sources.extend(all_jpegs[:LARGE_JPGS])
large_grid_sources.extend(all_arws[:LARGE_ARWS])
large_grid_sources.extend(all_cr3s[:LARGE_CR3S])
large_grid_sources.extend(all_rafs[:LARGE_RAFS])
canon_grid_large_dir, canon_grid_large_links = make_symlink_dir("canonical/grid_large", large_grid_sources)

# Dedicated 200-file mixed canonical set (100 JPG + 50 ARW + 30 CR3 + 20 RAF) for Grid & Filmstrip fast-scroll
fast_scroll_200_sources = []
fast_scroll_200_sources.extend(all_jpegs[:100])
fast_scroll_200_sources.extend(all_arws[:50])
fast_scroll_200_sources.extend(all_cr3s[:30])
fast_scroll_200_sources.extend(all_rafs[:20])
canon_fast_scroll_200_dir, canon_fast_scroll_200_links = make_symlink_dir("canonical/fast_scroll_200", fast_scroll_200_sources)

# Build disjoint cold epochs (each epoch has fresh, never-overlapping NAS files!).
# Per epoch budget:
#   - 3 launch_jpeg + 3 launch_arw (each in its own isolated symlink dir)
#   - 24 grid_jpeg (each with an MPF preview), 24 grid_arw, 16 grid_cr3, 16 grid_raf
#   - 10 jump_jpeg, 10 jump_arw (allows 2 un-prefetched jumps at indices 5 and 9)
#   - 6 jump_cr3, 6 jump_raf (index 5 >=5 away from 0)
#   - 4 pair_switch (4 pairs)
#   - 10 browse_raw (10 ARWs)
EPOCH_PAIR_ONLY = 4
EPOCH_ARWS = 47   # 3 + 24 + 10 + 10
EPOCH_JPEGS = 13  # 3 + 10
EPOCH_GRID_JPEGS = 24
EPOCH_CR3S = 22   # 16 + 6
EPOCH_RAFS = 22   # 16 + 6

# Reserve 4 pairs per epoch first, then allocate standalone ARWs & JPEGs without overlap.
max_epochs = min(
    8,
    len(rem_pairs) // EPOCH_PAIR_ONLY,
    len(rem_arws) // (EPOCH_ARWS + EPOCH_PAIR_ONLY),
    len(rem_jpegs) // (EPOCH_JPEGS + EPOCH_GRID_JPEGS),
)
if max_epochs < 1:
    max_epochs = max(1, min(len(rem_pairs) // max(1, EPOCH_PAIR_ONLY), len(rem_jpegs) // 24))

used_epoch_arws = set()
used_epoch_jpgs = set()
pair_cursor = 0
arw_cursor = 0
jpg_cursor = 0
grid_jpg_cursor = 0

def take_next(pool, cursor, count, used_set, keep=None):
    out = []
    while cursor < len(pool) and len(out) < count:
        p = pool[cursor]
        cursor += 1
        if p not in used_set and (keep is None or keep(p)):
            used_set.add(p)
            out.append(p)
    return out, cursor

cold_epochs = []
for e in range(max_epochs):
    ep_pairs = []
    while pair_cursor < len(rem_pairs) and len(ep_pairs) < EPOCH_PAIR_ONLY:
        pr = rem_pairs[pair_cursor]
        pair_cursor += 1
        if pr["arw"] not in used_epoch_arws and pr["jpg"] not in used_epoch_jpgs:
            used_epoch_arws.add(pr["arw"])
            used_epoch_jpgs.add(pr["jpg"])
            ep_pairs.append(pr)

    ep_arws, arw_cursor = take_next(rem_arws, arw_cursor, EPOCH_ARWS, used_epoch_arws)
    # Every epoch's grid_jpeg folder takes JPEGs with an MPF preview, so
    # nas-cold grid_open jpeg times the same thumbnail path in each epoch.
    ep_grid_jpegs, grid_jpg_cursor = take_next(rem_jpegs, grid_jpg_cursor, EPOCH_GRID_JPEGS, used_epoch_jpgs, has_grid_preview)
    ep_jpegs, jpg_cursor = take_next(rem_jpegs, jpg_cursor, EPOCH_JPEGS, used_epoch_jpgs)
    if len(ep_arws) < 37 or len(ep_grid_jpegs) < EPOCH_GRID_JPEGS or len(ep_jpegs) < EPOCH_JPEGS or len(ep_pairs) < 2:
        break
    ep_cr3s = rem_cr3s[e * EPOCH_CR3S : (e + 1) * EPOCH_CR3S] if len(rem_cr3s) >= (e + 1) * EPOCH_CR3S else []
    ep_rafs = rem_rafs[e * EPOCH_RAFS : (e + 1) * EPOCH_RAFS] if len(rem_rafs) >= (e + 1) * EPOCH_RAFS else []

    prefix = f"epochs/e{e:02d}"
    _, launch_jpeg = make_symlink_dir(f"{prefix}/launch_jpeg", ep_jpegs[:3])
    grid_jpeg_dir, _ = make_symlink_dir(f"{prefix}/grid_jpeg", ep_grid_jpegs)
    jump_jpeg_dir, _ = make_symlink_dir(f"{prefix}/jump_jpeg", ep_jpegs[3:13])

    _, launch_arw = make_symlink_dir(f"{prefix}/launch_arw", ep_arws[:3])
    grid_arw_dir, _ = make_symlink_dir(f"{prefix}/grid_arw", ep_arws[3:27])
    jump_arw_dir, _ = make_symlink_dir(f"{prefix}/jump_arw", ep_arws[27:37])

    pair_entries = []
    for i, p in enumerate(ep_pairs):
        stem = f"coldpair_{i+1:02d}"
        pair_entries.append((stem + os.path.splitext(p["jpg"])[1], p["jpg"]))
        pair_entries.append((stem + os.path.splitext(p["arw"])[1], p["arw"]))
    pair_dir, _ = make_symlink_dir(f"{prefix}/paired", pair_entries)
    browse_arw_dir, _ = make_symlink_dir(f"{prefix}/browse_arw", ep_arws[37:47])

    grid_cr3_dir, jump_cr3_dir = "", ""
    if len(ep_cr3s) >= 22:
        grid_cr3_dir, _ = make_symlink_dir(f"{prefix}/grid_cr3", ep_cr3s[:16])
        jump_cr3_dir, _ = make_symlink_dir(f"{prefix}/jump_cr3", ep_cr3s[16:22])

    grid_raf_dir, jump_raf_dir = "", ""
    if len(ep_rafs) >= 22:
        grid_raf_dir, _ = make_symlink_dir(f"{prefix}/grid_raf", ep_rafs[:16])
        jump_raf_dir, _ = make_symlink_dir(f"{prefix}/jump_raf", ep_rafs[16:22])

    cold_epochs.append({
        "id": e,
        "launch_jpeg": launch_jpeg,
        "launch_arw": launch_arw,
        "grid_jpeg_dir": grid_jpeg_dir,
        "jump_jpeg_dir": jump_jpeg_dir,
        "grid_arw_dir": grid_arw_dir,
        "jump_arw_dir": jump_arw_dir,
        "paired_dir": pair_dir,
        "browse_arw_dir": browse_arw_dir,
        "grid_cr3_dir": grid_cr3_dir,
        "jump_cr3_dir": jump_cr3_dir,
        "grid_raf_dir": grid_raf_dir,
        "jump_raf_dir": jump_raf_dir,
    })

# Real NAS directories for direct SMB ReadDir / sidebar-neighbors benchmarking (M10)
nas_folders = {
    "paired_medium": {"path": canonical_paired["path"], "count": canonical_paired["total"], "pairs": canonical_paired["pairs"]},
    "jpeg_large": {"path": canonical_jpeg["path"], "count": canonical_jpeg["total"]},
}
if canonical_cr3:
    nas_folders["cr3_large"] = {"path": canonical_cr3["path"], "count": canonical_cr3["total"]}
if canonical_raf:
    nas_folders["raf_medium"] = {"path": canonical_raf["path"], "count": canonical_raf["total"]}
if len(paired_dirs) > 1:
    nas_folders["paired_alt"] = {"path": paired_dirs[1]["path"], "count": paired_dirs[1]["total"], "pairs": paired_dirs[1]["pairs"]}

manifest = {
    "version": 1,
    "generated_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
    "nas_root": nas_root,
    "canonical": {
        "jpeg_dir": canon_jpeg_dir,
        "jpeg_count": len(canon_jpeg_links),
        "jpeg_plain_dir": canon_jpeg_plain_dir,
        "jpeg_plain_count": len(canon_jpeg_plain_links),
        "arw_dir": canon_arw_dir,
        "arw_count": len(canon_arw_links),
        "paired_dir": canon_paired_dir,
        "paired_count": len(canon_pairs),
        "cr3_dir": canon_cr3_dir,
        "cr3_count": len(canon_cr3_links),
        "raf_dir": canon_raf_dir,
        "raf_count": len(canon_raf_links),
        "grid_large_dir": canon_grid_large_dir,
        "grid_large_count": len(canon_grid_large_links),
        "fast_scroll_200_dir": canon_fast_scroll_200_dir,
        "fast_scroll_200_count": len(canon_fast_scroll_200_links),
        "launch_jpeg": canon_jpeg_links[0] if canon_jpeg_links else "",
        "launch_arw": canon_arw_links[0] if canon_arw_links else "",
    },
    "nas_folders": nas_folders,
    "cold_epochs": cold_epochs,
}
# The stress section is perf-stress-corpus.py's: keep it across a rebuild.
if os.path.exists(manifest_path):
    try:
        with open(manifest_path, "r", encoding="utf-8") as f:
            old_stress = json.load(f).get("stress")
        if old_stress:
            manifest["stress"] = old_stress
    except (OSError, ValueError):
        pass

with open(manifest_path, "w", encoding="utf-8") as f:
    json.dump(manifest, f, indent=2)

if force or not os.path.exists(state_path):
    with open(state_path, "w", encoding="utf-8") as f:
        json.dump({"next_epoch": 0}, f, indent=2)

print(f"Wrote corpus manifest: {manifest_path}")
print(f"  Canonical sets: jpeg={len(canon_jpeg_links)}, jpeg_plain={len(canon_jpeg_plain_links)}, arw={len(canon_arw_links)}, paired={len(canon_pairs)}, cr3={len(canon_cr3_links)}, raf={len(canon_raf_links)}, grid_large={len(canon_grid_large_links)}")
nas_summary = ", ".join(f"{k}({v['count']})" for k, v in nas_folders.items())
print(f"  Real NAS dirs:  {nas_summary}")
print(f"  Cold epochs:    {len(cold_epochs)} disjoint NAS epochs (zero file overlap)")
PYEOF
