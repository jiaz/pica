package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/project"
)

func TestConfigurePreviewYAMLProducesValidNSGoConfig(t *testing.T) {
	repoRoot := filepath.Join("..", "..")
	src, err := os.ReadFile(filepath.Join(repoRoot, "nsgo.yaml"))
	if err != nil {
		t.Fatalf("read nsgo.yaml: %v", err)
	}

	got, err := configurePreviewYAML(string(src), previewConfigOptions{
		Feed:               "https://github.com/jiaz/pica/releases/download/preview",
		AppleIcon:          "assets/AppIcon-preview.icns",
		PNGIcon:            "assets/Icon-preview.png",
		AutomaticDownloads: true,
	})
	if err != nil {
		t.Fatalf("configurePreviewYAML: %v", err)
	}

	// Write into a temporary project directory with the repo's assets linked so
	// NSGo's strict project.Load validates the generated YAML and icon files end to end.
	tmp := t.TempDir()
	absAssets, err := filepath.Abs(filepath.Join(repoRoot, "assets"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(absAssets, filepath.Join(tmp, "assets")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "nsgo.yaml"), []byte(got), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := project.Load(tmp)
	if err != nil {
		t.Fatalf("project.Load rejected generated nsgo.yaml: %v\n%s", err, got)
	}
	if cfg.Updates.Feed != "https://github.com/jiaz/pica/releases/download/preview/" {
		t.Errorf("Updates.Feed = %q, want preview feed URL", cfg.Updates.Feed)
	}
	if !cfg.Updates.AutomaticDownloads {
		t.Error("Updates.AutomaticDownloads = false, want true")
	}
	if cfg.Updates.Key == "" {
		t.Error("Updates.Key was lost")
	}
	wantApple := filepath.Join(tmp, "assets", "AppIcon-preview.icns")
	if cfg.Icon.Apple != wantApple {
		t.Errorf("Icon.Apple = %q, want %q", cfg.Icon.Apple, wantApple)
	}
	wantPNG := filepath.Join(tmp, "assets", "Icon-preview.png")
	if cfg.Icon.PNG != wantPNG {
		t.Errorf("Icon.PNG = %q, want %q", cfg.Icon.PNG, wantPNG)
	}
}

func TestRenderPreviewNotesFormatsPRMerges(t *testing.T) {
	raw := strings.Join([]string{
		"41bc3a1999999999999999999999999999999999\x1fMerge pull request #41 from jiaz/fix-site\x1ffix(docs): keep the landing page within phone widths\n\nMore details\x1e",
		"9ec3b57888888888888888888888888888888888\x1ffeat(files): pin folders to sidebar\x1f\x1e",
	}, "\n")
	commits := parseGitLog(raw)
	if len(commits) != 2 {
		t.Fatalf("len(commits) = %d, want 2", len(commits))
	}

	md := renderPreviewNotes(previewNotesInput{
		Version: "0.1.7-preview.248",
		Build:   "248",
		SHA:     "41bc3a1999999999999999999999999999999999",
		Repo:    "jiaz/pica",
		BaseTag: "v0.1.7",
		BuiltAt: time.Date(2026, 12, 1, 14, 30, 0, 0, time.UTC),
		Commits: commits,
	})

	for _, want := range []string{
		"0.1.7-preview.248",
		"(build 248)",
		"https://github.com/jiaz/pica/commit/41bc3a1999999999999999999999999999999999",
		"### Changes since v0.1.7",
		"- fix(docs): keep the landing page within phone widths (#41)",
		"- feat(files): pin folders to sidebar (9ec3b57)",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("notes missing %q:\n%s", want, md)
		}
	}
}

func TestRenderPreviewNotesCollapsesDependencyUpdates(t *testing.T) {
	commits := []gitCommit{
		{SHA: "1111111", Subject: "Merge pull request #220 from jiaz/chore-upgrade-nsgo", Body: "chore(build): upgrade nsgo to bde129474a5b"},
		{SHA: "2222222", Subject: "chore(build): pin libpica_raw raw-ffi-7ab673d67629"},
		{SHA: "3333333", Subject: "Merge pull request #219 from jiaz/chore-upgrade-rawmakase", Body: "chore(build): upgrade rawmakase to 918ea1a2"},
		{SHA: "4444444", Subject: "chore(build): pin libpica_raw raw-ffi-8d32a454e186"},
		{SHA: "5555555", Subject: "Merge pull request #218 from jiaz/chore-upgrade-nsgo", Body: "chore(build): upgrade nsgo to e439035f90f5"},
		{SHA: "6666666", Subject: "Merge pull request #207 from jiaz/feat-clip-open-with", Body: "feat(files): offer Pica in Finder's Open With for clips"},
		{SHA: "7777777", Subject: "Merge pull request #199 from jiaz/chore-drop-nsgo-fork", Body: "chore(build): upgrade nsgo to ac60fb6 and drop the soft fork"},
		{SHA: "8888888", Subject: "Merge pull request #196 from jiaz/perf-defer-window-title", Body: "perf(viewer): set the window's title a frame after each step"},
	}

	md := renderPreviewNotes(previewNotesInput{
		Version:  "0.1.8-preview.574",
		Build:    "574",
		SHA:      "1111111abcdef",
		Repo:     "jiaz/pica",
		BaseTag:  "v0.1.8",
		BuiltAt:  time.Date(2026, 12, 28, 17, 7, 0, 0, time.UTC),
		Commits:  commits,
		MaxItems: 2,
	})

	for _, want := range []string{
		"### Changes since v0.1.8",
		"- feat(files): offer Pica in Finder's Open With for clips (#207)",
		"- chore(build): upgrade nsgo to ac60fb6 and drop the soft fork (#199)",
		"- …and [1 earlier change](https://github.com/jiaz/pica/compare/v0.1.8...1111111abcdef)",
		"### Dependency updates",
		"- `nsgo` updated to `bde129474a5b` (2 updates)",
		"- `libpica_raw` pinned to `raw-ffi-7ab673d67629` (2 updates)",
		"- `rawmakase` updated to `918ea1a2`",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("notes missing %q:\n%s", want, md)
		}
	}
	for _, unwanted := range []string{
		"upgrade nsgo to e439035f90f5",
		"raw-ffi-8d32a454e186",
		"perf(viewer): set the window's title",
	} {
		if strings.Contains(md, unwanted) {
			t.Errorf("notes unexpectedly contained %q:\n%s", unwanted, md)
		}
	}
}

func TestRenderPreviewNotesOnlyDependencyUpdates(t *testing.T) {
	commits := []gitCommit{
		{SHA: "1111111", Subject: "Merge pull request #220 from jiaz/chore-upgrade-nsgo", Body: "chore(build): upgrade nsgo to bde129474a5b"},
		{SHA: "2222222", Subject: "chore(build): pin libpica_raw raw-ffi-7ab673d67629"},
	}

	md := renderPreviewNotes(previewNotesInput{
		Version: "0.1.9-preview.1",
		Build:   "1",
		BaseTag: "v0.1.9",
		Commits: commits,
	})

	if strings.Contains(md, "No new commits") {
		t.Errorf("notes falsely reported no new commits:\n%s", md)
	}
	if strings.Contains(md, "### Dependency updates") {
		t.Errorf("expected dependency bullets directly under Changes heading when no other commits exist:\n%s", md)
	}
	for _, want := range []string{
		"### Changes since v0.1.9",
		"- `nsgo` updated to `bde129474a5b`",
		"- `libpica_raw` pinned to `raw-ffi-7ab673d67629`",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("notes missing %q:\n%s", want, md)
		}
	}
}

func TestPatchInstallScript(t *testing.T) {
	sample := `#!/bin/sh
#   curl -fsSL https://github.com/jiaz/pica/releases/latest/download/install.sh | sh
set -eu
repository='jiaz/pica'
name='Pica Preview'
slug='pica-preview'
app='Pica Preview.app'
version="${PICA_PREVIEW_VERSION:-}"
[ -n "$version" ] || version='0.1.7-preview.248'
version="${version#v}"
tag='v'"$version"
download_tag='v'"$version"
base="${PICA_PREVIEW_DOWNLOAD_URL:-https://github.com/$repository/releases/download/$download_tag}"
`
	got, err := patchInstallScript(sample, "preview")
	if err != nil {
		t.Fatalf("patchInstallScript: %v", err)
	}
	for _, want := range []string{
		"https://github.com/jiaz/pica/releases/download/preview/install.sh",
		"tag='preview'",
		"download_tag='preview'",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("patched install.sh missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, `tag='v'"$version"`) || strings.Contains(got, `download_tag='v'"$version"`) {
		t.Errorf("patched install.sh still references versioned tag:\n%s", got)
	}
}

func TestPatchInstallPowerShell(t *testing.T) {
	sample := `# Installs the app from a GitHub release; nsgo build wrote this script.
#
#   irm https://github.com/jiaz/pica/releases/latest/download/install.ps1 | iex
$repository = 'jiaz/pica'
$name = 'Pica Preview'
$slug = 'pica-preview'
$version = if ($env:PICA_PREVIEW_VERSION) { $env:PICA_PREVIEW_VERSION } else { '0.1.8-preview.999' }
$version = $version -replace '^v', ''
$base = if ($env:PICA_PREVIEW_DOWNLOAD_URL) { $env:PICA_PREVIEW_DOWNLOAD_URL } else { "https://github.com/$repository/releases/download/" + 'v' + $version }
$asset = "$slug-$version-windows-$arch-setup.exe"
`
	got, err := patchInstallPowerShell(sample, "preview")
	if err != nil {
		t.Fatalf("patchInstallPowerShell: %v", err)
	}
	for _, want := range []string{
		"irm https://github.com/jiaz/pica/releases/download/preview/install.ps1 | iex",
		`else { "https://github.com/$repository/releases/download/" + 'preview' }`,
		`$asset = "$slug-$version-windows-$arch-setup.exe"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("patched install.ps1 missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, `+ 'v' + $version`) || strings.Contains(got, "/releases/latest/") {
		t.Errorf("patched install.ps1 still references a versioned or latest release:\n%s", got)
	}
	if _, err := patchInstallPowerShell("Write-Host hi", "preview"); err == nil {
		t.Error("patchInstallPowerShell accepted a script without the versioned download base")
	}
}

func TestSetLocaleAppName(t *testing.T) {
	src := "appName: Pica\nopenTitle: Open a photo\n"
	got, err := setLocaleAppName(src, "Pica Preview")
	if err != nil {
		t.Fatalf("setLocaleAppName: %v", err)
	}
	if !strings.HasPrefix(got, "appName: Pica Preview\n") {
		t.Errorf("unexpected locale output:\n%s", got)
	}
}
