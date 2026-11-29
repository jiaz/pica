#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT_DIR="${PICA_PREVIEW_DIR:-$ROOT/.nsgo/preview}"
PLATFORMS=""
OPEN_BROWSER=0
LIVE_OS=""

usage() {
  cat <<'EOF'
Usage: ./scripts/preview.sh [options] [windows|macos ...]

Generates multi-platform screenshots, interaction videos (MP4), and a local
side-by-side HTML review page under .nsgo/preview/.

Options:
  --live <os>   Run `go tool nsgo dev .` with simulated platform chrome (windows|macos)
  --open        Open .nsgo/preview/index.html in the default browser when finished
  -h, --help    Show this help
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --open)
      OPEN_BROWSER=1
      shift
      ;;
    --live)
      if [[ $# -lt 2 ]]; then
        echo "error: --live requires a platform (windows or macos)" >&2
        exit 1
      fi
      LIVE_OS="$2"
      shift 2
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    windows|macos|linux)
      if [[ -n "$PLATFORMS" ]]; then
        PLATFORMS="$PLATFORMS,$1"
      else
        PLATFORMS="$1"
      fi
      shift
      ;;
    *)
      echo "error: unknown argument: $1" >&2
      usage >&2
      exit 1
      ;;
  esac
done

if [[ -n "$LIVE_OS" ]]; then
  echo "Starting live dev preview with PICA_PREVIEW_OS=$LIVE_OS ..."
  cd "$ROOT"
  exec env PICA_PREVIEW_OS="$LIVE_OS" go tool nsgo dev .
fi

mkdir -p "$OUT_DIR"
cd "$ROOT"

echo "Capturing Pica preview pack into $OUT_DIR ..."
PICA_PREVIEW_DIR="$OUT_DIR" PICA_PREVIEW_PLATFORMS="$PLATFORMS" \
  go tool nsgo test -target macos -run TestPreviewPackOnMac

python3 - "$OUT_DIR" <<'PYEOF'
import html, json, os, sys

out_dir = sys.argv[1]
manifest_path = os.path.join(out_dir, "manifest.json")
with open(manifest_path, "r", encoding="utf-8") as f:
    manifest = json.load(f)

platforms = manifest.get("platforms", [])
generated_at = manifest.get("generatedAt", "")

# Index screenshots by shot ID so side-by-side comparison stays aligned.
shot_order = []
shot_titles = {}
by_plat = {}
for p in platforms:
    pid = p["id"]
    by_plat[pid] = {s["id"]: s for s in p.get("screenshots", [])}
    for s in p.get("screenshots", []):
        if s["id"] not in shot_titles:
            shot_order.append(s["id"])
            shot_titles[s["id"]] = s["title"]

compare_rows = []
for sid in shot_order:
    cols = []
    for p in platforms:
        s = by_plat[p["id"]].get(sid)
        if not s:
            continue
        cols.append(f'''
          <figure class="card">
            <figcaption><span class="badge">{html.escape(p["label"])}</span> {html.escape(s["title"])}</figcaption>
            <img src="{html.escape(s["path"])}" alt="{html.escape(p["label"] + " - " + s["title"])}" loading="lazy" onclick="openLightbox(this.src, this.alt)">
          </figure>
        ''')
    compare_rows.append(f'''
      <section class="shot-row">
        <h3>{html.escape(shot_titles[sid])}</h3>
        <div class="grid cols-{min(len(cols), 2)}">{''.join(cols)}</div>
      </section>
    ''')

video_cards = []
for p in platforms:
    for v in p.get("videos", []):
        video_cards.append(f'''
          <figure class="card video-card" data-platform="{html.escape(p["id"])}">
            <figcaption><span class="badge">{html.escape(p["label"])}</span> {html.escape(v["title"])}</figcaption>
            <video src="{html.escape(v["path"])}" controls loop playsinline preload="metadata"></video>
          </figure>
        ''')

plat_sections = []
for p in platforms:
    vids = "".join(
        f'''<figure class="card video-card"><figcaption>{html.escape(v["title"])}</figcaption><video src="{html.escape(v["path"])}" controls loop playsinline preload="metadata"></video></figure>'''
        for v in p.get("videos", [])
    )
    shots = "".join(
        f'''<figure class="card"><figcaption>{html.escape(s["title"])}</figcaption><img src="{html.escape(s["path"])}" alt="{html.escape(p["label"] + " - " + s["title"])}" loading="lazy" onclick="openLightbox(this.src, this.alt)"></figure>'''
        for s in p.get("screenshots", [])
    )
    note_html = f'<p class="note">{html.escape(p["note"])}</p>' if p.get("note") else ""
    plat_sections.append(f'''
      <div class="tab-panel" data-tab="{html.escape(p["id"])}" hidden>
        {note_html}
        {f'<h2>Interaction Video</h2><div class="grid cols-1">{vids}</div>' if vids else ''}
        <h2>Screenshots</h2>
        <div class="grid cols-2">{shots}</div>
      </div>
    ''')

tabs = ['<button class="tab active" data-target="compare">Compare All</button>']
for p in platforms:
    tabs.append(f'<button class="tab" data-target="{html.escape(p["id"])}">{html.escape(p["label"])}</button>')

page = f'''<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Pica Multi-Platform Preview</title>
<style>
  :root {{
    color-scheme: dark;
    --bg: #141517;
    --panel: #1d1f23;
    --border: rgba(255,255,255,0.10);
    --text: #eceef2;
    --muted: #9aa0ab;
    --accent: #3b82f6;
  }}
  * {{ box-sizing: border-box; }}
  body {{
    margin: 0;
    font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif;
    background: var(--bg);
    color: var(--text);
    line-height: 1.5;
  }}
  header {{
    position: sticky;
    top: 0;
    z-index: 10;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 14px 24px;
    background: rgba(20, 21, 23, 0.88);
    backdrop-filter: blur(14px);
    border-bottom: 1px solid var(--border);
  }}
  header h1 {{ margin: 0; font-size: 16px; font-weight: 600; }}
  .meta {{ color: var(--muted); font-size: 12px; }}
  .tabs {{ display: flex; gap: 6px; }}
  .tab {{
    border: 1px solid var(--border);
    background: var(--panel);
    color: var(--muted);
    padding: 6px 12px;
    border-radius: 7px;
    font-size: 13px;
    cursor: pointer;
  }}
  .tab.active {{
    background: rgba(59, 130, 246, 0.18);
    border-color: rgba(59, 130, 246, 0.45);
    color: var(--text);
  }}
  main {{ max-width: 1520px; margin: 0 auto; padding: 24px; }}
  h2 {{ font-size: 15px; margin: 24px 0 12px; color: var(--text); }}
  h3 {{ font-size: 13px; margin: 22px 0 10px; color: var(--muted); font-weight: 600; letter-spacing: 0.02em; }}
  .note {{ color: var(--muted); font-size: 13px; margin: 0 0 16px; }}
  .grid {{ display: grid; gap: 16px; }}
  .cols-1 {{ grid-template-columns: minmax(0, 1fr); }}
  .cols-2 {{ grid-template-columns: repeat(auto-fit, minmax(460px, 1fr)); }}
  .card {{
    margin: 0;
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: 10px;
    overflow: hidden;
  }}
  figcaption {{
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 10px 14px;
    font-size: 13px;
    color: var(--text);
    border-bottom: 1px solid var(--border);
  }}
  .badge {{
    font-size: 11px;
    font-weight: 600;
    padding: 2px 7px;
    border-radius: 5px;
    background: rgba(255,255,255,0.08);
    color: var(--text);
  }}
  .card img, .card video {{
    display: block;
    width: 100%;
    height: auto;
    background: #0d0e10;
  }}
  .card img {{ cursor: zoom-in; }}
  #lightbox {{
    position: fixed;
    inset: 0;
    z-index: 100;
    background: rgba(0, 0, 0, 0.88);
    display: none;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    padding: 24px;
    gap: 12px;
  }}
  #lightbox.open {{ display: flex; }}
  #lightbox img {{
    max-width: 96vw;
    max-height: 88vh;
    border-radius: 10px;
    box-shadow: 0 24px 64px rgba(0,0,0,0.6);
  }}
  #lightbox-caption {{ color: var(--muted); font-size: 13px; }}
</style>
</head>
<body>
<header>
  <div>
    <h1>Pica — Multi-Platform Look &amp; Feel Preview</h1>
    <div class="meta">Generated {html.escape(generated_at)}</div>
  </div>
  <div class="tabs">{''.join(tabs)}</div>
</header>
<main>
  <div class="tab-panel" data-tab="compare">
    {f'<h2>Interaction Videos</h2><div class="grid cols-{min(len(video_cards), 2)}">{"".join(video_cards)}</div>' if video_cards else ''}
    <h2>Screenshots (Side-by-Side)</h2>
    {''.join(compare_rows)}
  </div>
  {''.join(plat_sections)}
</main>
<div id="lightbox" onclick="closeLightbox()">
  <img id="lightbox-img" alt="">
  <div id="lightbox-caption"></div>
</div>
<script>
  document.querySelectorAll(".tab").forEach(btn => {{
    btn.addEventListener("click", () => {{
      const target = btn.dataset.target;
      document.querySelectorAll(".tab").forEach(b => b.classList.toggle("active", b === btn));
      document.querySelectorAll(".tab-panel").forEach(p => p.hidden = p.dataset.tab !== target);
    }});
  }});
  function openLightbox(src, alt) {{
    document.getElementById("lightbox-img").src = src;
    document.getElementById("lightbox-caption").textContent = alt;
    document.getElementById("lightbox").classList.add("open");
  }}
  function closeLightbox() {{
    document.getElementById("lightbox").classList.remove("open");
  }}
  document.addEventListener("keydown", e => {{ if (e.key === "Escape") closeLightbox(); }});
</script>
</body>
</html>
'''

index_path = os.path.join(out_dir, "index.html")
with open(index_path, "w", encoding="utf-8") as f:
    f.write(page)
print(f"Preview gallery ready: {index_path}")
PYEOF

if [[ "$OPEN_BROWSER" -eq 1 ]]; then
  open "$OUT_DIR/index.html"
fi
