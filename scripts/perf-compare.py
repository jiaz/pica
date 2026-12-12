#!/usr/bin/env python3
"""Aggregate Pica benchmark run outputs into report.json + summary.md, and compare two runs."""

import argparse
import glob
import json
import math
import os
import re
import sys

FPS_LINE_RE = re.compile(
    r"fps\s+(?P<fps>[0-9.]+)\s+\(max\s+(?P<max_fps>[0-9.]+)\)\s+"
    r"frame\s+(?P<frame_mean>[0-9.]+)ms\s+p95\s+(?P<frame_p95>[0-9.]+)ms\s+max\s+(?P<frame_max>[0-9.]+)ms\s+"
    r"dropped\s+(?P<dropped>[0-9.]+)%\s+"
    r"commits\s+(?P<commits>[0-9.]+)/s\s+"
    r"app\s+(?P<app>[0-9.]+)ms\s+core\s+(?P<core>[0-9.]+)ms\s+"
    r"items\s+(?P<items>[0-9.]+)\s+"
    r"latency\s+(?P<latency>[0-9.]+)ms\s+"
    r"engine\s+(?P<engine>[0-9.]+)%\s+"
    r"passes\s+(?P<passes>[0-9.]+)/s"
    r"(?:.*?cpu\s+(?P<cpu>[0-9.]+)%)?"
    r"(?:.*?gpu\s+(?P<gpu>[0-9.]+)%)?"
    r"(?:.*?memory\s+(?P<mem>[0-9.]+)MB)?"
)
MARK_RE = re.compile(r"(?:nsgo:\s+)?perf mark\s+(\S+)")


def parse_fps_logs(run_dir):
    """Parse nsgo test -fps logs grouped by app.Mark(...) sections."""
    sections = {}
    for path in sorted(glob.glob(os.path.join(run_dir, "fps_*.log"))):
        cur = None
        with open(path, "r", encoding="utf-8", errors="replace") as f:
            for line in f:
                m_mark = MARK_RE.search(line)
                if m_mark:
                    name = m_mark.group(1)
                    cur = None if name == "-" else name
                    continue
                if cur is None:
                    continue
                m_fps = FPS_LINE_RE.search(line)
                if not m_fps:
                    continue
                d = {}
                for k, v in m_fps.groupdict().items():
                    if v is not None:
                        d[k] = float(v)
                sections.setdefault(cur, []).append(d)

    summary = {}
    for name, samples in sections.items():
        if not samples:
            continue
        def avg(key):
            vals = [s[key] for s in samples if key in s]
            return round(sum(vals) / len(vals), 2) if vals else None
        def mx(key):
            vals = [s[key] for s in samples if key in s]
            return round(max(vals), 2) if vals else None
        summary[name] = {
            "samples": len(samples),
            "fps_mean": avg("fps"),
            "max_fps_mean": avg("max_fps"),
            "main_frame_mean_ms": avg("frame_mean"),
            "main_frame_p95_ms": avg("frame_p95"),
            "main_frame_max_ms": mx("frame_max"),
            "dropped_pct_mean": avg("dropped"),
            "commits_per_s": avg("commits"),
            "app_ms": avg("app"),
            "core_ms": avg("core"),
            "items_mean": avg("items"),
            "hop_latency_ms": avg("latency"),
            "engine_busy_pct": avg("engine"),
            "cpu_pct": avg("cpu"),
            "gpu_pct": avg("gpu"),
            "memory_mb_max": mx("mem"),
        }
    return summary


def load_json_if_exists(path):
    if not os.path.exists(path):
        return None
    with open(path, "r", encoding="utf-8") as f:
        return json.load(f)


def flatten_metrics(report):
    """Extract a flat {metric_id: {value, unit, direction}} dict for automated comparison.

    direction: 'lower' (lower is better, e.g. ms, %, MB) or 'higher' (higher is better, e.g. fps).
    """
    flat = {}

    def put(key, val, unit="ms", direction="lower"):
        if val is None or (isinstance(val, float) and (math.isnan(val) or math.isinf(val))):
            return
        flat[key] = {"value": round(float(val), 2), "unit": unit, "direction": direction}

    # M1 Launch
    launch = report.get("suites", {}).get("launch") or {}
    for sc, data in launch.get("scenarios", {}).items():
        if "first_photo_ms" in data and data["first_photo_ms"].get("count", 0) > 0:
            put(f"M1.launch.{sc}.first_photo_p50_ms", data["first_photo_ms"]["p50"])
            put(f"M1.launch.{sc}.first_photo_max_ms", data["first_photo_ms"]["max"])
        if "first_raw_ms" in data and data["first_raw_ms"].get("count", 0) > 0:
            put(f"M1.launch.{sc}.first_raw_p50_ms", data["first_raw_ms"]["p50"])
        if "wall_ms" in data and data["wall_ms"].get("count", 0) > 0:
            put(f"M1.launch.{sc}.wall_p50_ms", data["wall_ms"]["p50"])

    # M2 Thumbs
    for key in ("thumbs_cold", "thumbs_cache-cold", "thumbs_disk-warm"):
        blob = report.get("suites", {}).get(key) or {}
        for r in blob.get("results", []):
            prefix = f"M2.thumb.{r['cache_tier']}.{r['surface']}.{r['format']}"
            if r.get("enter_to_preview_ms", {}).get("count", 0) > 0:
                put(f"{prefix}.preview_p50_ms", r["enter_to_preview_ms"]["p50"])
                put(f"{prefix}.preview_p95_ms", r["enter_to_preview_ms"]["p95"])
            if r.get("enter_to_final_ms", {}).get("count", 0) > 0:
                put(f"{prefix}.final_p50_ms", r["enter_to_final_ms"]["p50"])
                put(f"{prefix}.final_p95_ms", r["enter_to_final_ms"]["p95"])
            if "viewport_preview_fill_p95_ms" in r:
                put(f"{prefix}.preview_fill_p95_ms", r["viewport_preview_fill_p95_ms"])
                put(f"{prefix}.preview_fill_100_ms", r["viewport_preview_fill_all_ms"])
                put(f"{prefix}.final_fill_p95_ms", r["viewport_final_fill_p95_ms"])
                put(f"{prefix}.final_fill_100_ms", r["viewport_final_fill_all_ms"])
            elif r.get("viewport_fill_p95_ms", 0) > 0:
                put(f"{prefix}.preview_fill_p95_ms", r["viewport_fill_p95_ms"])

    # M3 & M4 Photo Load
    for key in ("photo_cold", "photo_cache-cold", "photo_disk-warm"):
        blob = report.get("suites", {}).get(key) or {}
        for r in blob.get("results", []):
            prefix = f"M3_M4.photo.{r['cache_tier']}.{r['scenario']}.{r['format']}"
            if r.get("viewable_ms", {}).get("count", 0) > 0:
                put(f"{prefix}.viewable_p50_ms", r["viewable_ms"]["p50"])
            if r.get("full_ms", {}).get("count", 0) > 0:
                put(f"{prefix}.full_p50_ms", r["full_ms"]["p50"])
                put(f"{prefix}.full_max_ms", r["full_ms"]["max"])

    # M5 & M6 Input Latency
    inp = report.get("suites", {}).get("input_latency") or {}
    if inp.get("button_p50_agg", {}).get("count", 0) > 0:
        put("M5.button.all_p50_ms", inp["button_p50_agg"]["p50"])
        put("M5.button.all_p95_ms", inp["button_p50_agg"]["p95"])
    for b in inp.get("buttons", []):
        if b.get("visual_feedback_ms", {}).get("count", 0) > 0:
            put(f"M5.button.{b['name']}.p50_ms", b["visual_feedback_ms"]["p50"])
            put(f"M5.button.{b['name']}.p95_ms", b["visual_feedback_ms"]["p95"])
    if inp.get("key_p50_agg", {}).get("count", 0) > 0:
        put("M6.key.all_p50_ms", inp["key_p50_agg"]["p50"])
        put("M6.key.all_p95_ms", inp["key_p50_agg"]["p95"])
    for k in inp.get("keys", []):
        if k.get("visual_feedback_ms", {}).get("count", 0) > 0:
            put(f"M6.key.{k['name']}.p50_ms", k["visual_feedback_ms"]["p50"])
            put(f"M6.key.{k['name']}.p95_ms", k["visual_feedback_ms"]["p95"])

    # M7 & M8 Smoothness
    sm = report.get("suites", {}).get("smoothness") or {}
    for name, r in sm.get("results", {}).items():
        tag = "M7" if name.startswith("resize_") else "M8"
        prefix = f"{tag}.{name}"
        put(f"{prefix}.fps", r.get("effective_fps"), unit="fps", direction="higher")
        put(f"{prefix}.interval_p95_ms", r.get("frame_interval_p95_ms"))
        put(f"{prefix}.interval_max_ms", r.get("frame_interval_max_ms"))
        put(f"{prefix}.dropped_pct", r.get("dropped_frame_pct"), unit="%")
        put(f"{prefix}.hitch_ms_per_s", r.get("hitch_ms_per_sec"), unit="ms/s")

    # M8+M2 200-File Rapid Scroll (Grid & Filmstrip)
    for key in ("fastscroll_cache-cold", "fastscroll_disk-warm"):
        blob = report.get("suites", {}).get(key) or {}
        for r in blob.get("results", []):
            fr = r.get("frame") or {}
            prefix = f"M8.fastscroll.{r['cache_tier']}.{r['surface']}"
            put(f"{prefix}.fps", fr.get("effective_fps"), unit="fps", direction="higher")
            put(f"{prefix}.interval_p95_ms", fr.get("frame_interval_p95_ms"))
            put(f"{prefix}.interval_max_ms", fr.get("frame_interval_max_ms"))
            put(f"{prefix}.dropped_pct", fr.get("dropped_frame_pct"), unit="%")
            put(f"{prefix}.hitch_ms_per_s", fr.get("hitch_ms_per_sec"), unit="ms/s")
            put(f"{prefix}.landing_fill_p95_ms", r.get("landing_fill_p95_ms"))
            put(f"{prefix}.landing_fill_all_ms", r.get("landing_fill_all_ms"))
            put(f"{prefix}.mem_peak_mb", r.get("mem_peak_mb"), unit="MB")
            for field, tag in (
                ("first_pass_enter_to_preview_ms", "1st_preview"),
                ("first_pass_enter_to_final_ms", "1st_final"),
                ("thumb_enter_to_preview_ms", "all_preview"),
                ("thumb_enter_to_final_ms", "all_final"),
            ):
                st = r.get(field) or {}
                if st.get("count", 0) > 0:
                    put(f"{prefix}.thumb_{tag}_p50_ms", st.get("p50"))
                    put(f"{prefix}.thumb_{tag}_p95_ms", st.get("p95"))
                    put(f"{prefix}.thumb_{tag}_p99_ms", st.get("p99"))
                    put(f"{prefix}.thumb_{tag}_max_ms", st.get("max"))

    # M9–M12 Guardrails
    gr = report.get("suites", {}).get("guardrails") or {}
    br = gr.get("browse") or {}
    if br.get("jpeg_dwell_step_ms", {}).get("count", 0) > 0:
        put("M9.browse.jpeg_dwell_p50_ms", br["jpeg_dwell_step_ms"]["p50"])
    if br.get("jpeg_rapid_tap_ms", {}).get("count", 0) > 0:
        put("M9.browse.jpeg_rapid_p50_ms", br["jpeg_rapid_tap_ms"]["p50"])
    put("M9.browse.jpeg_scrub_recovery_ms", br.get("jpeg_scrub_recovery_ms"))
    put("M9.browse.blank_frame_pct", br.get("blank_frame_pct"), unit="%")

    for k, v in (gr.get("folders") or {}).items():
        if k.endswith("_ms"):
            put(f"M10.folder.{k}", v)

    for k, v in (gr.get("inspector") or {}).items():
        put(f"M11.inspector.{k}", v)

    res = gr.get("resources") or {}
    put("M12.resource.idle_cpu_pct", res.get("idle_cpu_pct"), unit="%")
    put("M12.resource.mem_idle_mb", res.get("mem_idle_mb"), unit="MB")
    put("M12.resource.mem_browse_jpeg_peak_mb", res.get("mem_browse_jpeg_peak"), unit="MB")
    put("M12.resource.mem_browse_jpeg_end_mb", res.get("mem_browse_jpeg_end"), unit="MB")
    put("M12.resource.mem_raw_peak_mb", res.get("mem_raw_peak_mb"), unit="MB")
    put("M12.resource.mem_raw_settled_mb", res.get("mem_raw_settled_mb"), unit="MB")
    put("M12.resource.mem_grid_peak_mb", res.get("mem_grid_peak_mb"), unit="MB")
    put("M12.resource.mem_grid_settled_mb", res.get("mem_grid_settled_mb"), unit="MB")

    # Stress: large cold folders and a hurried user
    stress = (report.get("suites", {}).get("stress") or {}).get("results") or {}

    def put_frame(prefix, fr):
        fr = fr or {}
        put(f"{prefix}.fps", fr.get("effective_fps"), unit="fps", direction="higher")
        put(f"{prefix}.dropped_pct", fr.get("dropped_frame_pct"), unit="%")
        put(f"{prefix}.interval_max_ms", fr.get("frame_interval_max_ms"))
        put(f"{prefix}.hitch_ms_per_s", fr.get("hitch_ms_per_sec"), unit="ms/s")

    for r in stress.get("large_open") or []:
        prefix = f"S.large_open.{r['folder']}"
        put(f"{prefix}.listed_ms", r.get("listed_ms"))
        put(f"{prefix}.preview_fill_100_ms", r.get("preview_fill_100_ms"))
        put(f"{prefix}.final_fill_100_ms", r.get("final_fill_100_ms"))
    fl = stress.get("fling")
    if fl:
        prefix = f"S.fling.{fl['folder']}"
        put_frame(prefix, fl.get("frame"))
        put(f"{prefix}.landing_preview_fill_100_ms", fl.get("landing_preview_fill_100_ms"))
        put(f"{prefix}.landing_final_fill_100_ms", fl.get("landing_final_fill_100_ms"))
    for kind in ("hold_scrub", "tap"):
        for r in stress.get(kind) or []:
            prefix = f"S.{kind}.{r['folder']}"
            put(f"{prefix}.in_time_pct", r.get("in_time_pct"), unit="%", direction="higher")
            put(f"{prefix}.stage_blank_pct", r.get("stage_blank_pct"), unit="%")
            put(f"{prefix}.stage_stale_pct", r.get("stage_stale_pct"), unit="%")
            st = r.get("step_to_picture_ms") or {}
            if st.get("count", 0) > 0:
                put(f"{prefix}.step_to_picture_p95_ms", st.get("p95"))
            put(f"{prefix}.landing_viewable_ms", r.get("landing_viewable_ms"))
            put(f"{prefix}.landing_full_ms", r.get("landing_full_ms"))
            put(f"{prefix}.full_loads_behind", r.get("full_loads_behind"), unit="loads")
            put_frame(prefix, r.get("frame"))
    for r in stress.get("folder_hop") or []:
        prefix = f"S.folder_hop.{r['mode']}"
        for k in ("listed_ms", "viewable_ms", "full_ms", "preview_fill_100_ms", "final_fill_100_ms"):
            if k in r:
                put(f"{prefix}.{k}", r.get(k))
        put(f"{prefix}.stale_thumb_loads", r.get("stale_thumb_loads"), unit="loads")
        put(f"{prefix}.stale_photo_loads", r.get("stale_photo_loads"), unit="loads")
    vt = stress.get("view_toggle")
    if vt:
        put_frame("S.view_toggle", vt.get("frame"))
        put("S.view_toggle.viewable_ms", vt.get("viewable_ms"))
        put("S.view_toggle.full_ms", vt.get("full_ms"))
    for r in stress.get("priority") or []:
        prefix = f"S.priority.{r['case']}.{r['folder']}"
        put(f"{prefix}.viewable_ms", r.get("viewable_ms"))
        put(f"{prefix}.full_ms", r.get("full_ms"))

    return flat


def render_summary_md(report):
    meta = report.get("meta", {})
    lines = [
        "# Pica Performance Benchmark Summary",
        "",
        f"- **Timestamp**: `{meta.get('timestamp', '')}`",
        f"- **Git**: `{meta.get('git_branch', '')}` @ `{meta.get('git_sha', '')}` (dirty={meta.get('git_dirty', False)})",
        f"- **Host**: `{meta.get('cpu', '')}`, `{meta.get('ram_gb', '')} GB RAM`, macOS `{meta.get('macos', '')}`",
        f"- **Cold Epoch**: `{meta.get('cold_epoch', '')}`",
        "",
    ]

    suites = report.get("suites", {})
    fps_mon = report.get("nsgo_fps_monitor", {})

    # M1
    if "launch" in suites and suites["launch"]:
        lines += ["## M1. App Launch Latency", "", "| Scenario | Cache Tier | First Viewable p50 | First Full RAW p50 | Wall p50 | Milestones (p50) |", "| --- | --- | ---: | ---: | ---: | --- |"]
        for sc, d in suites["launch"].get("scenarios", {}).items():
            fp = d.get("first_photo_ms", {})
            fr = d.get("first_raw_ms", {})
            wl = d.get("wall_ms", {})
            fp_s = f"{fp['p50']:.0f} ms (max {fp['max']:.0f})" if fp.get("count") else "-"
            fr_s = f"{fr['p50']:.0f} ms (max {fr['max']:.0f})" if fr.get("count") else "-"
            wl_s = f"{wl['p50']:.0f} ms" if wl.get("count") else "-"
            ms_str = ", ".join(f"{k}:{v:.0f}" for k, v in (d.get("milestones_p50") or {}).items())
            lines.append(f"| `{sc}` | `{d.get('cache_tier','')}` | {fp_s} | {fr_s} | {wl_s} | {ms_str} |")
        lines.append("")

    # M2
    thumb_rows = []
    for k in ("thumbs_cold", "thumbs_cache-cold", "thumbs_disk-warm"):
        if k in suites and suites[k]:
            thumb_rows.extend(suites[k].get("results", []))
    if thumb_rows:
        lines += [
            "## M2. Grid & Filmstrip Thumbnail Viewport-to-Render",
            "",
            "| Tier | Surface | Format | Visible Cells | Preview p50 / p95 | Final 512px p50 / p95 | Preview Fill 95% / 100% | Final Fill 95% / 100% |",
            "| --- | --- | --- | ---: | ---: | ---: | ---: | ---: |",
        ]
        for r in thumb_rows:
            p = r.get("enter_to_preview_ms", {})
            f = r.get("enter_to_final_ms", {})
            p_s = f"{p['p50']:.1f} / {p['p95']:.1f} ms" if p.get("count") else "-"
            f_s = f"{f['p50']:.1f} / {f['p95']:.1f} ms" if f.get("count") else "-"
            if "viewport_preview_fill_p95_ms" in r:
                pf_s = f"{r.get('viewport_preview_fill_p95_ms',0):.1f} / {r.get('viewport_preview_fill_all_ms',0):.1f} ms"
                ff_s = f"{r.get('viewport_final_fill_p95_ms',0):.1f} / {r.get('viewport_final_fill_all_ms',0):.1f} ms"
            else:
                pf_s = f"{r.get('viewport_fill_p95_ms',0):.1f} / {r.get('viewport_fill_all_ms',0):.1f} ms"
                ff_s = "-"
            lines.append(f"| `{r['cache_tier']}` | `{r['surface']}` | `{r['format']}` | {r['final_loaded']}/{r['entered']} | {p_s} | {f_s} | {pf_s} | {ff_s} |")
        lines.append("")

    # M3 & M4
    photo_rows = []
    for k in ("photo_cold", "photo_cache-cold", "photo_disk-warm"):
        if k in suites and suites[k]:
            photo_rows.extend(suites[k].get("results", []))
    if photo_rows:
        lines += ["## M3 & M4. Single Photo Viewable & Full Render", "", "| Tier | Scenario | Format | Viewable p50 (max) | Full Render p50 (max) |", "| --- | --- | --- | ---: | ---: |"]
        for r in photo_rows:
            v = r.get("viewable_ms", {})
            f = r.get("full_ms", {})
            v_s = f"{v['p50']:.1f} ms ({v['max']:.1f})" if v.get("count") else "-"
            f_s = f"{f['p50']:.1f} ms ({f['max']:.1f})" if f.get("count") else "-"
            lines.append(f"| `{r['cache_tier']}` | `{r['scenario']}` | `{r['format']}` | {v_s} | {f_s} |")
        lines.append("")

    # M5 & M6
    inp = suites.get("input_latency")
    if inp:
        lines += ["## M5 & M6. Button Click & Key Press Visual Feedback Latency", "", "| Kind | Control / Key | Engine Commit p50 | Present Vsync p50 | Total Visual p50 | p95 | Max |", "| --- | --- | ---: | ---: | ---: | ---: | ---: |"]
        for item in (inp.get("buttons") or []) + (inp.get("keys") or []):
            e = item["engine_ms"]
            p = item["present_ms"]
            v = item["visual_feedback_ms"]
            if v.get("count", 0) == 0:
                continue
            lines.append(f"| `{item['kind']}` | `{item['name']}` | {e['p50']:.2f} ms | {p['p50']:.2f} ms | **{v['p50']:.2f} ms** | {v['p95']:.2f} ms | {v['max']:.2f} ms |")
        lines.append("")

    # M7 & M8
    sm = suites.get("smoothness")
    if sm:
        lines += ["## M7 & M8. Window Resize & Animation Smoothness", "", "| Scenario | FPS / Hz | Frame p50 / p95 / p99 / Max | Dropped % | Hitch (ms/s) | NSGo Main p95 / Core |", "| --- | ---: | ---: | ---: | ---: | ---: |"]
        for name, r in (sm.get("results") or {}).items():
            mon = fps_mon.get("smoothness_" + name) or {}
            mon_s = "-"
            if mon.get("main_frame_p95_ms") is not None:
                mon_s = f"{mon['main_frame_p95_ms']:.2f} / {mon.get('core_ms', 0):.2f} ms"
            lines.append(
                f"| `{name}` | {r['effective_fps']:.1f} / {r['refresh_hz']:.0f} Hz | "
                f"{r['frame_interval_p50_ms']:.2f} / {r['frame_interval_p95_ms']:.2f} / {r['frame_interval_p99_ms']:.2f} / {r['frame_interval_max_ms']:.1f} ms | "
                f"{r['dropped_frame_pct']:.1f}% | {r['hitch_ms_per_sec']:.1f} ms/s | {mon_s} |"
            )
        lines.append("")

    # M8+M2 Fast Scroll 200 (Grid & Filmstrip)
    fs_rows = []
    for k in ("fastscroll_cache-cold", "fastscroll_disk-warm"):
        if k in suites and suites[k]:
            fs_rows.extend(suites[k].get("results", []))
    if fs_rows:
        lines += [
            "## M8+M2. 200-File Rapid Scroll (Grid & Filmstrip)",
            "",
            "| Tier | Surface | Speed (pt/s) | FPS / Hz | Frame p50 / p95 / Max | Dropped % | Hitch (ms/s) | Rendered During Scroll | Tail Landing p95 / 100% | Peak Mem | NSGo Main p95 / Core |",
            "| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |",
        ]
        for r in fs_rows:
            fr = r.get("frame") or {}
            mark_key = f"fastscroll_{r['cache_tier']}_{r['surface']}"
            mon = fps_mon.get(mark_key) or {}
            mon_s = "-"
            if mon.get("main_frame_p95_ms") is not None:
                mon_s = f"{mon['main_frame_p95_ms']:.2f} / {mon.get('core_ms', 0):.2f} ms"
            lines.append(
                f"| `{r['cache_tier']}` | `{r['surface']}` | {r.get('speed_pt_per_sec', 0):.0f} | "
                f"{fr.get('effective_fps', 0):.1f} / {fr.get('refresh_hz', 0):.0f} Hz | "
                f"{fr.get('frame_interval_p50_ms', 0):.2f} / {fr.get('frame_interval_p95_ms', 0):.2f} / {fr.get('frame_interval_max_ms', 0):.1f} ms | "
                f"{fr.get('dropped_frame_pct', 0):.1f}% | {fr.get('hitch_ms_per_sec', 0):.1f} ms/s | "
                f"{r.get('scrolled_rendered', 0)}/{r.get('scrolled_entered', 0)} | "
                f"{r.get('landing_fill_p95_ms', 0):.1f} / {r.get('landing_fill_all_ms', 0):.1f} ms ({r.get('landing_rendered', 0)}/{r.get('landing_expected', 0)}) | "
                f"{r.get('mem_peak_mb', 0):.0f} MB | {mon_s} |"
            )
        lines += [
            "",
            "### Fast-Scroll Thumbnail Viewport-to-Render Percentiles (Enter → Rendered)",
            "",
            "| Tier | Surface | Pass | Samples | Preview p50 / p95 / p99 / Max | Final 512px p50 / p95 / p99 / Max |",
            "| --- | --- | --- | ---: | ---: | ---: |",
        ]
        def fmt_pcts(st):
            if not st or st.get("count", 0) == 0:
                return "-"
            return f"{st['p50']:.1f} / {st['p95']:.1f} / {st['p99']:.1f} / {st['max']:.1f} ms"
        for r in fs_rows:
            fp_p = r.get("first_pass_enter_to_preview_ms") or {}
            fp_f = r.get("first_pass_enter_to_final_ms") or {}
            al_p = r.get("thumb_enter_to_preview_ms") or {}
            al_f = r.get("thumb_enter_to_final_ms") or {}
            lines.append(
                f"| `{r['cache_tier']}` | `{r['surface']}` | `1st pass (0→200)` | {fp_p.get('count', 0)} | {fmt_pcts(fp_p)} | {fmt_pcts(fp_f)} |"
            )
            lines.append(
                f"| `{r['cache_tier']}` | `{r['surface']}` | `all 3 passes` | {al_p.get('count', 0)} | {fmt_pcts(al_p)} | {fmt_pcts(al_f)} |"
            )
        lines.append("")

    # M9–M12
    gr = suites.get("guardrails")
    if gr:
        lines += ["## M9–M12. Guardrails (Browsing, NAS Folders, Inspector, Resources)", ""]
        br = gr.get("browse") or {}
        lines.append(f"- **M9 Browse (JPEG)**: dwell p50=`{br.get('jpeg_dwell_step_ms',{}).get('p50','-')} ms`, rapid tap p50=`{br.get('jpeg_rapid_tap_ms',{}).get('p50','-')} ms`, scrub recovery=`{br.get('jpeg_scrub_recovery_ms','-')} ms`, blank frames=`{br.get('blank_frame_pct','-')}%`")
        fl = gr.get("folders") or {}
        if fl:
            f_parts = ", ".join(f"{k}=`{v}`" for k, v in sorted(fl.items()))
            lines.append(f"- **M10 NAS Folders**: {f_parts}")
        ins = gr.get("inspector") or {}
        if ins:
            lines.append(f"- **M11 Inspector**: JPEG exif=`{ins.get('exif_jpeg_ms')} ms` hist=`{ins.get('hist_jpeg_ms')} ms` | ARW exif=`{ins.get('exif_arw_ms')} ms` hist=`{ins.get('hist_arw_ms')} ms`")
        rs = gr.get("resources") or {}
        if rs:
            lines.append(f"- **M12 Resources**: idle CPU=`{rs.get('idle_cpu_pct')}%`, idle mem=`{rs.get('mem_idle_mb')} MB`, JPEG browse peak/end=`{rs.get('mem_browse_jpeg_peak')}/{rs.get('mem_browse_jpeg_end')} MB` (Δ `{rs.get('mem_browse_jpeg_diff')} MB`), RAW peak/settled=`{rs.get('mem_raw_peak_mb')}/{rs.get('mem_raw_settled_mb')} MB`, Grid 300 peak/settled=`{rs.get('mem_grid_peak_mb')}/{rs.get('mem_grid_settled_mb')} MB`")
        lines.append("")

    # Stress
    st = (suites.get("stress") or {}).get("results")

    def read_of(r):
        return f" (reading it `{r['read_ms']:.0f} ms`)" if r.get("read_ms") else ""

    if st:
        lines += ["## Stress: large folders never read, a hurried user", ""]
        for r in st.get("large_open") or []:
            lines.append(f"- **Open `{r['folder']}` ({r['files']} files) in the grid**: listed `{r['listed_ms']:.0f} ms`{read_of(r)}, every visible cell showing `{r['preview_fill_100_ms']:.0f} ms`, sharp `{r['final_fill_100_ms']:.0f} ms` ({r['finals']}/{r['cells']})")
        fl = st.get("fling")
        if fl:
            fr = fl.get("frame") or {}
            lines.append(f"- **Fling `{fl['folder']}` to its end**: `{fr.get('effective_fps', 0):.1f} fps`, `{fr.get('dropped_frame_pct', 0):.1f}%` dropped; landing cells showing `{fl['landing_preview_fill_100_ms']:.0f} ms`, sharp `{fl['landing_final_fill_100_ms']:.0f} ms`")
        for kind, title in (("hold_scrub", "Holding →"), ("tap", "Tapping →")):
            for r in st.get(kind) or []:
                lines.append(
                    f"- **{title} through `{r['folder']}` every {r['interval_ms']:.0f} ms ({r['steps']} steps)**: "
                    f"{r['in_time_pct']:.0f}% showed before the next step; stage own `{r['stage_own_pct']:.0f}%` thumbnail `{r['stage_thumbnail_pct']:.0f}%` "
                    f"old photo `{r['stage_stale_pct']:.0f}%` blank `{r['stage_blank_pct']:.0f}%`; landing viewable `{r['landing_viewable_ms']:.0f} ms`, full `{r['landing_full_ms']:.0f} ms`; "
                    f"{r['full_loads_behind']} photos loaded after being passed"
                )
        for r in st.get("folder_hop") or []:
            what = (f"visible cells showing `{r.get('preview_fill_100_ms', 0):.0f} ms`, sharp `{r.get('final_fill_100_ms', 0):.0f} ms`"
                    if r["mode"] == "grid" else f"first photo viewable `{r.get('viewable_ms', 0):.0f} ms`, full `{r.get('full_ms', 0):.0f} ms`")
            lines.append(f"- **{r['hops']} folders, one every {r['interval_ms']:.0f} ms ({r['mode']})**: last listed `{r['listed_ms']:.0f} ms`{read_of(r)}, {what}; {r['stale_thumb_loads']} thumbnails and {r['stale_photo_loads']} photos of folders already left landed after")
        vt = st.get("view_toggle")
        if vt:
            fr = vt.get("frame") or {}
            lines.append(f"- **{vt['toggles']} view switches, one every {vt['interval_ms']:.0f} ms**: `{fr.get('effective_fps', 0):.1f} fps`, longest frame `{fr.get('frame_interval_max_ms', 0):.0f} ms`; the photo after: viewable `{vt['viewable_ms']:.0f} ms`, full `{vt['full_ms']:.0f} ms`")
        for r in st.get("priority") or []:
            lines.append(f"- **{r['case']} `{r['folder']}`**: viewable `{r['viewable_ms']:.0f} ms`, full `{r['full_ms']:.0f} ms`")
        lines.append("")

    return "\n".join(lines) + "\n"


def aggregate_run(run_dir):
    meta = load_json_if_exists(os.path.join(run_dir, "meta.json")) or {}
    suites = {}
    for name in (
        "launch",
        "thumbs_cold",
        "thumbs_cache-cold",
        "thumbs_disk-warm",
        "photo_cold",
        "photo_cache-cold",
        "photo_disk-warm",
        "input_latency",
        "smoothness",
        "fastscroll_cache-cold",
        "fastscroll_disk-warm",
        "guardrails",
        "stress",
    ):
        data = load_json_if_exists(os.path.join(run_dir, f"{name}.json"))
        if data is not None:
            suites[name] = data

    report = {
        "schema_version": 1,
        "meta": meta,
        "suites": suites,
        "nsgo_fps_monitor": parse_fps_logs(run_dir),
    }
    report["flat"] = flatten_metrics(report)

    report_path = os.path.join(run_dir, "report.json")
    with open(report_path, "w", encoding="utf-8") as f:
        json.dump(report, f, indent=2)

    summary_md = render_summary_md(report)
    summary_path = os.path.join(run_dir, "summary.md")
    with open(summary_path, "w", encoding="utf-8") as f:
        f.write(summary_md)

    print(summary_md)
    print(f"Saved report:  {report_path}")
    print(f"Saved summary: {summary_path}")


def compare_reports(base_path, cand_path, pct_threshold=8.0, abs_floor=2.0, json_out=False):
    with open(base_path, "r", encoding="utf-8") as f:
        base = json.load(f)
    with open(cand_path, "r", encoding="utf-8") as f:
        cand = json.load(f)

    bf = base.get("flat") or flatten_metrics(base)
    cf = cand.get("flat") or flatten_metrics(cand)

    rows = []
    regressed = 0
    improved = 0
    for key in sorted(set(bf.keys()) & set(cf.keys())):
        bv = bf[key]["value"]
        cv = cf[key]["value"]
        unit = cf[key]["unit"]
        direction = cf[key]["direction"]
        delta = round(cv - bv, 2)
        pct = round(((cv - bv) / bv) * 100.0, 1) if bv != 0 else 0.0

        status = "SAME"
        significant = abs(delta) >= abs_floor and abs(pct) >= pct_threshold
        if significant:
            better = (delta < 0) if direction == "lower" else (delta > 0)
            if better:
                status = "IMPROVED"
                improved += 1
            else:
                status = "REGRESSED"
                regressed += 1
        rows.append({
            "metric": key,
            "unit": unit,
            "baseline": bv,
            "candidate": cv,
            "delta": delta,
            "delta_pct": pct,
            "status": status,
        })

    if json_out:
        print(json.dumps({
            "baseline": base_path,
            "candidate": cand_path,
            "improved": improved,
            "regressed": regressed,
            "rows": rows,
        }, indent=2))
    else:
        print(f"# Pica Performance Comparison\n")
        print(f"- Baseline:  `{base_path}`")
        print(f"- Candidate: `{cand_path}`")
        print(f"- Summary:   **{improved} improved**, **{regressed} regressed**, {len(rows) - improved - regressed} unchanged (threshold: >= {pct_threshold}% and >= {abs_floor})\n")
        print("| Metric | Baseline | Candidate | Delta | % | Status |")
        print("| --- | ---: | ---: | ---: | ---: | --- |")
        for r in rows:
            mark = ""
            if r["status"] == "IMPROVED":
                mark = "IMPROVED"
            elif r["status"] == "REGRESSED":
                mark = "**REGRESSED**"
            else:
                mark = "same"
            print(f"| `{r['metric']}` | {r['baseline']} {r['unit']} | {r['candidate']} {r['unit']} | {r['delta']:+.2f} | {r['delta_pct']:+.1f}% | {mark} |")

    return regressed


def main():
    ap = argparse.ArgumentParser(description="Aggregate or compare Pica performance benchmark runs.")
    ap.add_argument("--aggregate", metavar="RUN_DIR", help="Aggregate JSON & -fps logs in RUN_DIR into report.json + summary.md")
    ap.add_argument("--threshold-pct", type=float, default=8.0, help="Percent delta threshold for improved/regressed (default: 8.0)")
    ap.add_argument("--abs-floor", type=float, default=2.0, help="Absolute delta noise floor (default: 2.0)")
    ap.add_argument("--json", action="store_true", help="Emit comparison as JSON")
    ap.add_argument("--fail-on-regression", action="store_true", help="Exit 2 if any metric regressed")
    ap.add_argument("files", nargs="*", help="<baseline.json> <candidate.json>")
    args = ap.parse_args()

    if args.aggregate:
        aggregate_run(args.aggregate)
        return
    if len(args.files) != 2:
        ap.error("provide either --aggregate RUN_DIR or <baseline.json> <candidate.json>")
    regressed = compare_reports(args.files[0], args.files[1], args.threshold_pct, args.abs_floor, args.json)
    if args.fail_on_regression and regressed > 0:
        sys.exit(2)


if __name__ == "__main__":
    main()
