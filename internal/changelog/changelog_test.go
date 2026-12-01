package changelog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleChangelog = `# Changelog

## [Unreleased]

## [0.2.0] - 2026-12-01

Faster browsing and release notes everywhere.

### Added
- Built-in **Release Notes** window with [site link](https://pica.flintwright.com/releases).
- Support for ` + "`-release-notes`" + ` in appcasts.

### Fixed
- Escaped <script>alert(1)</script> safely in HTML output.

## [0.1.0] - 2026-11-28

### Added
- Initial release.
`

func TestParseAndFind(t *testing.T) {
	releases, err := Parse(sampleChangelog)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(releases) != 3 {
		t.Fatalf("len(releases) = %d, want 3", len(releases))
	}
	if !releases[0].Unreleased {
		t.Fatalf("first entry should be Unreleased")
	}

	pub := Published(releases)
	if len(pub) != 2 {
		t.Fatalf("len(Published) = %d, want 2", len(pub))
	}

	r, ok := Find(releases, "v0.2.0")
	if !ok {
		t.Fatalf("Find(v0.2.0) returned false")
	}
	if r.Version != "0.2.0" || r.Date != "2026-12-01" || r.Slug() != "v0.2.0" {
		t.Fatalf("unexpected release metadata: %+v", r)
	}
	if r.Lead != "Faster browsing and release notes everywhere." {
		t.Fatalf("Lead = %q", r.Lead)
	}
	if len(r.Sections) != 2 || r.Sections[0].Title != "Added" || len(r.Sections[0].Items) != 2 {
		t.Fatalf("unexpected sections: %+v", r.Sections)
	}
	if r.ItemCount() != 3 {
		t.Fatalf("ItemCount = %d, want 3", r.ItemCount())
	}
	if _, ok := Find(releases, "0.2.0"); !ok {
		t.Fatalf("Find without leading v failed")
	}
	if _, ok := Find(releases, "Unreleased"); ok {
		t.Fatalf("Find should not match Unreleased")
	}
}

func TestRenderViewerMarkdown(t *testing.T) {
	releases, err := Parse(sampleChangelog)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	md := RenderViewerMarkdown(releases)
	for _, want := range []string{
		"## Pica 0.2.0 · 2026-12-01",
		"### Added",
		"---",
		"## Pica 0.1.0 · 2026-11-28",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("RenderViewerMarkdown missing %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, "Unreleased") {
		t.Fatalf("RenderViewerMarkdown should omit Unreleased:\n%s", md)
	}
}

func TestGenerateSiteTwoLevelsAndEscaping(t *testing.T) {
	releases, err := Parse(sampleChangelog)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	outDir := filepath.Join(t.TempDir(), "releases")
	if err := GenerateSite(releases, outDir); err != nil {
		t.Fatalf("GenerateSite: %v", err)
	}

	indexBytes, err := os.ReadFile(filepath.Join(outDir, "index.html"))
	if err != nil {
		t.Fatalf("read index.html: %v", err)
	}
	indexHTML := string(indexBytes)
	for _, want := range []string{
		`<title>Releases · Pica</title>`,
		`https://pica.flintwright.com/releases/`,
		`href="v0.2.0/"`,
		`href="v0.1.0/"`,
		`Pica 0.2.0`,
		`Latest`,
		`Added · 2`,
	} {
		if !strings.Contains(indexHTML, want) {
			t.Fatalf("index.html missing %q", want)
		}
	}
	for _, unwanted := range []string{`#views`, `#speed`, `#download`, `>Changelog<`} {
		if strings.Contains(indexHTML, unwanted) {
			t.Fatalf("index.html should not contain %q", unwanted)
		}
	}

	detailBytes, err := os.ReadFile(filepath.Join(outDir, "v0.2.0", "index.html"))
	if err != nil {
		t.Fatalf("read v0.2.0/index.html: %v", err)
	}
	detailHTML := string(detailBytes)
	for _, want := range []string{
		`https://pica.flintwright.com/releases/v0.2.0/`,
		`Pica 0.2.0`,
		`<strong>Release Notes</strong>`,
		`<code>-release-notes</code>`,
		`href="https://pica.flintwright.com/releases"`,
		`href="../v0.1.0/"`,
		`&lt;script&gt;alert(1)&lt;/script&gt;`,
	} {
		if !strings.Contains(detailHTML, want) {
			t.Fatalf("v0.2.0/index.html missing %q", want)
		}
	}
	for _, unwanted := range []string{`#views`, `#speed`, `#download`, `>Changelog<`} {
		if strings.Contains(detailHTML, unwanted) {
			t.Fatalf("v0.2.0/index.html should not contain %q", unwanted)
		}
	}
	if strings.Contains(detailHTML, "<script>alert(1)</script>") {
		t.Fatalf("raw script tag was not escaped")
	}

	olderBytes, err := os.ReadFile(filepath.Join(outDir, "v0.1.0", "index.html"))
	if err != nil {
		t.Fatalf("read v0.1.0/index.html: %v", err)
	}
	if !strings.Contains(string(olderBytes), `href="../v0.2.0/"`) {
		t.Fatalf("v0.1.0/index.html missing next-release link to v0.2.0")
	}
}

func TestRepoChangelogMatchesNsgoVersion(t *testing.T) {
	root := filepath.Join("..", "..")
	changelogBytes, err := os.ReadFile(filepath.Join(root, "CHANGELOG.md"))
	if err != nil {
		t.Fatalf("read CHANGELOG.md: %v", err)
	}
	releases, err := Parse(string(changelogBytes))
	if err != nil {
		t.Fatalf("Parse repo CHANGELOG.md: %v", err)
	}
	nsgoBytes, err := os.ReadFile(filepath.Join(root, "nsgo.yaml"))
	if err != nil {
		t.Fatalf("read nsgo.yaml: %v", err)
	}
	var version string
	for _, line := range strings.Split(string(nsgoBytes), "\n") {
		if after, ok := strings.CutPrefix(strings.TrimSpace(line), "version:"); ok {
			version = strings.TrimSpace(after)
			break
		}
	}
	if version == "" {
		t.Fatalf("could not find version in nsgo.yaml")
	}
	rel, ok := Find(releases, version)
	if !ok {
		t.Fatalf("CHANGELOG.md has no section for nsgo.yaml version %q", version)
	}
	if RenderReleaseMarkdown(rel) == "" {
		t.Fatalf("CHANGELOG.md section for %q is empty", version)
	}
	if err := GenerateSite(releases, filepath.Join(t.TempDir(), "changelog")); err != nil {
		t.Fatalf("GenerateSite on repo CHANGELOG.md: %v", err)
	}
}
