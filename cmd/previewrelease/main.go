// Command previewrelease prepares configuration, release notes, and installer
// scripts for rolling Pica Preview builds.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "config":
		err = runConfig(os.Args[2:])
	case "notes":
		err = runNotes(os.Args[2:])
	case "patch-install":
		err = runPatchInstall(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "previewrelease: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: previewrelease <config|notes|patch-install> [flags]")
}

func runConfig(args []string) error {
	fs := flag.NewFlagSet("config", flag.ContinueOnError)
	in := fs.String("in", "nsgo.yaml", "path to nsgo.yaml")
	out := fs.String("out", "nsgo.yaml", "output path")
	feed := fs.String("feed", "", "HTTPS base URL of the preview updates feed")
	appleIcon := fs.String("apple-icon", "assets/AppIcon-preview.icns", "macOS app icon path")
	pngIcon := fs.String("png-icon", "assets/Icon-preview.png", "PNG app icon path")
	autoDownloads := fs.Bool("auto-downloads", true, "enable updates.automatic_downloads")
	localeFile := fs.String("locale", "", "optional source locale YAML (e.g. locales/en.yaml) whose appName should be updated")
	appName := fs.String("app-name", "Pica Preview", "display app name written to -locale when set")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*feed) == "" {
		return errors.New("-feed is required")
	}
	src, err := os.ReadFile(*in)
	if err != nil {
		return fmt.Errorf("read %s: %w", *in, err)
	}
	updated, err := configurePreviewYAML(string(src), previewConfigOptions{
		Feed:               *feed,
		AppleIcon:          *appleIcon,
		PNGIcon:            *pngIcon,
		AutomaticDownloads: *autoDownloads,
	})
	if err != nil {
		return err
	}
	if err := os.WriteFile(*out, []byte(updated), 0o644); err != nil {
		return err
	}
	if strings.TrimSpace(*localeFile) != "" {
		locSrc, err := os.ReadFile(*localeFile)
		if err != nil {
			return fmt.Errorf("read %s: %w", *localeFile, err)
		}
		locUpdated, err := setLocaleAppName(string(locSrc), *appName)
		if err != nil {
			return err
		}
		if err := os.WriteFile(*localeFile, []byte(locUpdated), 0o644); err != nil {
			return err
		}
	}
	return nil
}

var localeAppNameRe = regexp.MustCompile(`(?m)^appName:\s*.*$`)

// setLocaleAppName updates the top-level appName entry in a locale YAML file so
// NSGo uses the preview display name in Info.plist (CFBundleDisplayName),
// update manifest and appcasts, install.sh, and the app UI.
func setLocaleAppName(src, appName string) (string, error) {
	appName = strings.TrimSpace(appName)
	if appName == "" {
		return "", errors.New("app-name must not be empty")
	}
	if !localeAppNameRe.MatchString(src) {
		return "", errors.New("locale YAML has no top-level appName: key")
	}
	return localeAppNameRe.ReplaceAllString(src, "appName: "+appName), nil
}

type previewConfigOptions struct {
	Feed               string
	AppleIcon          string
	PNGIcon            string
	AutomaticDownloads bool
}

// configurePreviewYAML rewrites nsgo.yaml for a Pica Preview build: setting
// the preview app icon and configuring updates.feed and
// updates.automatic_downloads while keeping updates.key and all other settings
// intact.
func configurePreviewYAML(src string, opts previewConfigOptions) (string, error) {
	feed := strings.TrimSpace(opts.Feed)
	if !strings.HasPrefix(feed, "https://") {
		return "", fmt.Errorf("feed %q must be an https:// URL", feed)
	}
	if !strings.HasSuffix(feed, "/") {
		feed += "/"
	}

	normalized := strings.ReplaceAll(src, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	// 1. Replace or inject updates.feed and updates.automatic_downloads inside
	// the top-level updates: block.
	updatesStart := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "updates:" && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			updatesStart = i
			break
		}
	}
	if updatesStart < 0 {
		return "", errors.New("nsgo.yaml has no top-level updates: section")
	}
	updatesEnd := len(lines)
	for i := updatesStart + 1; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			updatesEnd = i
			break
		}
	}

	var keptUpdates []string
	for i := updatesStart + 1; i < updatesEnd; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "feed:") || strings.HasPrefix(trimmed, "automatic_downloads:") {
			continue
		}
		keptUpdates = append(keptUpdates, lines[i])
	}
	// Trim trailing blank/comment lines before inserting new keys so they sit
	// directly inside the updates: block.
	trailing := 0
	for len(keptUpdates)-trailing > 0 {
		t := strings.TrimSpace(keptUpdates[len(keptUpdates)-1-trailing])
		if t == "" || strings.HasPrefix(t, "#") {
			trailing++
			continue
		}
		break
	}
	insertAt := len(keptUpdates) - trailing
	extraUpdates := []string{
		fmt.Sprintf("  feed: %s", feed),
		fmt.Sprintf("  automatic_downloads: %s", strconv.FormatBool(opts.AutomaticDownloads)),
	}
	newUpdates := make([]string, 0, len(keptUpdates)+len(extraUpdates))
	newUpdates = append(newUpdates, keptUpdates[:insertAt]...)
	newUpdates = append(newUpdates, extraUpdates...)
	newUpdates = append(newUpdates, keptUpdates[insertAt:]...)

	rebuilt := make([]string, 0, len(lines)+6)
	rebuilt = append(rebuilt, lines[:updatesStart+1]...)
	rebuilt = append(rebuilt, newUpdates...)
	rebuilt = append(rebuilt, lines[updatesEnd:]...)

	// 2. Replace or append the top-level icon: block.
	var iconBlock []string
	if opts.AppleIcon != "" || opts.PNGIcon != "" {
		iconBlock = append(iconBlock, "icon:")
		if opts.AppleIcon != "" {
			iconBlock = append(iconBlock, fmt.Sprintf("  apple: %s", opts.AppleIcon))
		}
		if opts.PNGIcon != "" {
			iconBlock = append(iconBlock, fmt.Sprintf("  png: %s", opts.PNGIcon))
		}
	}
	if len(iconBlock) > 0 {
		iconStart := -1
		for i, line := range rebuilt {
			if strings.TrimSpace(line) == "icon:" && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
				iconStart = i
				break
			}
		}
		if iconStart >= 0 {
			iconEnd := len(rebuilt)
			for i := iconStart + 1; i < len(rebuilt); i++ {
				line := rebuilt[i]
				trimmed := strings.TrimSpace(line)
				if trimmed == "" || strings.HasPrefix(trimmed, "#") {
					continue
				}
				if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
					iconEnd = i
					break
				}
			}
			out := make([]string, 0, len(rebuilt)+len(iconBlock))
			out = append(out, rebuilt[:iconStart]...)
			out = append(out, iconBlock...)
			out = append(out, "")
			out = append(out, rebuilt[iconEnd:]...)
			rebuilt = out
		} else {
			// Insert right after the header (name/id/version) or append at end.
			insertIconAt := updatesStart
			out := make([]string, 0, len(rebuilt)+len(iconBlock)+1)
			out = append(out, rebuilt[:insertIconAt]...)
			out = append(out, iconBlock...)
			out = append(out, "")
			out = append(out, rebuilt[insertIconAt:]...)
			rebuilt = out
		}
	}

	result := strings.Join(rebuilt, "\n")
	if !strings.HasSuffix(result, "\n") {
		result += "\n"
	}
	return result, nil
}

func runNotes(args []string) error {
	fs := flag.NewFlagSet("notes", flag.ContinueOnError)
	version := fs.String("version", "", "preview version string (e.g. 0.1.7-preview.248)")
	build := fs.String("build", "", "numeric build number")
	sha := fs.String("sha", "", "git commit SHA")
	repo := fs.String("repo", "jiaz/pica", "GitHub owner/repo")
	out := fs.String("out", "", "output Markdown file path")
	limit := fs.Int("limit", 15, "maximum number of non-dependency commits to include")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*version) == "" {
		return errors.New("-version is required")
	}

	commitSHA := strings.TrimSpace(*sha)
	if commitSHA == "" {
		if b, err := exec.Command("git", "rev-parse", "HEAD").Output(); err == nil {
			commitSHA = strings.TrimSpace(string(b))
		}
	}

	baseTag := ""
	if b, err := exec.Command("git", "describe", "--tags", "--abbrev=0", "--match", "v*").Output(); err == nil {
		baseTag = strings.TrimSpace(string(b))
	}

	gitArgs := []string{"log", "--first-parent", "--format=%H\x1f%s\x1f%b\x1e"}
	if baseTag != "" {
		gitArgs = append(gitArgs, baseTag+"..HEAD")
	} else {
		fetchLimit := max(*limit*5, 200)
		gitArgs = append(gitArgs, "-n", strconv.Itoa(fetchLimit))
	}
	rawLog, err := exec.Command("git", gitArgs...).Output()
	if err != nil {
		return fmt.Errorf("git log: %w", err)
	}
	commits := parseGitLog(string(rawLog))
	md := renderPreviewNotes(previewNotesInput{
		Version:  *version,
		Build:    *build,
		SHA:      commitSHA,
		Repo:     *repo,
		BaseTag:  baseTag,
		BuiltAt:  time.Now().UTC(),
		Commits:  commits,
		MaxItems: *limit,
	})
	if *out == "" {
		_, err = os.Stdout.WriteString(md)
		return err
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		return err
	}
	return os.WriteFile(*out, []byte(md), 0o644)
}

type gitCommit struct {
	SHA     string
	Subject string
	Body    string
}

func parseGitLog(raw string) []gitCommit {
	var commits []gitCommit
	for _, rec := range strings.Split(raw, "\x1e") {
		rec = strings.TrimSpace(rec)
		if rec == "" {
			continue
		}
		parts := strings.SplitN(rec, "\x1f", 3)
		if len(parts) < 2 {
			continue
		}
		c := gitCommit{
			SHA:     strings.TrimSpace(parts[0]),
			Subject: strings.TrimSpace(parts[1]),
		}
		if len(parts) == 3 {
			c.Body = strings.TrimSpace(parts[2])
		}
		commits = append(commits, c)
	}
	return commits
}

var (
	mergePRPattern    = regexp.MustCompile(`^Merge pull request #(\d+) from `)
	depUpgradePattern = regexp.MustCompile(`^chore\((?:build|deps)\):\s+(?:upgrade|update|bump)\s+([a-zA-Z0-9._-]+)\s+to\s+([^\s]+)$`)
	depPinPattern     = regexp.MustCompile(`^chore\((?:build|deps)\):\s+pin\s+([a-zA-Z0-9._-]+)\s+([^\s]+)$`)
)

type depUpdate struct {
	Name  string
	Verb  string
	Ref   string
	Count int
}

// commitDisplayTitle returns the human-facing title of c (the PR title line
// for a GitHub merge commit, otherwise its commit subject).
func commitDisplayTitle(c gitCommit) string {
	if mergePRPattern.MatchString(c.Subject) {
		if title := firstNonEmptyLine(c.Body); title != "" {
			return title
		}
	}
	return c.Subject
}

// parseDepUpdate recognizes automated single-dependency upgrade and pin
// commits so they can be collapsed into a concise summary instead of flooding
// preview release notes. Commits with extra explanation stay in the main list.
func parseDepUpdate(title string) (depUpdate, bool) {
	if m := depUpgradePattern.FindStringSubmatch(title); m != nil {
		return depUpdate{Name: m[1], Verb: "updated to", Ref: m[2], Count: 1}, true
	}
	if m := depPinPattern.FindStringSubmatch(title); m != nil {
		return depUpdate{Name: m[1], Verb: "pinned to", Ref: m[2], Count: 1}, true
	}
	return depUpdate{}, false
}

func formatCommitBullet(c gitCommit) string {
	short := c.SHA
	if len(short) > 7 {
		short = short[:7]
	}
	if m := mergePRPattern.FindStringSubmatch(c.Subject); m != nil {
		prNum := m[1]
		title := firstNonEmptyLine(c.Body)
		if title != "" {
			return fmt.Sprintf("- %s (#%s)", title, prNum)
		}
		return fmt.Sprintf("- %s (#%s)", c.Subject, prNum)
	}
	if short != "" {
		return fmt.Sprintf("- %s (%s)", c.Subject, short)
	}
	return fmt.Sprintf("- %s", c.Subject)
}

func formatDepUpdateBullet(d depUpdate) string {
	if d.Count > 1 {
		return fmt.Sprintf("- `%s` %s `%s` (%d updates)", d.Name, d.Verb, d.Ref, d.Count)
	}
	return fmt.Sprintf("- `%s` %s `%s`", d.Name, d.Verb, d.Ref)
}

func firstNonEmptyLine(s string) string {
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if t := strings.TrimSpace(line); t != "" {
			return t
		}
	}
	return ""
}

type previewNotesInput struct {
	Version  string
	Build    string
	SHA      string
	Repo     string
	BaseTag  string
	BuiltAt  time.Time
	Commits  []gitCommit
	MaxItems int
}

func renderPreviewNotes(in previewNotesInput) string {
	var b bytes.Buffer
	short := in.SHA
	if len(short) > 7 {
		short = short[:7]
	}
	fmt.Fprintf(&b, "Rolling **Pica Preview** build `%s`", in.Version)
	if in.Build != "" {
		fmt.Fprintf(&b, " (build %s)", in.Build)
	}
	if short != "" {
		if in.Repo != "" {
			fmt.Fprintf(&b, " from commit [`%s`](https://github.com/%s/commit/%s)", short, in.Repo, in.SHA)
		} else {
			fmt.Fprintf(&b, " from commit `%s`", short)
		}
	}
	if !in.BuiltAt.IsZero() {
		fmt.Fprintf(&b, " on %s", in.BuiltAt.UTC().Format("2006-01-02 15:04 UTC"))
	}
	b.WriteString(".\n\n")
	b.WriteString("Installs side by side with stable Pica on its own automatic update channel.\n\n")

	var changes []gitCommit
	var deps []depUpdate
	depIndex := make(map[string]int)
	for _, c := range in.Commits {
		if dep, ok := parseDepUpdate(commitDisplayTitle(c)); ok {
			key := strings.ToLower(dep.Name)
			if idx, exists := depIndex[key]; exists {
				deps[idx].Count++
			} else {
				depIndex[key] = len(deps)
				deps = append(deps, dep)
			}
			continue
		}
		changes = append(changes, c)
	}

	if in.BaseTag != "" {
		fmt.Fprintf(&b, "### Changes since %s\n\n", in.BaseTag)
	} else {
		b.WriteString("### Recent changes\n\n")
	}

	switch {
	case len(changes) == 0 && len(deps) == 0:
		b.WriteString("- No new commits since the latest stable release.\n")
	case len(changes) == 0:
		for _, d := range deps {
			b.WriteString(formatDepUpdateBullet(d))
			b.WriteByte('\n')
		}
	default:
		limit := len(changes)
		if in.MaxItems > 0 && limit > in.MaxItems {
			limit = in.MaxItems
		}
		for _, c := range changes[:limit] {
			b.WriteString(formatCommitBullet(c))
			b.WriteByte('\n')
		}
		if remaining := len(changes) - limit; remaining > 0 {
			noun := "changes"
			if remaining == 1 {
				noun = "change"
			}
			if in.Repo != "" && in.BaseTag != "" && in.SHA != "" {
				fmt.Fprintf(&b, "- …and [%d earlier %s](https://github.com/%s/compare/%s...%s)\n", remaining, noun, in.Repo, in.BaseTag, in.SHA)
			} else {
				fmt.Fprintf(&b, "- …and %d earlier %s\n", remaining, noun)
			}
		}
		if len(deps) > 0 {
			b.WriteString("\n### Dependency updates\n\n")
			for _, d := range deps {
				b.WriteString(formatDepUpdateBullet(d))
				b.WriteByte('\n')
			}
		}
	}
	return b.String()
}

func runPatchInstall(args []string) error {
	fs := flag.NewFlagSet("patch-install", flag.ContinueOnError)
	in := fs.String("in", "", "path to NSGo-generated install.sh or install.ps1")
	out := fs.String("out", "", "output path (defaults to -in)")
	tag := fs.String("tag", "preview", "rolling release tag name")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*in) == "" {
		return errors.New("-in is required")
	}
	target := *out
	if target == "" {
		target = *in
	}
	src, err := os.ReadFile(*in)
	if err != nil {
		return fmt.Errorf("read %s: %w", *in, err)
	}
	patch := patchInstallScript
	if strings.HasSuffix(*in, ".ps1") {
		patch = patchInstallPowerShell
	}
	patched, err := patch(string(src), *tag)
	if err != nil {
		return err
	}
	return os.WriteFile(target, []byte(patched), 0o755)
}

var (
	installTagRe         = regexp.MustCompile(`(?m)^tag=.*"\$version"$`)
	installDownloadTagRe = regexp.MustCompile(`(?m)^download_tag=.*"\$version"$`)
)

// patchInstallScript retargets NSGo's generated install.sh so it downloads the
// built preview assets from the fixed rolling GitHub release tag instead of a
// versioned v<version> tag.
func patchInstallScript(src, tag string) (string, error) {
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return "", errors.New("tag must not be empty")
	}
	if !installTagRe.MatchString(src) {
		return "", errors.New("install.sh missing expected tag= assignment")
	}
	if !installDownloadTagRe.MatchString(src) {
		return "", errors.New("install.sh missing expected download_tag= assignment")
	}
	quoted := "'" + strings.ReplaceAll(tag, "'", `'\''`) + "'"
	out := strings.ReplaceAll(src, "/releases/latest/download/install.sh", "/releases/download/"+tag+"/install.sh")
	out = installTagRe.ReplaceAllString(out, "tag="+quoted)
	out = installDownloadTagRe.ReplaceAllString(out, "download_tag="+quoted)
	return out, nil
}

var installPowerShellBaseRe = regexp.MustCompile(`"https://github\.com/\$repository/releases/download/" \+ 'v' \+ \$version`)

// patchInstallPowerShell retargets NSGo's generated install.ps1 so it
// downloads the built preview installer from the fixed rolling GitHub release
// tag instead of a versioned v<version> tag.
func patchInstallPowerShell(src, tag string) (string, error) {
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return "", errors.New("tag must not be empty")
	}
	if !installPowerShellBaseRe.MatchString(src) {
		return "", errors.New("install.ps1 missing expected versioned download base")
	}
	quoted := "'" + strings.ReplaceAll(tag, "'", "''") + "'"
	out := strings.ReplaceAll(src, "/releases/latest/download/install.ps1", "/releases/download/"+tag+"/install.ps1")
	out = installPowerShellBaseRe.ReplaceAllLiteralString(out, `"https://github.com/$repository/releases/download/" + `+quoted)
	return out, nil
}
