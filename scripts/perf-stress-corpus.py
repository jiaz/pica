#!/usr/bin/env python3
"""Build the stress suite's large NAS folder and name its folders in corpus.json.

Copies camera photos from the NAS library into one folder of their own on the same
share (by default <share>/pica-perf/large-<count>), every --raw-every'th file a RAW
(ARW, CR3 or RAF) and the rest JPEGs, named p00001.<ext> on. The library itself is only
read. Copies already there with the right size are kept, so running it again finishes
or repairs the folder. Then it writes corpus.json's "stress" section:

  large_dir    the folder built here
  raw_dir      the largest real RAW folder in nas_folders (cr3_large)
  hop_parent   the folder of paired_medium, whose subfolders the suite hops across

Delete the folder to remove the corpus; nothing else refers to it.
"""

import argparse
import json
import os
import random
import shutil
import sys
import time

JPEG = {".jpg", ".jpeg"}
RAW = {".arw", ".cr3", ".raf"}
MIN_BYTES = {".jpg": 4 << 20, ".jpeg": 4 << 20, ".arw": 20 << 20, ".cr3": 20 << 20, ".raf": 30 << 20}


def candidates(root):
    """Photo paths under root by kind, without reading or stat-ing them."""
    jpegs, raws = [], []
    for d, dirs, files in os.walk(root):
        dirs[:] = [x for x in dirs if not x.startswith((".", "@", "#"))]
        for f in files:
            ext = os.path.splitext(f)[1].lower()
            if ext in JPEG:
                jpegs.append(os.path.join(d, f))
            elif ext in RAW:
                raws.append(os.path.join(d, f))
    return jpegs, raws


def pick(paths, want, rng):
    """want camera-sized files from paths, in a fixed random order (stat-ing only as many as needed)."""
    rng.shuffle(paths)
    out = []
    for p in paths:
        if len(out) >= want:
            break
        try:
            size = os.stat(p).st_size
        except OSError:
            continue
        if size >= MIN_BYTES[os.path.splitext(p)[1].lower()]:
            out.append((p, size))
    return out


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--perf-home", default=os.environ.get("PICA_PERF_HOME", os.path.expanduser("~/.pica-perf")))
    ap.add_argument("--nas-root", help="Photo library to copy from (default: corpus.json nas_root)")
    ap.add_argument("--dest", help="Folder to build (default: <share>/pica-perf/large-<count>)")
    ap.add_argument("--count", type=int, default=5000)
    ap.add_argument("--raw-every", type=int, default=6, help="Every Nth file is a RAW (default: 6)")
    ap.add_argument("--seed", type=int, default=20261212)
    args = ap.parse_args()

    manifest_path = os.path.join(args.perf_home, "corpus.json")
    with open(manifest_path, "r", encoding="utf-8") as f:
        manifest = json.load(f)
    root = args.nas_root or manifest.get("nas_root")
    if not root or not os.path.isdir(root):
        sys.exit(f"error: NAS library not mounted: {root}")
    dest = args.dest or os.path.join(os.path.dirname(os.path.abspath(root)), "pica-perf", f"large-{args.count}")
    if os.path.abspath(dest).startswith(os.path.abspath(root) + os.sep):
        sys.exit("error: --dest is inside the library; put it beside it so no other app picks it up")

    n_raw = args.count // args.raw_every
    n_jpeg = args.count - n_raw
    print(f"Listing {root} ...", flush=True)
    jpegs, raws = candidates(root)
    rng = random.Random(args.seed)
    jp = pick(jpegs, n_jpeg, rng)
    rw = pick(raws, n_raw, rng)
    if not jp or not rw:
        sys.exit(f"error: found {len(jp)} camera JPEGs and {len(rw)} RAWs under {root}")
    # Fewer distinct sources than slots: repeat them (each copy is a file of its own).
    plan = []
    ji = ri = 0
    for i in range(1, args.count + 1):
        if i % args.raw_every == 0:
            src, size = rw[ri % len(rw)]
            ri += 1
        else:
            src, size = jp[ji % len(jp)]
            ji += 1
        plan.append((src, size, os.path.join(dest, f"p{i:05d}{os.path.splitext(src)[1].upper()}")))
    total = sum(s for _, s, _ in plan)
    print(f"{len(jp)} distinct JPEGs and {len(rw)} distinct RAWs; {args.count} files, {total / 1e9:.1f} GB into {dest}", flush=True)

    os.makedirs(dest, exist_ok=True)
    keep = {os.path.basename(p) for _, _, p in plan}
    for name in os.listdir(dest):
        if name not in keep and not name.startswith("."):
            os.remove(os.path.join(dest, name))
    done_bytes, t0 = 0, time.time()
    for i, (src, size, dst) in enumerate(plan, 1):
        try:
            if os.stat(dst).st_size == size:
                done_bytes += size
                continue
        except OSError:
            pass
        tmp = dst + ".part"
        shutil.copyfile(src, tmp)
        os.replace(tmp, dst)
        done_bytes += size
        if i % 100 == 0 or i == len(plan):
            el = max(1e-6, time.time() - t0)
            print(f"  {i}/{len(plan)} files, {done_bytes / 1e9:.1f} GB, {done_bytes / el / 1e6:.0f} MB/s", flush=True)

    stress = manifest.get("stress") or {}
    stress["large_dir"] = dest
    stress["large_count"] = args.count
    if "cr3_large" in manifest.get("nas_folders", {}):
        stress["raw_dir"] = manifest["nas_folders"]["cr3_large"]["path"]
    if "paired_medium" in manifest.get("nas_folders", {}):
        stress["hop_parent"] = os.path.dirname(manifest["nas_folders"]["paired_medium"]["path"])
    manifest["stress"] = stress
    with open(manifest_path + ".tmp", "w", encoding="utf-8") as f:
        json.dump(manifest, f, indent=2)
    os.replace(manifest_path + ".tmp", manifest_path)
    print(f"Wrote the stress section of {manifest_path}")


if __name__ == "__main__":
    main()
