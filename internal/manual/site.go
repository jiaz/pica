package manual

import (
	"bytes"
	"fmt"
	"html/template"
	"io"
	"os"
	"path/filepath"
)

const (
	siteOrigin    = "https://pica.flintwright.com"
	githubRepoURL = "https://github.com/jiaz/pica"
)

// GenerateSite renders docs/manual from inDir into static HTML pages under outDir:
//   - <outDir>/index.html          -> /manual/
//   - <outDir>/<slug>/index.html   -> /manual/<slug>/
//   - <outDir>/images/*            -> copied from <inDir>/images/*
func GenerateSite(inDir, outDir string) error {
	pages, err := LoadDir(inDir)
	if err != nil {
		return err
	}
	if err := CheckDir(inDir); err != nil {
		return err
	}

	if err := os.RemoveAll(outDir); err != nil {
		return fmt.Errorf("manual: clean %s: %w", outDir, err)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("manual: mkdir %s: %w", outDir, err)
	}

	// Copy manual images if present.
	imgSrc := filepath.Join(inDir, "images")
	if info, err := os.Stat(imgSrc); err == nil && info.IsDir() {
		if err := copyDir(imgSrc, filepath.Join(outDir, "images")); err != nil {
			return fmt.Errorf("manual: copy images: %w", err)
		}
	}

	var chapters []Page
	for _, p := range pages {
		if !p.IsIndex {
			chapters = append(chapters, p)
		}
	}

	for i, p := range pages {
		var prev, next *navChapter
		if i > 0 {
			pp := pages[i-1]
			prev = &navChapter{Title: pp.Title, URL: pp.URLPath(), Order: pp.Order, IsIndex: pp.IsIndex}
		}
		if i+1 < len(pages) {
			np := pages[i+1]
			next = &navChapter{Title: np.Title, URL: np.URLPath(), Order: np.Order, IsIndex: np.IsIndex}
		}

		rootPrefix := "../"
		if !p.IsIndex {
			rootPrefix = "../../"
		}

		data := pageViewData{
			Page:       p,
			Pages:      pages,
			Chapters:   chapters,
			Prev:       prev,
			Next:       next,
			RootPrefix: rootPrefix,
			Canonical:  siteOrigin + p.URLPath(),
			RepoURL:    githubRepoURL,
		}

		var buf bytes.Buffer
		if err := pageTmpl.Execute(&buf, data); err != nil {
			return fmt.Errorf("manual: render %s: %w", p.Filename, err)
		}

		targetDir := outDir
		if !p.IsIndex {
			targetDir = filepath.Join(outDir, p.Slug)
			if err := os.MkdirAll(targetDir, 0o755); err != nil {
				return fmt.Errorf("manual: mkdir %s: %w", targetDir, err)
			}
		}
		if err := os.WriteFile(filepath.Join(targetDir, "index.html"), buf.Bytes(), 0o644); err != nil {
			return fmt.Errorf("manual: write %s/index.html: %w", targetDir, err)
		}
	}

	return nil
}

func copyDir(src, dst string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		srcPath := filepath.Join(src, e.Name())
		dstPath := filepath.Join(dst, e.Name())
		if e.IsDir() {
			if err := copyDir(srcPath, dstPath); err != nil {
				return err
			}
			continue
		}
		if err := copyFile(srcPath, dstPath); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}

type navChapter struct {
	Title   string
	URL     string
	Order   int
	IsIndex bool
}

type pageViewData struct {
	Page       Page
	Pages      []Page
	Chapters   []Page
	Prev       *navChapter
	Next       *navChapter
	RootPrefix string
	Canonical  string
	RepoURL    string
}

const manualCSS = `
    :root {
      --bg: #FAF7F0;
      --bg-ivory: #FDF7EC;
      --surface: #FFFFFF;
      --surface-recessed: #F2ECE0;
      --ink: #0E1629;
      --ink-muted: #465066;
      --ink-subtle: #667085;
      --accent: #1D56C4;
      --accent-hover: #1644A0;
      --accent-ink: #FFFFFF;
      --accent-soft: #E9F0FC;
      --accent-border: rgba(29, 86, 196, 0.32);

      --line: rgba(14, 22, 41, 0.14);
      --line-strong: #0E1629;

      --radius: 2px;
      --shadow-sm: 2px 2px 0 var(--ink);
      --shadow-md: 4px 4px 0 var(--ink);
      --shadow-lg: 6px 6px 0 var(--ink);

      --font-sans: -apple-system, BlinkMacSystemFont, "SF Pro Display", "SF Pro Text", "Segoe UI", system-ui, sans-serif;
      --font-mono: "SF Mono", ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
      --container: 1160px;
    }

    *, *::before, *::after { box-sizing: border-box; }

    html {
      scroll-behavior: smooth;
      background-color: var(--bg);
      color: var(--ink);
      color-scheme: light;
      -webkit-font-smoothing: antialiased;
      -moz-osx-font-smoothing: grayscale;
    }

    body {
      margin: 0;
      font-family: var(--font-sans);
      font-size: 16px;
      line-height: 1.65;
      color: var(--ink);
      background-color: var(--bg);
      background-image: radial-gradient(rgba(14, 22, 41, 0.085) 1px, transparent 1px);
      background-size: 20px 20px;
      min-height: 100vh;
      display: flex;
      flex-direction: column;
    }

    main { flex: 1; }
    a { color: inherit; text-decoration: none; }
    img { display: block; max-width: 100%; height: auto; }
    .pixel-art { image-rendering: pixelated; image-rendering: crisp-edges; }
    :focus-visible { outline: 2px solid var(--accent); outline-offset: 3px; }

    .container {
      width: 100%;
      max-width: var(--container);
      margin: 0 auto;
      padding: 0 24px;
    }

    .pixel-rule {
      height: 4px;
      width: 100%;
      background-image:
        linear-gradient(45deg, rgba(14, 22, 41, 0.16) 25%, transparent 25%),
        linear-gradient(-45deg, rgba(14, 22, 41, 0.16) 25%, transparent 25%),
        linear-gradient(45deg, transparent 75%, rgba(14, 22, 41, 0.16) 75%),
        linear-gradient(-45deg, transparent 75%, rgba(14, 22, 41, 0.16) 75%);
      background-size: 8px 8px;
      background-position: 0 0, 0 4px, 4px -4px, -4px 0;
    }

    .site-nav {
      position: sticky;
      top: 0;
      z-index: 40;
      height: 64px;
      background: rgba(250, 247, 240, 0.94);
      backdrop-filter: blur(12px);
      -webkit-backdrop-filter: blur(12px);
      border-bottom: 2px solid var(--ink);
    }

    .nav-inner {
      height: 100%;
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 24px;
    }

    .brand {
      display: inline-flex;
      align-items: center;
      gap: 10px;
      font-weight: 700;
      font-size: 18px;
      letter-spacing: -0.025em;
      white-space: nowrap;
      color: var(--ink);
    }
    .brand img { width: 30px; height: 30px; flex-shrink: 0; }

    .nav-links {
      display: flex;
      align-items: center;
      gap: 28px;
      font-size: 14px;
      font-weight: 500;
      color: var(--ink-muted);
    }
    .nav-links a { white-space: nowrap; transition: color 0.14s ease; }
    .nav-links a:hover, .nav-links a[aria-current="page"] { color: var(--accent); font-weight: 650; }

    .btn {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      gap: 8px;
      height: 36px;
      padding: 0 16px;
      border-radius: var(--radius);
      font-family: var(--font-sans);
      font-size: 13.5px;
      font-weight: 600;
      border: 2px solid var(--ink);
      cursor: pointer;
      white-space: nowrap;
      box-shadow: var(--shadow-sm);
      transition: transform 0.12s ease, box-shadow 0.12s ease, background-color 0.14s ease;
    }
    .btn:hover { transform: translate(-1px, -1px); box-shadow: 3px 3px 0 var(--ink); }
    .btn:active { transform: translate(1px, 1px); box-shadow: 1px 1px 0 var(--ink); }
    .btn-primary { background: var(--accent); color: var(--accent-ink); }
    .btn-primary:hover { background: var(--accent-hover); }

    .inline-link {
      color: var(--accent);
      text-decoration: underline;
      text-decoration-thickness: 1.5px;
      text-underline-offset: 3px;
    }
    .inline-link:hover { color: var(--accent-hover); }

    .page-header { padding: 40px 0 30px; }

    .breadcrumb {
      display: flex;
      align-items: center;
      gap: 8px;
      font-family: var(--font-mono);
      font-size: 12.5px;
      color: var(--ink-subtle);
      margin-bottom: 14px;
      flex-wrap: wrap;
    }
    .breadcrumb a { color: var(--ink-muted); }
    .breadcrumb a:hover { color: var(--accent); text-decoration: underline; }

    .eyebrow {
      display: inline-block;
      font-family: var(--font-mono);
      font-size: 12px;
      font-weight: 700;
      letter-spacing: 0.08em;
      text-transform: uppercase;
      color: var(--accent);
      margin-bottom: 8px;
    }

    .page-title {
      margin: 0;
      font-size: clamp(30px, 4vw, 44px);
      font-weight: 750;
      letter-spacing: -0.035em;
      line-height: 1.08;
      color: var(--ink);
    }

    .page-sub {
      margin: 12px 0 0;
      font-size: 16.5px;
      color: var(--ink-muted);
      max-width: 68ch;
    }

    .manual-band { padding: 36px 0 72px; }

    .manual-layout {
      display: grid;
      grid-template-columns: 260px minmax(0, 1fr);
      gap: 32px;
      align-items: start;
    }

    /* Sticky left sidebar */
    .manual-sidebar {
      position: sticky;
      top: 88px;
      display: flex;
      flex-direction: column;
      gap: 18px;
    }

    .sidebar-box {
      background: var(--surface);
      border: 2px solid var(--ink);
      border-radius: var(--radius);
      box-shadow: var(--shadow-sm);
      padding: 16px;
    }

    .sidebar-label {
      margin: 0 0 10px;
      font-family: var(--font-mono);
      font-size: 11px;
      font-weight: 700;
      letter-spacing: 0.08em;
      text-transform: uppercase;
      color: var(--ink-subtle);
    }

    .chapter-nav {
      list-style: none;
      margin: 0;
      padding: 0;
      display: flex;
      flex-direction: column;
      gap: 4px;
    }

    .chapter-nav a {
      display: flex;
      align-items: baseline;
      gap: 8px;
      padding: 7px 10px;
      border-radius: var(--radius);
      font-size: 14px;
      font-weight: 500;
      color: var(--ink-muted);
      border: 1.5px solid transparent;
      transition: background-color 0.12s ease, color 0.12s ease, border-color 0.12s ease;
    }

    .chapter-nav a:hover {
      background: var(--accent-soft);
      color: var(--accent);
    }

    .chapter-nav a[aria-current="page"] {
      background: var(--accent);
      color: var(--accent-ink);
      font-weight: 650;
      border-color: var(--ink);
    }

    .chapter-num {
      font-family: var(--font-mono);
      font-size: 11.5px;
      opacity: 0.78;
      flex-shrink: 0;
    }

    .toc-list {
      list-style: none;
      margin: 0;
      padding: 0;
      display: flex;
      flex-direction: column;
      gap: 6px;
    }

    .toc-list a {
      display: block;
      font-size: 13px;
      line-height: 1.4;
      color: var(--ink-muted);
      padding: 2px 0;
    }
    .toc-list a:hover { color: var(--accent); text-decoration: underline; }

    /* Chapter overview cards on /manual/ index */
    .chapter-cards {
      display: grid;
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: 16px;
      margin-bottom: 28px;
    }

    .chapter-card {
      display: flex;
      flex-direction: column;
      justify-content: space-between;
      gap: 10px;
      padding: 20px 22px;
      background: var(--surface);
      border: 2px solid var(--ink);
      border-radius: var(--radius);
      box-shadow: var(--shadow-sm);
      transition: transform 0.12s ease, box-shadow 0.12s ease;
    }
    .chapter-card:hover {
      transform: translate(-1px, -1px);
      box-shadow: 4px 4px 0 var(--ink);
    }
    .chapter-card-num {
      font-family: var(--font-mono);
      font-size: 11.5px;
      font-weight: 700;
      color: var(--accent);
      text-transform: uppercase;
      letter-spacing: 0.06em;
    }
    .chapter-card h2 {
      margin: 4px 0 6px;
      font-size: 18px;
      font-weight: 700;
      letter-spacing: -0.02em;
      color: var(--ink);
    }
    .chapter-card p {
      margin: 0;
      font-size: 14px;
      line-height: 1.5;
      color: var(--ink-muted);
    }
    .chapter-card-cta {
      font-family: var(--font-mono);
      font-size: 12.5px;
      font-weight: 700;
      color: var(--accent);
    }

    /* Main reading prose card */
    .prose-card {
      background: var(--surface);
      border: 2px solid var(--ink);
      border-radius: var(--radius);
      box-shadow: var(--shadow-md);
      padding: 36px 40px;
    }

    .prose h2 {
      margin: 34px 0 12px;
      padding-top: 22px;
      border-top: 1.5px dashed var(--line);
      font-size: 24px;
      font-weight: 720;
      letter-spacing: -0.025em;
      line-height: 1.2;
      color: var(--ink);
      scroll-margin-top: 84px;
    }

    .prose > h2:first-child {
      margin-top: 0;
      padding-top: 0;
      border-top: 0;
    }

    .prose h3 {
      margin: 24px 0 8px;
      font-size: 18px;
      font-weight: 680;
      letter-spacing: -0.015em;
      color: var(--ink);
      scroll-margin-top: 84px;
    }

    .prose p {
      margin: 0 0 14px;
      color: var(--ink);
    }

    .prose a {
      color: var(--accent);
      font-weight: 550;
      text-decoration: underline;
      text-decoration-thickness: 1.5px;
      text-underline-offset: 3px;
    }
    .prose a:hover { color: var(--accent-hover); }

    .prose ul, .prose ol {
      margin: 0 0 16px;
      padding-left: 24px;
    }
    .prose li { margin-bottom: 7px; }
    .prose li > ul, .prose li > ol { margin-top: 6px; margin-bottom: 6px; }

    .prose code {
      font-family: var(--font-mono);
      font-size: 0.87em;
      background: var(--surface-recessed);
      border: 1px solid rgba(14, 22, 41, 0.16);
      border-radius: var(--radius);
      padding: 1px 6px;
      color: var(--ink);
    }

    .prose pre {
      margin: 16px 0 20px;
      padding: 14px 18px;
      background: var(--surface-recessed);
      border: 2px solid var(--ink);
      border-radius: var(--radius);
      overflow-x: auto;
      font-family: var(--font-mono);
      font-size: 13px;
      line-height: 1.55;
    }
    .prose pre code {
      background: transparent;
      border: 0;
      padding: 0;
      font-size: inherit;
    }

    .prose blockquote {
      margin: 18px 0 20px;
      padding: 14px 18px;
      background: var(--bg-ivory);
      border: 2px solid var(--ink);
      border-left: 5px solid var(--accent);
      border-radius: var(--radius);
      box-shadow: var(--shadow-sm);
      color: var(--ink-muted);
      font-size: 14.5px;
    }
    .prose blockquote p:last-child { margin-bottom: 0; }
    .prose blockquote strong { color: var(--ink); }

    .prose hr {
      border: 0;
      height: 2px;
      background: var(--line);
      margin: 28px 0;
    }

    .table-wrap {
      margin: 16px 0 22px;
      overflow-x: auto;
      border: 2px solid var(--ink);
      border-radius: var(--radius);
      box-shadow: var(--shadow-sm);
    }

    .prose table {
      width: 100%;
      border-collapse: collapse;
      font-size: 14.5px;
      background: var(--surface);
    }

    .prose th {
      text-align: left;
      padding: 10px 14px;
      background: var(--surface-recessed);
      border-bottom: 2px solid var(--ink);
      font-family: var(--font-mono);
      font-size: 12px;
      font-weight: 700;
      text-transform: uppercase;
      letter-spacing: 0.04em;
      color: var(--ink);
    }

    .prose td {
      padding: 10px 14px;
      border-bottom: 1px solid var(--line);
      vertical-align: top;
      color: var(--ink);
    }
    .prose tr:last-child td { border-bottom: 0; }

    .manual-figure {
      margin: 22px 0 26px;
      padding: 16px;
      background: #EEF2FA;
      background-image: radial-gradient(rgba(29, 86, 196, 0.14) 1px, transparent 1px);
      background-size: 16px 16px;
      border: 2px solid var(--ink);
      border-radius: var(--radius);
      box-shadow: var(--shadow-sm);
    }

    .manual-figure img {
      margin: 0 auto;
      border-radius: 6px;
      filter: drop-shadow(0 12px 24px rgba(14, 22, 41, 0.22));
    }

    .manual-figure figcaption {
      margin-top: 12px;
      padding-top: 10px;
      border-top: 1px dashed rgba(14, 22, 41, 0.18);
      font-size: 13px;
      line-height: 1.5;
      color: var(--ink-muted);
      text-align: center;
    }

    .pager {
      margin-top: 26px;
      display: grid;
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: 16px;
    }

    .pager-card {
      display: flex;
      flex-direction: column;
      gap: 4px;
      padding: 16px 20px;
      background: var(--bg-ivory);
      border: 2px solid var(--ink);
      border-radius: var(--radius);
      box-shadow: var(--shadow-sm);
      transition: transform 0.12s ease, box-shadow 0.12s ease;
    }
    .pager-card:hover { transform: translate(-1px, -1px); box-shadow: 3px 3px 0 var(--ink); }
    .pager-card.pager-next { text-align: right; grid-column: 2; }
    .pager-label { font-family: var(--font-mono); font-size: 11.5px; color: var(--ink-subtle); text-transform: uppercase; letter-spacing: 0.06em; }
    .pager-title { font-weight: 700; font-size: 15.5px; color: var(--accent); }

    .site-footer {
      border-top: 2px solid var(--ink);
      background: var(--bg-ivory);
      padding: 28px 0;
      font-size: 14px;
      color: var(--ink-muted);
    }

    .footer-inner {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 20px;
      flex-wrap: wrap;
    }

    .footer-brand {
      display: inline-flex;
      align-items: center;
      gap: 10px;
      color: var(--ink);
      font-weight: 550;
    }
    .footer-brand img { width: 24px; height: 24px; }

    .footer-links {
      display: flex;
      align-items: center;
      gap: 20px;
      flex-wrap: wrap;
    }
    .footer-links a:hover { color: var(--accent); }

    @media (max-width: 960px) {
      .manual-layout { grid-template-columns: minmax(0, 1fr); }
      .manual-sidebar { position: static; }
      .toc-box { display: none; }
    }

    @media (max-width: 720px) {
      .container { padding: 0 18px; }
      .nav-links { display: none; }
      .prose-card { padding: 22px 20px; }
      .chapter-cards { grid-template-columns: 1fr; }
      .pager { grid-template-columns: 1fr; }
      .pager-card.pager-next { grid-column: 1; text-align: left; }
    }
`

var pageTmpl = template.Must(template.New("manual-page").Parse(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>{{.Page.Title}} · Pica Manual</title>
  <meta name="description" content="{{.Page.Description}}" />
  <meta name="theme-color" content="#FAF7F0" />
  <link rel="canonical" href="{{.Canonical}}" />
  <link rel="icon" href="{{.RootPrefix}}favicon.png" type="image/png" />
  <link rel="apple-touch-icon" href="{{.RootPrefix}}assets/pica-icon.png" />
  <meta property="og:type" content="article" />
  <meta property="og:url" content="{{.Canonical}}" />
  <meta property="og:title" content="{{.Page.Title}} · Pica Manual" />
  <meta property="og:description" content="{{.Page.Description}}" />
  <meta property="og:image" content="https://pica.flintwright.com/assets/og-card.jpg" />
  <style>` + manualCSS + `</style>
</head>
<body>
  <header class="site-nav">
    <div class="container nav-inner">
      <a href="{{.RootPrefix}}" class="brand">
        <img class="pixel-art" src="{{.RootPrefix}}assets/magpie-sprite.png" alt="Pica pixel magpie icon" width="30" height="30" />
        <span>Pica</span>
      </a>
      <nav class="nav-links" aria-label="Primary">
        <a href="{{.RootPrefix}}#views">Features</a>
        <a href="{{.RootPrefix}}manual/" aria-current="page">Manual</a>
        <a href="{{.RootPrefix}}releases/">Releases</a>
        <a href="{{.RepoURL}}" target="_blank" rel="noopener">GitHub</a>
      </nav>
      <a class="btn btn-primary" href="{{.RootPrefix}}#download">Download</a>
    </div>
  </header>

  <main>
    <section class="page-header">
      <div class="container">
        <div class="breadcrumb">
          <a href="{{.RootPrefix}}">Home</a>
          <span aria-hidden="true">/</span>
          {{- if .Page.IsIndex}}
          <span>Manual</span>
          {{- else}}
          <a href="{{.RootPrefix}}manual/">Manual</a>
          <span aria-hidden="true">/</span>
          <span>{{.Page.Title}}</span>
          {{- end}}
        </div>
        <span class="eyebrow">{{if .Page.IsIndex}}Documentation{{else}}Chapter {{.Page.Order}}{{end}}</span>
        <h1 class="page-title">{{.Page.Title}}</h1>
        <p class="page-sub">{{.Page.Description}}</p>
      </div>
    </section>

    <div class="pixel-rule" aria-hidden="true"></div>

    <section class="manual-band">
      <div class="container manual-layout">
        <aside class="manual-sidebar" aria-label="Manual navigation">
          <div class="sidebar-box">
            <h2 class="sidebar-label">User Manual</h2>
            <ul class="chapter-nav">
              {{- range .Pages}}
              <li>
                <a href="{{.URLPath}}"{{if eq .Filename $.Page.Filename}} aria-current="page"{{end}}>
                  <span class="chapter-num">{{if .IsIndex}}00{{else}}0{{.Order}}{{end}}</span>
                  <span>{{if .IsIndex}}Overview{{else}}{{.Title}}{{end}}</span>
                </a>
              </li>
              {{- end}}
            </ul>
          </div>
          {{- if .Page.Headings}}
          <div class="sidebar-box toc-box">
            <h2 class="sidebar-label">On this page</h2>
            <ul class="toc-list">
              {{- range .Page.Headings}}
              <li><a href="#{{.ID}}">{{.Text}}</a></li>
              {{- end}}
            </ul>
          </div>
          {{- end}}
        </aside>

        <div>
          {{- if .Page.IsIndex}}
          <div class="chapter-cards">
            {{- range .Chapters}}
            <a class="chapter-card" href="{{.URLPath}}">
              <div>
                <span class="chapter-card-num">Chapter 0{{.Order}}</span>
                <h2>{{.Title}}</h2>
                <p>{{.Description}}</p>
              </div>
              <span class="chapter-card-cta">Read chapter →</span>
            </a>
            {{- end}}
          </div>
          {{- end}}

          <article class="prose-card prose">
            {{.Page.BodyHTML}}
          </article>

          <nav class="pager" aria-label="Chapter navigation">
            {{- if .Prev}}
            <a class="pager-card" href="{{.Prev.URL}}">
              <span class="pager-label">← Previous</span>
              <span class="pager-title">{{.Prev.Title}}</span>
            </a>
            {{- end}}
            {{- if .Next}}
            <a class="pager-card pager-next" href="{{.Next.URL}}">
              <span class="pager-label">Next →</span>
              <span class="pager-title">{{.Next.Title}}</span>
            </a>
            {{- end}}
          </nav>
        </div>
      </div>
    </section>
  </main>

  <footer class="site-footer">
    <div class="container footer-inner">
      <div class="footer-brand">
        <img class="pixel-art" src="{{.RootPrefix}}assets/magpie-sprite.png" alt="Pica icon" width="24" height="24" />
        <span>Pica by <a class="inline-link" href="https://flintwright.com">Flintwright</a></span>
      </div>
      <div class="footer-links">
        <a href="{{.RootPrefix}}">Home</a>
        <a href="{{.RootPrefix}}manual/">Manual</a>
        <a href="{{.RootPrefix}}releases/">Releases</a>
        <a href="{{.RepoURL}}" target="_blank" rel="noopener">GitHub</a>
      </div>
    </div>
  </footer>
</body>
</html>
`))
