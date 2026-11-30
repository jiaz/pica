package changelog

import (
	"bytes"
	"fmt"
	"html"
	"html/template"
	"os"
	"path/filepath"
	"strings"
)

const (
	siteOrigin    = "https://pica.flintwright.com"
	githubRepoURL = "https://github.com/jiaz/pica"
)

// GenerateSite renders a two-level static changelog website from releases into
// outDir:
//   - <outDir>/index.html          -> /changelog (index of all releases)
//   - <outDir>/<slug>/index.html   -> /changelog/vX.Y.Z (full release details)
//
// Any stale generated files in outDir are replaced cleanly.
func GenerateSite(releases []Release, outDir string) error {
	pub := Published(releases)
	if len(pub) == 0 {
		return fmt.Errorf("changelog: no published releases to render")
	}

	if err := os.RemoveAll(outDir); err != nil {
		return fmt.Errorf("changelog: clean %s: %w", outDir, err)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("changelog: mkdir %s: %w", outDir, err)
	}

	indexCards := make([]indexReleaseView, 0, len(pub))
	for i, r := range pub {
		tags := make([]sectionTagView, 0, len(r.Sections))
		for _, s := range r.Sections {
			if len(s.Items) == 0 {
				continue
			}
			tags = append(tags, sectionTagView{
				Title: s.Title,
				Class: sectionClass(s.Title),
				Count: len(s.Items),
			})
		}
		indexCards = append(indexCards, indexReleaseView{
			Version:   r.Version,
			Slug:      r.Slug(),
			Date:      r.Date,
			Latest:    i == 0,
			LeadHTML:  renderInlineHTML(r.Summary()),
			Tags:      tags,
			ItemCount: r.ItemCount(),
		})
	}

	var indexBuf bytes.Buffer
	if err := indexTmpl.Execute(&indexBuf, indexPageData{
		LatestVersion: pub[0].Version,
		LatestSlug:    pub[0].Slug(),
		Releases:      indexCards,
		Canonical:     siteOrigin + "/changelog/",
		RepoURL:       githubRepoURL,
	}); err != nil {
		return fmt.Errorf("changelog: render index: %w", err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "index.html"), indexBuf.Bytes(), 0o644); err != nil {
		return fmt.Errorf("changelog: write index.html: %w", err)
	}

	for i, r := range pub {
		secs := make([]detailSectionView, 0, len(r.Sections))
		for _, s := range r.Sections {
			if len(s.Items) == 0 {
				continue
			}
			items := make([]template.HTML, 0, len(s.Items))
			for _, it := range s.Items {
				items = append(items, renderInlineHTML(it))
			}
			secs = append(secs, detailSectionView{
				Title: s.Title,
				Class: sectionClass(s.Title),
				Items: items,
			})
		}

		data := detailPageData{
			Version:    r.Version,
			Slug:       r.Slug(),
			Date:       r.Date,
			Latest:     i == 0,
			Summary:    r.Summary(),
			LeadHTML:   renderInlineHTML(r.Lead),
			Sections:   secs,
			Canonical:  siteOrigin + "/changelog/" + r.Slug() + "/",
			ReleaseURL: githubRepoURL + "/releases/tag/" + r.Slug(),
			RepoURL:    githubRepoURL,
		}
		if i > 0 {
			newer := pub[i-1]
			data.Newer = &navReleaseView{Version: newer.Version, Slug: newer.Slug(), Date: newer.Date}
		}
		if i+1 < len(pub) {
			older := pub[i+1]
			data.Older = &navReleaseView{Version: older.Version, Slug: older.Slug(), Date: older.Date}
		}

		var detailBuf bytes.Buffer
		if err := detailTmpl.Execute(&detailBuf, data); err != nil {
			return fmt.Errorf("changelog: render %s: %w", r.Slug(), err)
		}
		verDir := filepath.Join(outDir, r.Slug())
		if err := os.MkdirAll(verDir, 0o755); err != nil {
			return fmt.Errorf("changelog: mkdir %s: %w", verDir, err)
		}
		if err := os.WriteFile(filepath.Join(verDir, "index.html"), detailBuf.Bytes(), 0o644); err != nil {
			return fmt.Errorf("changelog: write %s/index.html: %w", r.Slug(), err)
		}
	}

	return nil
}

type sectionTagView struct {
	Title string
	Class string
	Count int
}

type indexReleaseView struct {
	Version   string
	Slug      string
	Date      string
	Latest    bool
	LeadHTML  template.HTML
	Tags      []sectionTagView
	ItemCount int
}

type indexPageData struct {
	LatestVersion string
	LatestSlug    string
	Releases      []indexReleaseView
	Canonical     string
	RepoURL       string
}

type detailSectionView struct {
	Title string
	Class string
	Items []template.HTML
}

type navReleaseView struct {
	Version string
	Slug    string
	Date    string
}

type detailPageData struct {
	Version    string
	Slug       string
	Date       string
	Latest     bool
	Summary    string
	LeadHTML   template.HTML
	Sections   []detailSectionView
	Newer      *navReleaseView
	Older      *navReleaseView
	Canonical  string
	ReleaseURL string
	RepoURL    string
}

func sectionClass(title string) string {
	switch strings.ToLower(strings.TrimSpace(title)) {
	case "added":
		return "tag-added"
	case "performance":
		return "tag-perf"
	case "fixed":
		return "tag-fixed"
	case "changed":
		return "tag-changed"
	default:
		return "tag-default"
	}
}

// renderInlineHTML converts inline Markdown (**bold**, `code`, [label](url))
// into strictly HTML-escaped safe HTML.
func renderInlineHTML(src string) template.HTML {
	var b strings.Builder
	b.Grow(len(src) + 16)
	for i := 0; i < len(src); {
		switch src[i] {
		case '`':
			end := strings.IndexByte(src[i+1:], '`')
			if end > 0 {
				b.WriteString("<code>")
				b.WriteString(html.EscapeString(src[i+1 : i+1+end]))
				b.WriteString("</code>")
				i += end + 2
				continue
			}
		case '*':
			if strings.HasPrefix(src[i:], "**") {
				end := strings.Index(src[i+2:], "**")
				if end > 0 {
					b.WriteString("<strong>")
					b.WriteString(string(renderInlineHTML(src[i+2 : i+2+end])))
					b.WriteString("</strong>")
					i += end + 4
					continue
				}
			}
		case '[':
			closeBracket := strings.IndexByte(src[i+1:], ']')
			if closeBracket > 0 {
				after := i + 1 + closeBracket + 1
				if after < len(src) && src[after] == '(' {
					closeParen := strings.IndexByte(src[after+1:], ')')
					if closeParen > 0 {
						label := src[i+1 : i+1+closeBracket]
						href := strings.TrimSpace(src[after+1 : after+1+closeParen])
						if isSafeURL(href) {
							b.WriteString(`<a class="inline-link" href="`)
							b.WriteString(html.EscapeString(href))
							b.WriteString(`"`)
							if strings.HasPrefix(href, "http://") || strings.HasPrefix(href, "https://") {
								b.WriteString(` target="_blank" rel="noopener"`)
							}
							b.WriteString(`>`)
							b.WriteString(string(renderInlineHTML(label)))
							b.WriteString(`</a>`)
							i = after + 1 + closeParen + 1
							continue
						}
					}
				}
			}
		}
		b.WriteString(html.EscapeString(src[i : i+1]))
		i++
	}
	return template.HTML(b.String())
}

func isSafeURL(raw string) bool {
	return strings.HasPrefix(raw, "https://") ||
		strings.HasPrefix(raw, "http://") ||
		strings.HasPrefix(raw, "/")
}

const sharedCSS = `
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

      --tag-added-bg: #E9F0FC;
      --tag-added-ink: #1644A0;
      --tag-perf-bg: #ECFDF5;
      --tag-perf-ink: #065F46;
      --tag-fixed-bg: #FEF3C7;
      --tag-fixed-ink: #92400E;
      --tag-changed-bg: #F2ECE0;
      --tag-changed-ink: #334155;

      --line: rgba(14, 22, 41, 0.14);
      --line-strong: #0E1629;

      --radius: 2px;
      --shadow-sm: 2px 2px 0 var(--ink);
      --shadow-md: 4px 4px 0 var(--ink);
      --shadow-lg: 6px 6px 0 var(--ink);

      --font-sans: -apple-system, BlinkMacSystemFont, "SF Pro Display", "SF Pro Text", "Segoe UI", system-ui, sans-serif;
      --font-mono: "SF Mono", ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
      --container: 1020px;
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
      line-height: 1.6;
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
      background: rgba(250, 247, 240, 0.94);
      backdrop-filter: blur(12px);
      -webkit-backdrop-filter: blur(12px);
      border-bottom: 2px solid var(--ink);
    }

    .nav-inner {
      height: 64px;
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
      font-size: 17px;
      letter-spacing: -0.02em;
      color: var(--ink);
    }

    .brand img { width: 30px; height: 30px; flex-shrink: 0; }

    .nav-links {
      display: flex;
      align-items: center;
      gap: 24px;
      font-size: 14px;
      font-weight: 500;
      color: var(--ink-muted);
    }

    .nav-links a { transition: color 0.14s ease; }
    .nav-links a:hover, .nav-links a[aria-current="page"] { color: var(--accent); font-weight: 600; }

    .btn {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      gap: 8px;
      height: 40px;
      padding: 0 18px;
      border-radius: var(--radius);
      font-family: var(--font-sans);
      font-size: 14px;
      font-weight: 600;
      letter-spacing: -0.01em;
      border: 2px solid var(--ink);
      cursor: pointer;
      white-space: nowrap;
      box-shadow: var(--shadow-sm);
      transition: transform 0.12s ease, box-shadow 0.12s ease, background-color 0.14s ease;
    }

    .btn:hover { transform: translate(-1px, -1px); box-shadow: 3px 3px 0 var(--ink); }
    .btn:active { transform: translate(1px, 1px); box-shadow: 1px 1px 0 var(--ink); }
    .btn-sm { height: 34px; padding: 0 14px; font-size: 13px; }
    .btn-primary { background: var(--accent); color: var(--accent-ink); }
    .btn-primary:hover { background: var(--accent-hover); }
    .btn-secondary { background: var(--surface); color: var(--ink); }
    .btn-secondary:hover { background: var(--bg-ivory); }

    .inline-link {
      color: var(--accent);
      text-decoration: underline;
      text-decoration-thickness: 1.5px;
      text-underline-offset: 3px;
    }
    .inline-link:hover { color: var(--accent-hover); }

    .page-header { padding: 48px 0 36px; }

    .breadcrumb {
      display: flex;
      align-items: center;
      gap: 8px;
      font-family: var(--font-mono);
      font-size: 12.5px;
      color: var(--ink-subtle);
      margin-bottom: 18px;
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
      margin-bottom: 10px;
    }

    .header-row {
      display: flex;
      align-items: flex-end;
      justify-content: space-between;
      gap: 24px;
      flex-wrap: wrap;
    }

    .page-title {
      margin: 0;
      font-size: clamp(32px, 4.5vw, 46px);
      font-weight: 750;
      letter-spacing: -0.035em;
      line-height: 1.06;
      color: var(--ink);
    }

    .page-sub {
      margin: 12px 0 0;
      font-size: 16.5px;
      color: var(--ink-muted);
      max-width: 660px;
    }

    .header-actions {
      display: flex;
      align-items: center;
      gap: 10px;
      flex-wrap: wrap;
    }

    .badge {
      display: inline-flex;
      align-items: center;
      padding: 2px 8px;
      border-radius: var(--radius);
      border: 1.5px solid var(--ink);
      font-family: var(--font-mono);
      font-size: 11px;
      font-weight: 700;
      letter-spacing: 0.06em;
      text-transform: uppercase;
      line-height: 1.4;
    }
    .badge-latest { background: var(--accent); color: var(--accent-ink); }
    .badge-ver { background: var(--bg-ivory); color: var(--ink); font-size: 13px; padding: 3px 10px; text-transform: none; }

    .tag {
      display: inline-flex;
      align-items: center;
      gap: 5px;
      padding: 2px 8px;
      border-radius: var(--radius);
      border: 1px solid rgba(14, 22, 41, 0.22);
      font-family: var(--font-mono);
      font-size: 11.5px;
      font-weight: 600;
      line-height: 1.4;
    }
    .tag-added { background: var(--tag-added-bg); color: var(--tag-added-ink); }
    .tag-perf { background: var(--tag-perf-bg); color: var(--tag-perf-ink); }
    .tag-fixed { background: var(--tag-fixed-bg); color: var(--tag-fixed-ink); }
    .tag-changed, .tag-default { background: var(--tag-changed-bg); color: var(--tag-changed-ink); }

    .content-band { padding: 40px 0 64px; }

    /* Index cards */
    .release-list {
      display: flex;
      flex-direction: column;
      gap: 20px;
    }

    .release-card {
      background: var(--surface);
      border: 2px solid var(--ink);
      border-radius: var(--radius);
      box-shadow: var(--shadow-md);
      padding: 26px 28px;
      transition: transform 0.14s ease, box-shadow 0.14s ease;
    }

    .release-card:hover {
      transform: translate(-1px, -1px);
      box-shadow: 5px 5px 0 var(--ink);
    }

    .release-card-top {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 12px;
      flex-wrap: wrap;
      margin-bottom: 12px;
    }

    .release-card-heading {
      display: flex;
      align-items: center;
      gap: 10px;
      flex-wrap: wrap;
    }

    .release-card h2 {
      margin: 0;
      font-size: 22px;
      font-weight: 700;
      letter-spacing: -0.025em;
    }
    .release-card h2 a:hover { color: var(--accent); }

    .release-date {
      font-family: var(--font-mono);
      font-size: 13px;
      color: var(--ink-subtle);
    }

    .release-summary {
      margin: 0 0 18px;
      font-size: 15.5px;
      color: var(--ink-muted);
      line-height: 1.6;
    }

    .release-card-foot {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 14px;
      flex-wrap: wrap;
      padding-top: 14px;
      border-top: 1px dashed var(--line);
    }

    .tag-row {
      display: flex;
      align-items: center;
      gap: 8px;
      flex-wrap: wrap;
    }

    .read-link {
      font-family: var(--font-mono);
      font-size: 13px;
      font-weight: 700;
      color: var(--accent);
      display: inline-flex;
      align-items: center;
      gap: 4px;
    }
    .read-link:hover { color: var(--accent-hover); text-decoration: underline; }

    /* Detail view */
    .detail-meta {
      display: flex;
      align-items: center;
      gap: 10px;
      flex-wrap: wrap;
      margin-bottom: 10px;
    }

    .notes-card {
      background: var(--surface);
      border: 2px solid var(--ink);
      border-radius: var(--radius);
      box-shadow: var(--shadow-md);
      padding: 32px 34px;
    }

    .notes-section + .notes-section {
      margin-top: 28px;
      padding-top: 24px;
      border-top: 1px dashed var(--line);
    }

    .notes-section-head {
      display: flex;
      align-items: center;
      gap: 10px;
      margin: 0 0 14px;
    }

    .notes-section h2 {
      margin: 0;
      font-size: 13px;
      font-weight: 700;
      letter-spacing: 0.04em;
      text-transform: uppercase;
    }

    .notes-list {
      list-style: none;
      margin: 0;
      padding: 0;
      display: flex;
      flex-direction: column;
      gap: 12px;
    }

    .notes-list li {
      position: relative;
      padding-left: 20px;
      color: var(--ink);
      line-height: 1.65;
    }

    .notes-list li::before {
      content: "";
      position: absolute;
      left: 0;
      top: 10px;
      width: 6px;
      height: 6px;
      background: var(--accent);
    }

    code {
      font-family: var(--font-mono);
      font-size: 0.88em;
      background: var(--surface-recessed);
      border: 1px solid rgba(14, 22, 41, 0.14);
      border-radius: var(--radius);
      padding: 1px 5px;
      color: var(--ink);
    }

    .pager {
      margin-top: 28px;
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
    .pager-title { font-weight: 700; font-size: 16px; color: var(--accent); }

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

    @media (max-width: 720px) {
      .nav-links { display: none; }
      .release-card { padding: 20px; }
      .notes-card { padding: 22px 20px; }
      .pager { grid-template-columns: 1fr; }
      .pager-card.pager-next { grid-column: 1; text-align: left; }
    }
`

var indexTmpl = template.Must(template.New("changelog-index").Parse(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>Changelog · Pica</title>
  <meta name="description" content="Release notes and version history for Pica, a small, fast native photo viewer built in Go." />
  <meta name="theme-color" content="#FAF7F0" />
  <link rel="canonical" href="{{.Canonical}}" />
  <link rel="icon" href="../favicon.png" type="image/png" />
  <link rel="apple-touch-icon" href="../assets/pica-icon.png" />
  <meta property="og:type" content="website" />
  <meta property="og:url" content="{{.Canonical}}" />
  <meta property="og:title" content="Changelog · Pica" />
  <meta property="og:description" content="Release notes and version history for Pica." />
  <style>` + sharedCSS + `</style>
</head>
<body>
  <header class="site-nav">
    <div class="container nav-inner">
      <a href="../" class="brand">
        <img class="pixel-art" src="../assets/magpie-sprite.png" alt="Pica pixel magpie icon" width="30" height="30" />
        <span>Pica</span>
      </a>
      <nav class="nav-links" aria-label="Primary">
        <a href="../#views">Views</a>
        <a href="../#speed">Speed</a>
        <a href="../#download">Platforms</a>
        <a href="./" aria-current="page">Changelog</a>
        <a href="{{.RepoURL}}" target="_blank" rel="noopener">GitHub</a>
      </nav>
      <a class="btn btn-primary btn-sm" href="../#download">Download</a>
    </div>
  </header>

  <main>
    <section class="page-header">
      <div class="container">
        <div class="breadcrumb">
          <a href="../">Home</a>
          <span aria-hidden="true">/</span>
          <span>Changelog</span>
        </div>
        <div class="header-row">
          <div>
            <span class="eyebrow">Release Notes</span>
            <h1 class="page-title">Changelog</h1>
            <p class="page-sub">Every Pica release, newest first. Open any version for the full breakdown of features, speedups, and fixes.</p>
          </div>
          <div class="header-actions">
            <a class="btn btn-primary" href="{{.LatestSlug}}/">Latest: v{{.LatestVersion}}</a>
            <a class="btn btn-secondary" href="{{.RepoURL}}/releases" target="_blank" rel="noopener">GitHub Releases</a>
          </div>
        </div>
      </div>
    </section>

    <div class="pixel-rule" aria-hidden="true"></div>

    <section class="content-band">
      <div class="container">
        <div class="release-list">
          {{- range .Releases}}
          <article class="release-card">
            <div class="release-card-top">
              <div class="release-card-heading">
                <h2><a href="{{.Slug}}/">Pica {{.Version}}</a></h2>
                {{- if .Latest}}<span class="badge badge-latest">Latest</span>{{end}}
              </div>
              {{- if .Date}}<time class="release-date" datetime="{{.Date}}">{{.Date}}</time>{{end}}
            </div>
            {{- if .LeadHTML}}<p class="release-summary">{{.LeadHTML}}</p>{{end}}
            <div class="release-card-foot">
              <div class="tag-row">
                {{- range .Tags}}
                <span class="tag {{.Class}}">{{.Title}} · {{.Count}}</span>
                {{- end}}
              </div>
              <a class="read-link" href="{{.Slug}}/">Read {{.Slug}} notes →</a>
            </div>
          </article>
          {{- end}}
        </div>
      </div>
    </section>
  </main>

  <footer class="site-footer">
    <div class="container footer-inner">
      <div class="footer-brand">
        <img class="pixel-art" src="../assets/magpie-sprite.png" alt="Pica icon" width="24" height="24" />
        <span>Pica by <a class="inline-link" href="https://flintwright.com">Flintwright</a></span>
      </div>
      <div class="footer-links">
        <a href="../">Home</a>
        <a href="./">Changelog</a>
        <a href="{{.RepoURL}}" target="_blank" rel="noopener">GitHub</a>
        <a href="{{.RepoURL}}/releases" target="_blank" rel="noopener">Releases</a>
      </div>
    </div>
  </footer>
</body>
</html>
`))

var detailTmpl = template.Must(template.New("changelog-detail").Parse(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>Pica {{.Version}} Release Notes · Pica</title>
  <meta name="description" content="{{.Summary}}" />
  <meta name="theme-color" content="#FAF7F0" />
  <link rel="canonical" href="{{.Canonical}}" />
  <link rel="icon" href="../../favicon.png" type="image/png" />
  <link rel="apple-touch-icon" href="../../assets/pica-icon.png" />
  <meta property="og:type" content="article" />
  <meta property="og:url" content="{{.Canonical}}" />
  <meta property="og:title" content="Pica {{.Version}} Release Notes" />
  <meta property="og:description" content="{{.Summary}}" />
  <style>` + sharedCSS + `</style>
</head>
<body>
  <header class="site-nav">
    <div class="container nav-inner">
      <a href="../../" class="brand">
        <img class="pixel-art" src="../../assets/magpie-sprite.png" alt="Pica pixel magpie icon" width="30" height="30" />
        <span>Pica</span>
      </a>
      <nav class="nav-links" aria-label="Primary">
        <a href="../../#views">Views</a>
        <a href="../../#speed">Speed</a>
        <a href="../../#download">Platforms</a>
        <a href="../" aria-current="page">Changelog</a>
        <a href="{{.RepoURL}}" target="_blank" rel="noopener">GitHub</a>
      </nav>
      <a class="btn btn-primary btn-sm" href="../../#download">Download</a>
    </div>
  </header>

  <main>
    <section class="page-header">
      <div class="container">
        <div class="breadcrumb">
          <a href="../../">Home</a>
          <span aria-hidden="true">/</span>
          <a href="../">Changelog</a>
          <span aria-hidden="true">/</span>
          <span>{{.Slug}}</span>
        </div>
        <div class="header-row">
          <div>
            <div class="detail-meta">
              <span class="badge badge-ver">{{.Slug}}</span>
              {{- if .Latest}}<span class="badge badge-latest">Latest</span>{{end}}
              {{- if .Date}}<time class="release-date" datetime="{{.Date}}">{{.Date}}</time>{{end}}
            </div>
            <h1 class="page-title">Pica {{.Version}}</h1>
            {{- if .LeadHTML}}<p class="page-sub">{{.LeadHTML}}</p>{{end}}
          </div>
          <div class="header-actions">
            <a class="btn btn-primary" href="../../#download">Download</a>
            <a class="btn btn-secondary" href="{{.ReleaseURL}}" target="_blank" rel="noopener">GitHub Release</a>
          </div>
        </div>
      </div>
    </section>

    <div class="pixel-rule" aria-hidden="true"></div>

    <section class="content-band">
      <div class="container">
        <article class="notes-card">
          {{- range .Sections}}
          <section class="notes-section">
            <h2 class="notes-section-head"><span class="tag {{.Class}}">{{.Title}}</span></h2>
            <ul class="notes-list">
              {{- range .Items}}
              <li>{{.}}</li>
              {{- end}}
            </ul>
          </section>
          {{- end}}
        </article>

        <nav class="pager" aria-label="Release navigation">
          {{- if .Older}}
          <a class="pager-card" href="../{{.Older.Slug}}/">
            <span class="pager-label">← Previous release</span>
            <span class="pager-title">Pica {{.Older.Version}}</span>
          </a>
          {{- end}}
          {{- if .Newer}}
          <a class="pager-card pager-next" href="../{{.Newer.Slug}}/">
            <span class="pager-label">Next release →</span>
            <span class="pager-title">Pica {{.Newer.Version}}</span>
          </a>
          {{- end}}
        </nav>
      </div>
    </section>
  </main>

  <footer class="site-footer">
    <div class="container footer-inner">
      <div class="footer-brand">
        <img class="pixel-art" src="../../assets/magpie-sprite.png" alt="Pica icon" width="24" height="24" />
        <span>Pica by <a class="inline-link" href="https://flintwright.com">Flintwright</a></span>
      </div>
      <div class="footer-links">
        <a href="../../">Home</a>
        <a href="../">All releases</a>
        <a href="{{.RepoURL}}" target="_blank" rel="noopener">GitHub</a>
        <a href="{{.ReleaseURL}}" target="_blank" rel="noopener">{{.Slug}} on GitHub</a>
      </div>
    </div>
  </footer>
</body>
</html>
`))
