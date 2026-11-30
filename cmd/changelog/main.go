// Command changelog extracts per-version release notes and builds the static
// /changelog site pages from CHANGELOG.md.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jiaz/pica/internal/changelog"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	sub := os.Args[1]
	args := os.Args[2:]
	var err error
	switch sub {
	case "extract":
		err = runExtract(args)
	case "check":
		err = runCheck(args)
	case "site":
		err = runSite(args)
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "changelog %s: %v\n", sub, err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: changelog <extract|check|site> [flags]")
}

func load(path string) ([]changelog.Release, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return changelog.Parse(string(data))
}

func runExtract(args []string) error {
	fs := flag.NewFlagSet("extract", flag.ContinueOnError)
	in := fs.String("in", "CHANGELOG.md", "path to CHANGELOG.md")
	version := fs.String("version", "", "release version (e.g. 0.1.5 or v0.1.5)")
	out := fs.String("out", "", "output file (stdout when empty)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *version == "" {
		return fmt.Errorf("-version is required")
	}
	releases, err := load(*in)
	if err != nil {
		return err
	}
	rel, ok := changelog.Find(releases, *version)
	if !ok {
		return fmt.Errorf("version %q not found in %s", *version, *in)
	}
	md := changelog.RenderReleaseMarkdown(rel)
	if md == "" {
		return fmt.Errorf("version %q in %s has no release notes", rel.Version, *in)
	}
	md += "\n"
	if *out == "" {
		_, err = os.Stdout.WriteString(md)
		return err
	}
	if dir := filepath.Dir(*out); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(*out, []byte(md), 0o644)
}

func runCheck(args []string) error {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	in := fs.String("in", "CHANGELOG.md", "path to CHANGELOG.md")
	version := fs.String("version", "", "optional release version that must exist with non-empty notes")
	if err := fs.Parse(args); err != nil {
		return err
	}
	releases, err := load(*in)
	if err != nil {
		return err
	}
	pub := changelog.Published(releases)
	if len(pub) == 0 {
		return fmt.Errorf("%s has no published releases", *in)
	}
	if *version != "" {
		rel, ok := changelog.Find(releases, *version)
		if !ok {
			return fmt.Errorf("version %q not found in %s — add a ## [%s] section before releasing", *version, *in, changelog.NormalizeVersion(*version))
		}
		if changelog.RenderReleaseMarkdown(rel) == "" {
			return fmt.Errorf("version %q in %s has empty release notes", rel.Version, *in)
		}
	}
	return nil
}

func runSite(args []string) error {
	fs := flag.NewFlagSet("site", flag.ContinueOnError)
	in := fs.String("in", "CHANGELOG.md", "path to CHANGELOG.md")
	out := fs.String("out", filepath.Join("site", "changelog"), "output directory for /changelog pages")
	if err := fs.Parse(args); err != nil {
		return err
	}
	releases, err := load(*in)
	if err != nil {
		return err
	}
	return changelog.GenerateSite(releases, *out)
}
