// Package changelog parses Pica's CHANGELOG.md into structured releases for
// in-app Release Notes, automated release pipelines, and the static website.
package changelog

import (
	"fmt"
	"strings"
)

// Section groups change items under a Keep a Changelog heading (Added, Changed,
// Performance, Fixed, etc.).
type Section struct {
	Title string
	Items []string
}

// Release represents one version section in CHANGELOG.md.
type Release struct {
	Version    string
	Date       string
	Unreleased bool
	Lead       string
	Sections   []Section
	Body       string
}

// Slug returns the canonical URL slug for a release (for example "v0.1.5").
func (r Release) Slug() string {
	if r.Unreleased {
		return "unreleased"
	}
	return "v" + r.Version
}

// Summary returns a single-line plain-text summary suitable for index listings.
func (r Release) Summary() string {
	if r.Lead != "" {
		return stripInlineMarkdown(r.Lead)
	}
	for _, s := range r.Sections {
		if len(s.Items) > 0 {
			return stripInlineMarkdown(s.Items[0])
		}
	}
	return ""
}

// ItemCount returns the total number of bullet items across all sections.
func (r Release) ItemCount() int {
	n := 0
	for _, s := range r.Sections {
		n += len(s.Items)
	}
	return n
}

// NormalizeVersion strips surrounding whitespace and any leading "v" prefix.
func NormalizeVersion(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	return strings.TrimSpace(v)
}

// Parse parses a Keep a Changelog formatted Markdown document into releases in
// the order they appear (typically newest first).
func Parse(src string) ([]Release, error) {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")

	type rawRelease struct {
		rel   Release
		lines []string
	}
	var raw []rawRelease
	cur := -1

	for _, line := range lines {
		if strings.HasPrefix(line, "## ") {
			rel, ok := parseReleaseHeading(strings.TrimSpace(line[3:]))
			if ok {
				raw = append(raw, rawRelease{rel: rel})
				cur = len(raw) - 1
				continue
			}
		}
		if cur >= 0 {
			raw[cur].lines = append(raw[cur].lines, line)
		}
	}

	if len(raw) == 0 {
		return nil, fmt.Errorf("changelog: no release headings found")
	}

	out := make([]Release, 0, len(raw))
	for _, rr := range raw {
		rel := rr.rel
		rel.Body = strings.TrimSpace(strings.Join(rr.lines, "\n"))
		rel.Lead, rel.Sections = parseReleaseBody(rr.lines)
		out = append(out, rel)
	}
	return out, nil
}

// Published returns all non-unreleased entries from releases.
func Published(releases []Release) []Release {
	out := make([]Release, 0, len(releases))
	for _, r := range releases {
		if !r.Unreleased {
			out = append(out, r)
		}
	}
	return out
}

// Find looks up a release by version (accepting "0.1.5" or "v0.1.5").
func Find(releases []Release, version string) (Release, bool) {
	want := NormalizeVersion(version)
	if want == "" {
		return Release{}, false
	}
	for _, r := range releases {
		if !r.Unreleased && NormalizeVersion(r.Version) == want {
			return r, true
		}
	}
	return Release{}, false
}

// RenderReleaseMarkdown returns the clean Markdown body for a single release,
// suitable for NSGo's -release-notes appcast feed and GitHub Releases.
func RenderReleaseMarkdown(r Release) string {
	return strings.TrimSpace(r.Body)
}

// RenderViewerMarkdown renders all published releases into a single Markdown
// document suitable for Pica's in-app Release Notes viewer.
func RenderViewerMarkdown(releases []Release) string {
	pub := Published(releases)
	var b strings.Builder
	for i, r := range pub {
		if i > 0 {
			b.WriteString("\n\n---\n\n")
		}
		b.WriteString("## Pica ")
		b.WriteString(r.Version)
		if r.Date != "" {
			b.WriteString(" · ")
			b.WriteString(r.Date)
		}
		if body := strings.TrimSpace(r.Body); body != "" {
			b.WriteString("\n\n")
			b.WriteString(body)
		}
	}
	return b.String()
}

func parseReleaseHeading(heading string) (Release, bool) {
	// Accept forms like:
	//   [Unreleased]
	//   [0.1.5] - 2026-11-30
	//   [v0.1.5] - 2026-11-30
	//   0.1.5 - 2026-11-30
	label := heading
	date := ""
	if idx := strings.Index(heading, " - "); idx >= 0 {
		label = strings.TrimSpace(heading[:idx])
		date = strings.TrimSpace(heading[idx+3:])
	} else if idx := strings.Index(heading, " — "); idx >= 0 {
		label = strings.TrimSpace(heading[:idx])
		date = strings.TrimSpace(heading[idx+len(" — "):])
	}
	label = strings.TrimPrefix(label, "[")
	label = strings.TrimSuffix(label, "]")
	label = strings.TrimSpace(label)
	if label == "" {
		return Release{}, false
	}
	if strings.EqualFold(label, "unreleased") {
		return Release{Version: "Unreleased", Unreleased: true}, true
	}
	ver := NormalizeVersion(label)
	if ver == "" {
		return Release{}, false
	}
	return Release{Version: ver, Date: date}, true
}

func parseReleaseBody(lines []string) (string, []Section) {
	var leadParts []string
	var sections []Section
	inSection := false

	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if strings.HasPrefix(trimmed, "### ") {
			title := strings.TrimSpace(trimmed[4:])
			sections = append(sections, Section{Title: title})
			inSection = true
			continue
		}
		if !inSection {
			if trimmed == "" {
				continue
			}
			if strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") {
				// Bullets directly under a version heading without a ### section.
				sections = append(sections, Section{Title: "Changes", Items: []string{strings.TrimSpace(trimmed[2:])}})
				inSection = true
				continue
			}
			leadParts = append(leadParts, trimmed)
			continue
		}
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") {
			cur := &sections[len(sections)-1]
			cur.Items = append(cur.Items, strings.TrimSpace(trimmed[2:]))
			continue
		}
		// Wrapped continuation line of the previous bullet item.
		cur := &sections[len(sections)-1]
		if len(cur.Items) > 0 {
			cur.Items[len(cur.Items)-1] += " " + trimmed
		}
	}

	return strings.Join(leadParts, " "), sections
}

func stripInlineMarkdown(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		switch s[i] {
		case '`':
			end := strings.IndexByte(s[i+1:], '`')
			if end >= 0 {
				b.WriteString(s[i+1 : i+1+end])
				i += end + 2
				continue
			}
		case '*':
			if strings.HasPrefix(s[i:], "**") {
				end := strings.Index(s[i+2:], "**")
				if end >= 0 {
					b.WriteString(stripInlineMarkdown(s[i+2 : i+2+end]))
					i += end + 4
					continue
				}
			}
		case '[':
			closeBracket := strings.IndexByte(s[i+1:], ']')
			if closeBracket >= 0 {
				after := i + 1 + closeBracket + 1
				if after < len(s) && s[after] == '(' {
					closeParen := strings.IndexByte(s[after+1:], ')')
					if closeParen >= 0 {
						b.WriteString(stripInlineMarkdown(s[i+1 : i+1+closeBracket]))
						i = after + 1 + closeParen + 1
						continue
					}
				}
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}
