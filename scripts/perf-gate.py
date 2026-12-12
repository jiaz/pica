#!/usr/bin/env python3
"""Score Pica benchmark runs against release targets and a previous release.

Takes one or more report.json files from scripts/perf-bench.sh (the median of each
metric across them), checks every metric a target in scripts/perf-targets.json names,
and compares every metric with a baseline report. Writes gate.md (the scorecard),
gate.json and median.json (the runs' medians, which `release-perf.sh accept` saves as
the next release's baseline) into --out.

Exit status: 0 when every target is met and measured, 1 otherwise (2 on bad input).
"""

import argparse
import fnmatch
import importlib.util
import json
import os
import statistics
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.dont_write_bytecode = True  # no __pycache__ beside perf-compare.py


def load_compare_module():
    spec = importlib.util.spec_from_file_location("perf_compare", os.path.join(HERE, "perf-compare.py"))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


PC = load_compare_module()


def load_json(path):
    with open(path, "r", encoding="utf-8") as f:
        return json.load(f)


def flat_of(report):
    """A report's flat metrics, re-derived when it has suites (so new keys show up)."""
    if report.get("suites"):
        return PC.flatten_metrics(report)
    return report.get("flat") or {}


def median_flat(reports):
    """Median of each metric across reports; also the per-run values."""
    values = {}
    meta = {}
    for rep in reports:
        for key, m in flat_of(rep).items():
            entry = values.setdefault(key, {"unit": m["unit"], "direction": m["direction"], "runs": []})
            entry["runs"].append(m["value"])
    out = {}
    for key, e in values.items():
        meta[key] = e["runs"]
        out[key] = {
            "value": round(statistics.median(e["runs"]), 2),
            "unit": e["unit"],
            "direction": e["direction"],
        }
    return out, meta


def fmt(v, unit):
    if v is None:
        return "-"
    if unit == "ms":
        return f"{v:.0f} ms" if v >= 100 else f"{v:.1f} ms"
    if unit == "%":
        return f"{v:.2f}%"
    if unit == "fps":
        return f"{v:.1f} fps"
    return f"{v:g} {unit}"


def evaluate_targets(targets, flat):
    """Each metric is held to the first target whose pattern matches it, so a
    specific target listed before a broader one takes precedence."""
    rows = []
    missing = []
    claimed = set()
    for t in targets:
        pattern = t["metric"]
        keys = sorted(k for k in flat if fnmatch.fnmatchcase(k, pattern))
        if not keys:
            if not t.get("optional"):
                missing.append(t)
            continue
        for key in keys:
            if key in claimed:
                continue
            claimed.add(key)
            m = flat[key]
            v = m["value"]
            if "max" in t:
                limit, ok = t["max"], v <= t["max"]
                over = (v - limit) / limit * 100.0 if limit else (100.0 if v > 0 else 0.0)
                bound = f"≤ {fmt(limit, m['unit'])}"
            else:
                limit, ok = t["min"], v >= t["min"]
                over = (limit - v) / limit * 100.0 if limit else 0.0
                bound = f"≥ {fmt(limit, m['unit'])}"
            rows.append({
                "metric": key,
                "group": t.get("group", ""),
                "what": t.get("what", ""),
                "source": t.get("source", ""),
                "value": v,
                "unit": m["unit"],
                "bound": bound,
                "limit": limit,
                "ok": ok,
                "over_pct": round(max(0.0, over), 1),
            })
    return rows, missing


def find_regressions(base_flat, flat, pct, abs_floor):
    rows = []
    for key in sorted(set(base_flat) & set(flat)):
        b, c = base_flat[key]["value"], flat[key]["value"]
        direction = flat[key]["direction"]
        delta = c - b
        worse = delta > 0 if direction == "lower" else delta < 0
        if not worse or abs(delta) < abs_floor:
            continue
        rel = abs(delta) / abs(b) * 100.0 if b else 100.0
        if rel < pct:
            continue
        rows.append({
            "metric": key,
            "baseline": b,
            "value": c,
            "unit": flat[key]["unit"],
            "delta_pct": round(rel, 1),
        })
    rows.sort(key=lambda r: -r["delta_pct"])
    return rows


def split_skipped(missing, ran_suites, group_suites):
    """For a run of some suites: the missing targets whose group a suite that did not
    run measures (group_suites). The rest stay missing: a suite that ran and did not
    produce them, or a group no suite is named for."""
    def ran(suite):
        return any(s == suite or s.startswith(suite + "_") for s in ran_suites)
    still, skipped = [], []
    for t in missing:
        suite = group_suites.get(t.get("group", ""))
        (skipped if suite and not ran(suite) else still).append(t)
    return still, skipped


def render(report_paths, metas, flat, runs_values, target_rows, missing, base_path, base_meta, regressions, host_differs, cfg, notes=(), skipped=None):
    fails = [r for r in target_rows if not r["ok"]]
    verdict = "PASS" if not fails and not missing else "FAIL"
    first = metas[0] if metas else {}
    partial = skipped is not None
    lines = [
        f"# Pica release performance: {verdict}{' (some suites only)' if partial else ''}",
        "",
        f"- Code: `{first.get('git_sha', '?')}` (`{first.get('git_branch', '?')}`{', uncommitted changes' if any(m.get('git_dirty') for m in metas) else ''})",
        f"- Host: {first.get('cpu', '?')}, {first.get('ram_gb', '?')} GB, macOS {first.get('macos', '?')}",
        f"- Runs: {len(report_paths)} ({', '.join(m.get('timestamp', '?') for m in metas)}); each metric is the median across them",
        f"- Targets: {len(target_rows) - len(fails)} of {len(target_rows)} met, {len(missing)} not measured"
        + (f"; {len(skipped)} belong to suites this run left out" if partial else ""),
    ]
    if base_path:
        lines.append(
            f"- Compared with: `{os.path.basename(base_path)}` (`{base_meta.get('git_sha', '?')}`, {base_meta.get('cpu', '?')}): "
            f"{len(regressions)} metrics worse by ≥ {cfg['pct']:g}% and ≥ {cfg['abs']:g}"
        )
        if host_differs:
            lines.append("- The baseline ran on another kind of Mac, so its differences are not regressions; accept a baseline on this host.")
    for n in notes:
        lines.append(f"- **Note**: {n}")
    lines.append("")

    if fails:
        lines += [
            "## Misses a target",
            "",
            "| Metric | Measured | Target | Over | Runs | What it is |",
            "| --- | ---: | ---: | ---: | --- | --- |",
        ]
        for r in sorted(fails, key=lambda r: -r["over_pct"]):
            runs = ", ".join(fmt(v, r["unit"]) for v in runs_values.get(r["metric"], []))
            lines.append(
                f"| `{r['metric']}` | {fmt(r['value'], r['unit'])} | {r['bound']} | {r['over_pct']:.0f}% | {runs} | {r['what']} |"
            )
        lines.append("")

    if missing:
        lines += [
            "## Not measured",
            "",
            "A target names these and no run produced them: a suite was skipped, failed or changed its names.",
            "",
            "| Metric pattern | What it is |",
            "| --- | --- |",
        ]
        for t in missing:
            lines.append(f"| `{t['metric']}` | {t.get('what', '')} |")
        lines.append("")

    if base_path and regressions and not host_differs:
        lines += [
            "## Worse than the baseline",
            "",
            "| Metric | Baseline | Now | Worse by | Target |",
            "| --- | ---: | ---: | ---: | --- |",
        ]
        target_of = {r["metric"]: r for r in target_rows}
        for r in regressions:
            t = target_of.get(r["metric"])
            tstat = "-" if not t else (f"{t['bound']} met" if t["ok"] else f"{t['bound']} missed")
            lines.append(
                f"| `{r['metric']}` | {fmt(r['baseline'], r['unit'])} | {fmt(r['value'], r['unit'])} | {r['delta_pct']:.0f}% | {tstat} |"
            )
        lines.append("")

    lines += ["## Every target", ""]
    groups = {}
    for r in target_rows:
        groups.setdefault(r["group"] or "Other", []).append(r)
    for g, rows in groups.items():
        met = sum(1 for r in rows if r["ok"])
        lines += [f"### {g} ({met}/{len(rows)})", "", "| Metric | Measured | Target | |", "| --- | ---: | ---: | --- |"]
        for r in rows:
            lines.append(f"| `{r['metric']}` | {fmt(r['value'], r['unit'])} | {r['bound']} | {'met' if r['ok'] else '**missed**'} |")
        lines.append("")
    return verdict, "\n".join(lines)


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--targets", default=os.path.join(HERE, "perf-targets.json"))
    ap.add_argument("--baseline", help="A report.json or median.json to compare with")
    ap.add_argument("--out", required=True, help="Directory for gate.md, gate.json and median.json")
    ap.add_argument("--note", action="append", default=[], help="A line to show under the scorecard's header (repeatable)")
    ap.add_argument("--partial", action="store_true",
                    help="The runs ran some suites only: targets of the suites left out are counted, not failed")
    ap.add_argument("reports", nargs="+", help="report.json files of the runs to score")
    args = ap.parse_args()

    try:
        cfg_all = load_json(args.targets)
        reports = [load_json(p) for p in args.reports]
    except (OSError, json.JSONDecodeError) as e:
        print(f"error: {e}", file=sys.stderr)
        sys.exit(2)

    targets = cfg_all.get("targets", [])
    cfg = {"pct": float(cfg_all.get("regression", {}).get("pct", 15)), "abs": float(cfg_all.get("regression", {}).get("abs", 5))}
    metas = [r.get("meta", {}) for r in reports]
    flat, runs_values = median_flat(reports)

    target_rows, missing = evaluate_targets(targets, flat)
    skipped = None
    if args.partial:
        ran_suites = {name for r in reports for name in (r.get("suites") or {})}
        missing, skipped = split_skipped(missing, ran_suites, cfg_all.get("group_suites", {}))

    base_meta, regressions, host_differs = {}, [], False
    if args.baseline:
        try:
            base = load_json(args.baseline)
        except (OSError, json.JSONDecodeError) as e:
            print(f"error: baseline: {e}", file=sys.stderr)
            sys.exit(2)
        base_meta = base.get("meta", {})
        host_differs = bool(base_meta.get("cpu")) and base_meta.get("cpu") != metas[0].get("cpu")
        regressions = find_regressions(flat_of(base), flat, cfg["pct"], cfg["abs"])

    verdict, md = render(args.reports, metas, flat, runs_values, target_rows, missing,
                         args.baseline, base_meta, regressions, host_differs, cfg, args.note, skipped)

    os.makedirs(args.out, exist_ok=True)
    with open(os.path.join(args.out, "gate.md"), "w", encoding="utf-8") as f:
        f.write(md + "\n")
    with open(os.path.join(args.out, "gate.json"), "w", encoding="utf-8") as f:
        json.dump({
            "verdict": verdict,
            "partial": args.partial,
            "runs": args.reports,
            "baseline": args.baseline,
            "targets": target_rows,
            "not_measured": [t["metric"] for t in missing],
            "suites_left_out": [t["metric"] for t in skipped or []],
            "regressions": [] if host_differs else regressions,
        }, f, indent=2)
    with open(os.path.join(args.out, "median.json"), "w", encoding="utf-8") as f:
        json.dump({"schema_version": 1, "meta": dict(metas[0], runs=[m.get("timestamp") for m in metas]),
                   "flat": flat, "runs": runs_values}, f, indent=2)

    print(md)
    sys.exit(0 if verdict == "PASS" else 1)


if __name__ == "__main__":
    main()
