#!/usr/bin/env bash
set -euo pipefail

# Repeatable, automation-loop-friendly performance benchmark runner for Pica on macOS + real NAS.
# All corpus state and run outputs live under ~/.pica-perf (strictly outside git).

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PERF_HOME="${PICA_PERF_HOME:-$HOME/.pica-perf}"
NAS_ROOT="${PICA_NAS_ROOT:-}"
SUITES="all"
SAVE_BASELINE=""
COMPARE_TO=""
SKIP_BUILD=0
LAUNCH_ITERS=3
EPOCH_OVERRIDE=""
FAIL_ON_REGRESSION=0
RUN_ID=""

usage() {
  cat <<'EOF'
Usage: ./scripts/perf-bench.sh [options]

Runs Pica's macOS performance benchmark suite against the local NAS corpus and
writes machine-readable report.json + summary.md under ~/.pica-perf/runs/<ts>/.

Options:
  --suite <list>          Comma-separated suites: launch,thumbs,photo,input,smoothness,fastscroll,guardrails,stress,all (default: all)
  --save-baseline <name>  Save report.json & summary.md under ~/.pica-perf/baselines/<name>.{json,md}
  --compare <file.json>   Compare this run against a saved baseline report.json
  --fail-on-regression    Exit non-zero if --compare detects regressions (for automation loops)
  --launch-iters <N>      Iterations per launch scenario (default: 3)
  --epoch <N>             Pin cold NAS epoch index instead of auto-rotating
  --skip-build            Reuse existing dist/Pica.app for M1 launch benchmark
  --run-id <id>           Name the run directory ~/.pica-perf/runs/<id> (default: a UTC timestamp)
  --nas-root <path>       NAS photo root (or set $PICA_NAS_ROOT; reuses corpus.json nas_root when present)
  --perf-home <path>      Local perf workspace (default: ~/.pica-perf)
  -h, --help              Show this help
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --suite) SUITES="$2"; shift 2 ;;
    --save-baseline) SAVE_BASELINE="$2"; shift 2 ;;
    --compare) COMPARE_TO="$2"; shift 2 ;;
    --fail-on-regression) FAIL_ON_REGRESSION=1; shift ;;
    --launch-iters) LAUNCH_ITERS="$2"; shift 2 ;;
    --epoch) EPOCH_OVERRIDE="$2"; shift 2 ;;
    --skip-build) SKIP_BUILD=1; shift ;;
    --run-id) RUN_ID="$2"; shift 2 ;;
    --nas-root) NAS_ROOT="$2"; shift 2 ;;
    --perf-home) PERF_HOME="$2"; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) echo "error: unknown option: $1" >&2; usage >&2; exit 1 ;;
  esac
done

MANIFEST="$PERF_HOME/corpus.json"
STATE_FILE="$PERF_HOME/state.json"

if [[ ! -f "$MANIFEST" ]]; then
  if [[ -z "$NAS_ROOT" ]]; then
    echo "error: corpus manifest missing ($MANIFEST); pass --nas-root <path> or set PICA_NAS_ROOT" >&2
    exit 1
  fi
  echo "Corpus manifest missing; generating from $NAS_ROOT ..."
  "$ROOT/scripts/perf-corpus.sh" --nas-root "$NAS_ROOT" --perf-home "$PERF_HOME"
fi

if [[ -z "$NAS_ROOT" ]]; then
  NAS_ROOT="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("nas_root",""))' "$MANIFEST" 2>/dev/null || true)"
fi

if [[ -z "$NAS_ROOT" || ! -d "$NAS_ROOT" ]]; then
  echo "error: NAS root not mounted: $NAS_ROOT" >&2
  exit 1
fi

# Determine cold epoch (auto-rotating across disjoint NAS shards to avoid macOS UBC/SMB cache hits).
EPOCH="$(python3 - "$MANIFEST" "$STATE_FILE" "$EPOCH_OVERRIDE" <<'PYEOF'
import json, os, sys
manifest = json.load(open(sys.argv[1]))
n = max(1, len(manifest.get("cold_epochs", [])))
override = sys.argv[3]
if override != "":
    ep = int(override) % n
else:
    state = {"next_epoch": 0}
    if os.path.exists(sys.argv[2]):
        try:
            state = json.load(open(sys.argv[2]))
        except Exception:
            pass
    ep = int(state.get("next_epoch", 0)) % n
    state["next_epoch"] = (ep + 1) % n
    with open(sys.argv[2], "w") as f:
        json.dump(state, f, indent=2)
print(ep)
PYEOF
)"

TS="${RUN_ID:-$(date -u +%Y%m%d-%H%M%S)}"
RUN_DIR="$PERF_HOME/runs/$TS"
if [[ -e "$RUN_DIR" ]]; then
  echo "error: $RUN_DIR already exists" >&2
  exit 1
fi
mkdir -p "$RUN_DIR" "$PERF_HOME/baselines"

# Isolated per-run persistent cache dirs for warm-tier tests (never touches ~/Library/Caches/com.flintwright.pica).
WARM_THUMB_DIR="$RUN_DIR/cache-thumbs"
WARM_RENDER_DIR="$RUN_DIR/cache-renders"
mkdir -p "$WARM_THUMB_DIR" "$WARM_RENDER_DIR"

# Record host & git metadata
python3 - "$ROOT" "$RUN_DIR/meta.json" "$TS" "$EPOCH" <<'PYEOF'
import json, os, subprocess, sys
root, out_path, ts, ep = sys.argv[1], sys.argv[2], sys.argv[3], int(sys.argv[4])
def cmd(*args):
    try:
        return subprocess.check_output(args, cwd=root, stderr=subprocess.DEVNULL).decode().strip()
    except Exception:
        return ""
ram_bytes = int(cmd("sysctl", "-n", "hw.memsize") or "0")
# A copy of the tree without .git (a run on another Mac) names its commit in the environment.
env = os.environ
meta = {
    "timestamp": ts,
    "cold_epoch": ep,
    "git_branch": env.get("PICA_PERF_GIT_BRANCH") or cmd("git", "rev-parse", "--abbrev-ref", "HEAD"),
    "git_sha": env.get("PICA_PERF_GIT_SHA") or cmd("git", "rev-parse", "--short=12", "HEAD"),
    "git_dirty": env["PICA_PERF_GIT_DIRTY"] == "1" if "PICA_PERF_GIT_DIRTY" in env else bool(cmd("git", "status", "--porcelain")),
    "cpu": cmd("sysctl", "-n", "machdep.cpu.brand_string"),
    "ram_gb": round(ram_bytes / (1024**3), 1) if ram_bytes else 0,
    "macos": cmd("sw_vers", "-productVersion"),
    "macos_build": cmd("sw_vers", "-buildVersion"),
}
with open(out_path, "w") as f:
    json.dump(meta, f, indent=2)
PYEOF

suite_enabled() {
  local name="$1"
  [[ "$SUITES" == "all" ]] && return 0
  [[ ",$SUITES," == *",$name,"* ]] && return 0
  return 1
}

echo "=== Pica Performance Benchmark ($TS, cold_epoch=$EPOCH) ==="
echo "Output dir: $RUN_DIR"

# ---------------------------------------------------------------------------
# M1: Real Built App Launch Latency
# ---------------------------------------------------------------------------
if suite_enabled "launch"; then
  echo ""
  echo ">>> [M1] Real App Launch Benchmark ..."
  cd "$ROOT"
  APP_BUNDLE="$(ls -dt "$ROOT"/dist/Pica-*-macos_arm64/Pica.app "$ROOT"/dist/Pica.app 2>/dev/null | head -n 1 || true)"
  if [[ "$SKIP_BUILD" -eq 0 || -z "$APP_BUNDLE" || ! -x "$APP_BUNDLE/Contents/MacOS/Pica" ]]; then
    echo "Building Pica.app (macos_arm64) ..."
    go tool nsgo build -target macos_arm64
    APP_BUNDLE="$(ls -dt "$ROOT"/dist/Pica-*-macos_arm64/Pica.app "$ROOT"/dist/Pica.app 2>/dev/null | head -n 1 || true)"
  fi
  APP_BIN="$APP_BUNDLE/Contents/MacOS/Pica"
  if [[ ! -x "$APP_BIN" ]]; then
    echo "error: built Pica binary not found under $ROOT/dist" >&2
    exit 1
  fi

  python3 - "$APP_BUNDLE" "$APP_BIN" "$MANIFEST" "$EPOCH" "$RUN_DIR" "$LAUNCH_ITERS" <<'PYEOF'
import json, math, os, shutil, subprocess, sys, tempfile, time

app_bundle, app_bin, manifest_path, ep_idx, run_dir, iters = (
    sys.argv[1], sys.argv[2], sys.argv[3], int(sys.argv[4]), sys.argv[5], int(sys.argv[6])
)
manifest = json.load(open(manifest_path))
epochs = manifest.get("cold_epochs") or []
ep = epochs[ep_idx % len(epochs)] if epochs else {}
canon = manifest.get("canonical", {})
nas_folders = manifest.get("nas_folders", {})

def summarize(vals):
    if not vals:
        return {"count": 0}
    s = sorted(vals)
    n = len(s)
    mean = sum(s) / n
    def pct(q):
        i = max(0, min(n - 1, math.ceil(n * q) - 1))
        return s[i]
    return {
        "count": n,
        "min": round(s[0], 2),
        "p50": round(pct(0.50), 2),
        "mean": round(mean, 2),
        "p95": round(pct(0.95), 2),
        "max": round(s[-1], 2),
    }

def run_once(target_path, quit_after, thumb_dir, render_dir, use_open=False, extra_env=None, timeout_s=25):
    with tempfile.NamedTemporaryFile(prefix="pica-launch-", suffix=".jsonl", delete=False) as tf:
        log_path = tf.name
    os.unlink(log_path)
    env = os.environ.copy()
    env["PICA_PERF_LAUNCH_OUT"] = log_path
    env["PICA_PERF_QUIT_AFTER"] = quit_after
    env["PICA_THUMB_CACHE_DIR"] = thumb_dir
    env["PICA_RENDER_CACHE_DIR"] = render_dir
    if extra_env:
        env.update(extra_env)

    t0 = time.monotonic()
    try:
        if use_open:
            cmd = [
                "open", "-W", "-n", "-a", app_bundle,
                "--env", f"PICA_PERF_LAUNCH_OUT={log_path}",
                "--env", f"PICA_PERF_QUIT_AFTER={quit_after}",
                "--env", f"PICA_THUMB_CACHE_DIR={thumb_dir}",
                "--env", f"PICA_RENDER_CACHE_DIR={render_dir}",
                "--args", target_path,
            ]
            subprocess.run(cmd, timeout=timeout_s, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        else:
            subprocess.run([app_bin, target_path], env=env, timeout=timeout_s, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    except subprocess.TimeoutExpired:
        pass
    wall_ms = (time.monotonic() - t0) * 1000.0

    events = {}
    milestones = {}
    if os.path.exists(log_path):
        with open(log_path, "r") as f:
            for line in f:
                line = line.strip()
                if not line:
                    continue
                rec = json.loads(line)
                ev = rec.get("event")
                if ev and ev not in events:
                    events[ev] = float(rec.get("ms", 0))
                if rec.get("milestones"):
                    milestones = rec["milestones"]
        os.unlink(log_path)
    return events, milestones, wall_ms

scenarios = {}

def hold_in_system_cache(path):
    # Reads a file with ordinary reads and returns it still open: macOS keeps a
    # file on a network volume in its cache while a descriptor on it is open.
    f = open(path, "rb", buffering=0)
    while f.read(1 << 20):
        pass
    return f

def bench_scenario(name, cache_tier, targets, quit_after, shared_render_dir=None, use_open=False):
    fp_vals, fr_vals, wall_vals = [], [], []
    mile_buckets = {}

    def launch(target):
        tdir = tempfile.mkdtemp(prefix="pica-lthumb-")
        rdir = shared_render_dir or tempfile.mkdtemp(prefix="pica-lrender-")
        try:
            return run_once(target, quit_after, tdir, rdir, use_open=use_open)
        finally:
            shutil.rmtree(tdir, ignore_errors=True)
            if not shared_render_dir:
                shutil.rmtree(rdir, ignore_errors=True)

    # The warm tiers start with what they launch on in the system cache: a file
    # is read and held open for the scenario, and a folder is launched on once,
    # unmeasured, which reads what the measured launches read.
    held = []
    if cache_tier != "nas-cold":
        for target in dict.fromkeys(targets):
            if target and os.path.isfile(target):
                held.append(hold_in_system_cache(target))
            elif target and os.path.isdir(target):
                launch(target)
                time.sleep(0.25)

    for target in targets:
        if not target or not os.path.exists(target):
            continue
        events, miles, wall_ms = launch(target)
        if "first_photo" in events:
            fp_vals.append(events["first_photo"])
        if "first_raw" in events:
            fr_vals.append(events["first_raw"])
        wall_vals.append(wall_ms)
        for k, v in miles.items():
            mile_buckets.setdefault(k, []).append(float(v))
        time.sleep(0.25)
    for f in held:
        f.close()

    miles_p50 = {k: summarize(vs)["p50"] for k, vs in mile_buckets.items() if vs}
    scenarios[name] = {
        "cache_tier": cache_tier,
        "first_photo_ms": summarize(fp_vals),
        "first_raw_ms": summarize(fr_vals),
        "wall_ms": summarize(wall_vals),
        "milestones_p50": miles_p50,
    }
    print(
        f"  [M1 {name} ({cache_tier})] first_photo p50={scenarios[name]['first_photo_ms'].get('p50','-')}ms "
        f"first_raw p50={scenarios[name]['first_raw_ms'].get('p50','-')}ms wall p50={scenarios[name]['wall_ms'].get('p50','-')}ms"
    )

# 1. Cold NAS JPEG (disjoint files)
cold_jpegs = (ep.get("launch_jpeg") or [])[:iters]
bench_scenario("jpeg_nas_cold", "nas-cold", cold_jpegs, "photo")

# 2. Canonical JPEG (cache-cold)
canon_jpg = canon.get("launch_jpeg", "")
bench_scenario("jpeg_cache_cold", "cache-cold", [canon_jpg] * iters, "photo")

# 3. LaunchServices open -a on canonical JPEG
bench_scenario("jpeg_open_a", "cache-cold", [canon_jpg] * iters, "photo", use_open=True)

# 4. Cold NAS RAW ARW (disjoint files, wait for developed RAW)
cold_arws = (ep.get("launch_arw") or [])[:iters]
bench_scenario("raw_arw_nas_cold", "nas-cold", cold_arws, "raw")

# 5. Warm-master NAS RAW ARW (pre-warm isolated render cache once, then measure fresh launches)
canon_arw = canon.get("launch_arw", "")
if canon_arw and os.path.exists(canon_arw):
    warm_rdir = tempfile.mkdtemp(prefix="pica-warm-launch-render-")
    warm_tdir = tempfile.mkdtemp(prefix="pica-warm-launch-thumb-")
    try:
        # Warm master once (with quit delay so async master JPEG save completes)
        run_once(canon_arw, "raw", warm_tdir, warm_rdir, extra_env={"PICA_PERF_QUIT_DELAY_MS": "300"}, timeout_s=30)
        time.sleep(0.3)
        bench_scenario("raw_arw_disk_warm", "disk-warm", [canon_arw] * iters, "raw", shared_render_dir=warm_rdir)
    finally:
        shutil.rmtree(warm_rdir, ignore_errors=True)
        shutil.rmtree(warm_tdir, ignore_errors=True)

# 6. Large real NAS folder launch
paired_nas = (nas_folders.get("paired_medium") or {}).get("path", "")
if paired_nas and os.path.isdir(paired_nas):
    bench_scenario("nas_folder_346", "cache-cold", [paired_nas] * iters, "photo")

out_path = os.path.join(run_dir, "launch.json")
with open(out_path, "w") as f:
    json.dump({"suite": "M1_launch", "scenarios": scenarios}, f, indent=2)
PYEOF
fi

run_nsgo_suite() {
  local label="$1"
  local test_regex="$2"
  local fps_flag="$3"
  shift 3
  echo ""
  echo ">>> [$label] Running $test_regex ..."
  cd "$ROOT"
  local log_file="$RUN_DIR/fps_${label}.log"
  local extra_flags=()
  if [[ "$fps_flag" == "fps" ]]; then
    extra_flags+=(-fps)
  fi
  local env_args=(
    -env "PICA_PERF_MANIFEST=$MANIFEST"
    -env "PICA_PERF_EPOCH=$EPOCH"
    -env "PICA_PERF_OUT_DIR=$RUN_DIR"
    -env "PICA_PERF_THUMB_DIR=$WARM_THUMB_DIR"
    -env "PICA_PERF_RENDER_DIR=$WARM_RENDER_DIR"
  )
  for kv in "$@"; do
    env_args+=(-env "$kv")
  done
  go tool nsgo test -target macos ${extra_flags[@]+"${extra_flags[@]}"} -activate -timeout 10m "${env_args[@]}" -run "^${test_regex}$" . 2>&1 | tee "$log_file"
}

# ---------------------------------------------------------------------------
# M2: Grid & Filmstrip Thumbnails
# ---------------------------------------------------------------------------
if suite_enabled "thumbs"; then
  run_nsgo_suite "thumbs_cold" "TestPerfBenchThumbsColdOnMac" "fps"
  run_nsgo_suite "thumbs_cache_cold" "TestPerfBenchThumbsWarmOnMac" "fps" "PICA_PERF_CACHE_MODE=cache-cold"
  run_nsgo_suite "thumbs_disk_warm" "TestPerfBenchThumbsWarmOnMac" "fps" "PICA_PERF_CACHE_MODE=disk-warm"
fi

# ---------------------------------------------------------------------------
# M3 & M4: Single Photo Load (Viewable & Full Render)
# ---------------------------------------------------------------------------
if suite_enabled "photo"; then
  run_nsgo_suite "photo_cold" "TestPerfBenchPhotoLoadColdOnMac" "nofps"
  run_nsgo_suite "photo_cache_cold" "TestPerfBenchPhotoLoadWarmOnMac" "nofps" "PICA_PERF_CACHE_MODE=cache-cold"
  run_nsgo_suite "photo_disk_warm" "TestPerfBenchPhotoLoadWarmOnMac" "nofps" "PICA_PERF_CACHE_MODE=disk-warm"
fi

# ---------------------------------------------------------------------------
# M5 & M6: Button Click & Key Press Visual Feedback Latency
# ---------------------------------------------------------------------------
if suite_enabled "input"; then
  run_nsgo_suite "input" "TestPerfBenchInputLatencyOnMac" "fps"
fi

# ---------------------------------------------------------------------------
# M7 & M8: Window Resize & Animation Smoothness
# ---------------------------------------------------------------------------
if suite_enabled "smoothness"; then
  run_nsgo_suite "smoothness" "TestPerfBenchSmoothnessOnMac" "fps"
fi

# ---------------------------------------------------------------------------
# M8+M2: 200-File Rapid Scroll (Grid & Filmstrip, cache-cold & disk-warm)
# ---------------------------------------------------------------------------
if suite_enabled "fastscroll"; then
  run_nsgo_suite "fastscroll_cache_cold" "TestPerfBenchFastScroll200OnMac" "fps" "PICA_PERF_CACHE_MODE=cache-cold"
  run_nsgo_suite "fastscroll_disk_warm" "TestPerfBenchFastScroll200OnMac" "fps" "PICA_PERF_CACHE_MODE=disk-warm"
fi

# ---------------------------------------------------------------------------
# M9–M12: Guardrails (Rapid Browse, NAS Folders, Inspector, Memory & Idle CPU)
# ---------------------------------------------------------------------------
if suite_enabled "guardrails"; then
  run_nsgo_suite "guardrails" "TestPerfBenchGuardrailsOnMac" "nofps"
fi

# ---------------------------------------------------------------------------
# Stress: large NAS folders never read, holding and tapping arrow keys, folder hops,
# view switches, opening a photo while thumbnails load, a fling to a folder's end
# ---------------------------------------------------------------------------
if suite_enabled "stress"; then
  run_nsgo_suite "stress" "TestPerfBenchStressOnMac" "fps"
fi

# ---------------------------------------------------------------------------
# Aggregate into report.json + summary.md
# ---------------------------------------------------------------------------
echo ""
echo ">>> Aggregating results ..."
python3 "$ROOT/scripts/perf-compare.py" --aggregate "$RUN_DIR"

if [[ -n "$SAVE_BASELINE" ]]; then
  cp "$RUN_DIR/report.json" "$PERF_HOME/baselines/${SAVE_BASELINE}.json"
  cp "$RUN_DIR/summary.md" "$PERF_HOME/baselines/${SAVE_BASELINE}.md"
  echo "Saved baseline: $PERF_HOME/baselines/${SAVE_BASELINE}.json"
fi

if [[ -n "$COMPARE_TO" ]]; then
  echo ""
  echo ">>> Comparing against $COMPARE_TO ..."
  cmp_args=()
  if [[ "$FAIL_ON_REGRESSION" -eq 1 ]]; then
    cmp_args+=(--fail-on-regression)
  fi
  python3 "$ROOT/scripts/perf-compare.py" ${cmp_args[@]+"${cmp_args[@]}"} "$COMPARE_TO" "$RUN_DIR/report.json"
fi
