// Package manual parses Pica's docs/manual Markdown chapters and generates the
// static /manual documentation site for pica.flintwright.com.
package manual

import (
	"bytes"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
)

// Heading represents an h2/h3 section heading extracted for on-page navigation.
type Heading struct {
	ID    string
	Text  string
	Level int
}

// Page represents one chapter (or the overview README) in docs/manual.
type Page struct {
	Slug        string
	Title       string
	Description string
	Order       int
	IsIndex     bool
	Filename    string
	Markdown    string
	BodyHTML    template.HTML
	Headings    []Heading
	Images      []string
	InternalMDs []string
}

// URLPath returns the site-relative canonical path for the page.
func (p Page) URLPath() string {
	if p.IsIndex {
		return "/manual/"
	}
	return "/manual/" + p.Slug + "/"
}

// LoadDir reads and renders all Markdown chapters in dir, sorted by frontmatter
// order (then slug).
func LoadDir(dir string) ([]Page, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("manual: read %s: %w", dir, err)
	}

	var pages []Page
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, fmt.Errorf("manual: read %s: %w", e.Name(), err)
		}
		p, err := ParsePage(e.Name(), string(raw))
		if err != nil {
			return nil, fmt.Errorf("manual: parse %s: %w", e.Name(), err)
		}
		pages = append(pages, p)
	}
	if len(pages) == 0 {
		return nil, fmt.Errorf("manual: no markdown chapters found in %s", dir)
	}

	sort.Slice(pages, func(i, j int) bool {
		if pages[i].IsIndex != pages[j].IsIndex {
			return pages[i].IsIndex
		}
		if pages[i].Order != pages[j].Order {
			return pages[i].Order < pages[j].Order
		}
		return pages[i].Slug < pages[j].Slug
	})
	return pages, nil
}

// CheckDir validates that every chapter parses cleanly, has metadata, references
// only existing images, and links only to existing chapters.
func CheckDir(dir string) error {
	pages, err := LoadDir(dir)
	if err != nil {
		return err
	}
	known := make(map[string]bool, len(pages))
	hasIndex := false
	for _, p := range pages {
		known[strings.ToLower(p.Filename)] = true
		if p.IsIndex {
			hasIndex = true
		}
		if strings.TrimSpace(p.Title) == "" {
			return fmt.Errorf("manual: %s is missing frontmatter title", p.Filename)
		}
		if strings.TrimSpace(p.Description) == "" {
			return fmt.Errorf("manual: %s is missing frontmatter description", p.Filename)
		}
		for _, img := range p.Images {
			clean := filepath.Clean(filepath.Join(dir, img))
			if _, err := os.Stat(clean); err != nil {
				return fmt.Errorf("manual: %s references missing image %q", p.Filename, img)
			}
		}
	}
	if !hasIndex {
		return fmt.Errorf("manual: missing README.md overview page in %s", dir)
	}
	for _, p := range pages {
		for _, target := range p.InternalMDs {
			if !known[strings.ToLower(target)] {
				return fmt.Errorf("manual: %s links to unknown chapter %q", p.Filename, target)
			}
		}
	}
	return nil
}

// ParsePage parses frontmatter and Markdown content for one manual file.
func ParsePage(filename, src string) (Page, error) {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	meta, body, err := splitFrontmatter(src)
	if err != nil {
		return Page{}, err
	}

	isIndex := strings.EqualFold(filename, "README.md")
	slug := strings.TrimSuffix(filename, filepath.Ext(filename))
	if isIndex {
		slug = ""
	}

	order := 0
	if rawOrder, ok := meta["order"]; ok && rawOrder != "" {
		n, err := strconv.Atoi(rawOrder)
		if err != nil {
			return Page{}, fmt.Errorf("invalid order %q: %w", rawOrder, err)
		}
		order = n
	}

	// Strip the leading H1 from body because the page template renders the
	// hero header with the title and description.
	body = stripLeadingH1(body)

	// Rewrite relative Markdown links and image paths before rendering.
	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
		goldmark.WithRendererOptions(html.WithUnsafe()),
	)

	sourceBytes := []byte(body)
	doc := md.Parser().Parse(text.NewReader(sourceBytes))

	var headings []Heading
	var images []string
	var internalMDs []string

	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *ast.Heading:
			if node.Level == 2 {
				id := ""
				if v, ok := node.AttributeString("id"); ok {
					switch tv := v.(type) {
					case []byte:
						id = string(tv)
					case string:
						id = tv
					}
				}
				txt := strings.TrimSpace(extractPlainText(node, sourceBytes))
				if id != "" && txt != "" {
					headings = append(headings, Heading{ID: id, Text: txt, Level: node.Level})
				}
			}
		case *ast.Link:
			dest := string(node.Destination)
			if rewritten, mdFile, ok := rewriteManualLink(dest); ok {
				node.Destination = []byte(rewritten)
				if mdFile != "" {
					internalMDs = append(internalMDs, mdFile)
				}
			}
		case *ast.Image:
			dest := string(node.Destination)
			if relImg, rewritten, ok := rewriteManualImage(dest); ok {
				images = append(images, relImg)
				node.Destination = []byte(rewritten)
			}
		}
		return ast.WalkContinue, nil
	})

	var htmlBuf bytes.Buffer
	if err := md.Renderer().Render(&htmlBuf, sourceBytes, doc); err != nil {
		return Page{}, fmt.Errorf("render markdown: %w", err)
	}
	rendered := enhanceHTML(htmlBuf.String())

	return Page{
		Slug:        slug,
		Title:       meta["title"],
		Description: meta["description"],
		Order:       order,
		IsIndex:     isIndex,
		Filename:    filename,
		Markdown:    body,
		BodyHTML:    template.HTML(rendered),
		Headings:    headings,
		Images:      images,
		InternalMDs: internalMDs,
	}, nil
}

func splitFrontmatter(src string) (map[string]string, string, error) {
	meta := make(map[string]string)
	if !strings.HasPrefix(src, "---\n") {
		return meta, src, nil
	}
	rest := src[4:]
	end := strings.Index(rest, "\n---\n")
	if end < 0 {
		return nil, "", fmt.Errorf("unterminated YAML frontmatter")
	}
	block := rest[:end]
	body := strings.TrimLeft(rest[end+5:], "\n")
	for _, line := range strings.Split(block, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		v = strings.Trim(v, `"'`)
		meta[k] = v
	}
	return meta, body, nil
}

func stripLeadingH1(body string) string {
	trimmed := strings.TrimLeft(body, "\n")
	if !strings.HasPrefix(trimmed, "# ") {
		return body
	}
	if idx := strings.IndexByte(trimmed, '\n'); idx >= 0 {
		return strings.TrimLeft(trimmed[idx+1:], "\n")
	}
	return ""
}

func extractPlainText(n ast.Node, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(cur ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch t := cur.(type) {
		case *ast.Text:
			b.Write(t.Segment.Value(src))
		case *ast.CodeSpan:
			for c := t.FirstChild(); c != nil; c = c.NextSibling() {
				if txt, ok := c.(*ast.Text); ok {
					b.Write(txt.Segment.Value(src))
				}
			}
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

func rewriteManualLink(dest string) (rewritten, mdFile string, ok bool) {
	if strings.HasPrefix(dest, "http://") || strings.HasPrefix(dest, "https://") || strings.HasPrefix(dest, "#") || strings.HasPrefix(dest, "/") {
		return "", "", false
	}
	pathPart, frag, hasFrag := strings.Cut(dest, "#")
	clean := strings.TrimPrefix(pathPart, "./")
	if !strings.HasSuffix(strings.ToLower(clean), ".md") {
		return "", "", false
	}
	if strings.Contains(clean, "/") {
		return "", "", false
	}
	target := "/manual/"
	if !strings.EqualFold(clean, "README.md") {
		slug := strings.TrimSuffix(clean, filepath.Ext(clean))
		target = "/manual/" + slug + "/"
	}
	if hasFrag && frag != "" {
		target += "#" + frag
	}
	return target, clean, true
}

func rewriteManualImage(dest string) (relImg, rewritten string, ok bool) {
	if strings.HasPrefix(dest, "http://") || strings.HasPrefix(dest, "https://") || strings.HasPrefix(dest, "/") {
		return "", "", false
	}
	clean := strings.TrimPrefix(dest, "./")
	return clean, "/manual/" + clean, true
}

var (
	reStandaloneImg = regexp.MustCompile(`<p><img src="([^"]+)" alt="([^"]*)"(?:\s*/)?></p>`)
	reTableOpen     = regexp.MustCompile(`<table>`)
	reTableClose    = regexp.MustCompile(`</table>`)
)

func enhanceHTML(src string) string {
	// Wrap standalone paragraph images in semantic <figure> with caption when alt is non-empty.
	out := reStandaloneImg.ReplaceAllStringFunc(src, func(m string) string {
		parts := reStandaloneImg.FindStringSubmatch(m)
		if len(parts) != 3 {
			return m
		}
		imgSrc, alt := parts[1], parts[2]
		if alt == "" {
			return fmt.Sprintf(`<figure class="manual-figure"><img src="%s" alt="" loading="lazy" /></figure>`, imgSrc)
		}
		return fmt.Sprintf(`<figure class="manual-figure"><img src="%s" alt="%s" loading="lazy" /><figcaption>%s</figcaption></figure>`, imgSrc, alt, alt)
	})
	// Wrap tables in responsive horizontal scroll wrapper.
	out = reTableOpen.ReplaceAllString(out, `<div class="table-wrap"><table>`)
	out = reTableClose.ReplaceAllString(out, `</table></div>`)
	return out
}
