//go:build darwin

package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

type previewManifest struct {
	GeneratedAt string                    `json:"generatedAt"`
	Platforms   []previewPlatformManifest `json:"platforms"`
}

type previewPlatformManifest struct {
	ID          string              `json:"id"`
	Label       string              `json:"label"`
	Note        string              `json:"note,omitempty"`
	Screenshots []previewMediaEntry `json:"screenshots"`
	Videos      []previewMediaEntry `json:"videos"`
}

type previewMediaEntry struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Path  string `json:"path"`
}

// previewRecorder captures real window frames via CapturePNG and encodes them
// into an H.264 MP4 with accurate step durations via ffmpeg's concat demuxer.
type previewRecorder struct {
	t   *testing.T
	app *nsgotest.App
	// capture takes a frame, when set: another window's, or several
	// windows' on one canvas. Else frames are the app's window.
	capture func() []byte
	dir     string
	frames  []recordedFrame
}

type recordedFrame struct {
	file     string
	duration time.Duration
}

func newPreviewRecorder(t *testing.T, app *nsgotest.App) *previewRecorder {
	t.Helper()
	return &previewRecorder{
		t:   t,
		app: app,
		dir: t.TempDir(),
	}
}

func (r *previewRecorder) frame(hold time.Duration) {
	r.t.Helper()
	var pngBytes []byte
	if r.capture != nil {
		pngBytes = r.capture()
	} else {
		pngBytes = r.app.CapturePNG()
	}
	name := fmt.Sprintf("f%04d.png", len(r.frames)+1)
	p := filepath.Join(r.dir, name)
	if err := os.WriteFile(p, pngBytes, 0o644); err != nil {
		r.t.Fatalf("previewRecorder: write frame: %v", err)
	}
	r.frames = append(r.frames, recordedFrame{file: name, duration: hold})
}

// burst captures count frames spaced by step to show transitions/animations.
func (r *previewRecorder) burst(count int, step time.Duration) {
	r.t.Helper()
	for i := range count {
		r.frame(step)
		if i+1 < count {
			time.Sleep(step)
		}
	}
}

func (r *previewRecorder) encodeMP4(outPath string) bool {
	r.t.Helper()
	if len(r.frames) == 0 {
		return false
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		r.t.Logf("ffmpeg not found; skipping video %s", outPath)
		return false
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		r.t.Fatalf("previewRecorder: mkdir: %v", err)
	}
	var list strings.Builder
	for _, f := range r.frames {
		fmt.Fprintf(&list, "file '%s'\nduration %.3f\n", f.file, f.duration.Seconds())
	}
	// Concat demuxer requires repeating the final file without a duration line.
	fmt.Fprintf(&list, "file '%s'\n", r.frames[len(r.frames)-1].file)
	listPath := filepath.Join(r.dir, "frames.txt")
	if err := os.WriteFile(listPath, []byte(list.String()), 0o644); err != nil {
		r.t.Fatalf("previewRecorder: write concat list: %v", err)
	}
	cmd := exec.Command(ffmpeg,
		"-y",
		"-f", "concat",
		"-safe", "0",
		"-i", listPath,
		"-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2",
		"-r", "30",
		"-c:v", "libx264",
		"-preset", "veryfast",
		"-crf", "20",
		"-pix_fmt", "yuv420p",
		"-movflags", "+faststart",
		outPath,
	)
	cmd.Dir = r.dir
	if out, err := cmd.CombinedOutput(); err != nil {
		r.t.Fatalf("previewRecorder: ffmpeg failed: %v\n%s", err, string(out))
	}
	return true
}

func writePreviewPNG(t *testing.T, outDir, rel string, data []byte) string {
	t.Helper()
	full := filepath.Join(outDir, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return filepath.ToSlash(rel)
}

// buildPreviewAlbum creates a realistic sample folder tree with colorful photos
// and a JPEG with rich EXIF metadata so sidebar, grid and info panels look real.
func buildPreviewAlbum(t *testing.T) (kyoto, firstPhoto string) {
	t.Helper()
	rootDir := filepath.Join(t.TempDir(), "2026 Japan")
	hokkaido := filepath.Join(rootDir, "Hokkaido")
	kyoto = filepath.Join(rootDir, "Kyoto")
	day1 := filepath.Join(kyoto, "Day 1 - Arashiyama")
	day2 := filepath.Join(kyoto, "Day 2 - Fushimi Inari")
	osaka := filepath.Join(rootDir, "Osaka")
	for _, d := range []string{hokkaido, kyoto, day1, day2, osaka} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	makePhoto := func(p string, c0, c1, accent color.RGBA) {
		const w, h = 1400, 920
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := range h {
			ty := float64(y) / h
			for x := range w {
				tx := float64(x) / w
				// Subtle horizon band + smooth sunset gradient.
				mix := tx*0.65 + ty*0.35
				r := float64(c0.R)*(1-mix) + float64(c1.R)*mix
				g := float64(c0.G)*(1-ty) + float64(c1.G)*ty
				b := float64(c0.B)*(1-tx) + float64(c1.B)*tx
				horizon := h * 62 / 100
				if y > horizon {
					d := float64(y-horizon) / float64(h-horizon)
					r = r*(1-d*0.45) + float64(accent.R)*(d*0.45)
					g = g*(1-d*0.45) + float64(accent.G)*(d*0.45)
					b = b*(1-d*0.45) + float64(accent.B)*(d*0.45)
				}
				img.SetRGBA(x, y, color.RGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: 255})
			}
		}
		writePNG(t, p, img)
	}

	firstPhoto = filepath.Join(kyoto, "temple.png")
	makePhoto(firstPhoto, color.RGBA{226, 98, 72, 255}, color.RGBA{42, 114, 186, 255}, color.RGBA{26, 36, 56, 255})
	makePhoto(filepath.Join(kyoto, "bamboo.png"), color.RGBA{48, 152, 104, 255}, color.RGBA{224, 178, 66, 255}, color.RGBA{24, 52, 42, 255})
	makePhoto(filepath.Join(kyoto, "lantern.png"), color.RGBA{138, 84, 198, 255}, color.RGBA{62, 168, 204, 255}, color.RGBA{34, 26, 58, 255})
	makePhoto(filepath.Join(day1, "river.png"), color.RGBA{56, 134, 196, 255}, color.RGBA{112, 196, 168, 255}, color.RGBA{24, 44, 62, 255})
	makePhoto(filepath.Join(osaka, "castle.png"), color.RGBA{76, 128, 212, 255}, color.RGBA{234, 144, 82, 255}, color.RGBA{42, 34, 48, 255})
	makePhoto(filepath.Join(hokkaido, "snow.png"), color.RGBA{152, 186, 218, 255}, color.RGBA{86, 118, 164, 255}, color.RGBA{34, 46, 68, 255})
	return kyoto, firstPhoto
}

func capturePlatformPreview(t *testing.T, outDir, id, label, note string, overrideOS core.OS, firstPhoto string) previewPlatformManifest {
	t.Helper()
	prev := previewOSOverride
	previewOSOverride = overrideOS
	defer func() { previewOSOverride = prev }()

	m := previewPlatformManifest{ID: id, Label: label, Note: note}
	addShot := func(app *nsgotest.App, shotID, title string) {
		rel := filepath.Join(id, shotID+".png")
		p := writePreviewPNG(t, outDir, rel, app.CapturePNG())
		m.Screenshots = append(m.Screenshots, previewMediaEntry{ID: shotID, Title: title, Path: p})
	}

	// 1. Empty welcome window.
	launchPath = ""
	emptyApp := nsgotest.Start(t, Root, nsgotest.Size(1060, 680))
	if overrideOS == core.OSWindows {
		emptyApp.WaitFor("id:win-titlebar", 2*time.Second)
	} else {
		emptyApp.WaitFor("id:sidebar-toggle-bar", 2*time.Second)
	}
	addShot(emptyApp, "empty", "Empty Window")

	// 2. Main interactive session: screenshots + interaction video.
	// The HUD stays pinned: the tour runs past its idle delay, and its
	// presses, which move no pointer, would find it hidden.
	launchPath = firstPhoto
	defer func() { launchPath = "" }()
	app := nsgotest.Start(t, Root, nsgotest.Size(1060, 680), nsgotest.Storage(map[string]string{
		"toolbar.pinned": persistedJSON(t, true),
	}))
	app.WaitUntil(5*time.Second, func() bool {
		vs := app.Query("id:photo:temple.png")
		return len(vs) > 0 && vs[0].Style.Opacity == 1
	})

	rec := newPreviewRecorder(t, app)
	rec.frame(700 * time.Millisecond)

	// Reveal floating HUD on pointer hover.
	app.Hover("id:stage")
	app.WaitUntil(time.Second, func() bool {
		return app.Find("id:toolbar").Style.Opacity == 1
	})
	rec.burst(3, 80*time.Millisecond)
	rec.frame(650 * time.Millisecond)

	// Open Folders sidebar.
	app.Key("b")
	slidePanels(app)
	app.WaitFor("id:sidebar-child:Day 1 - Arashiyama", 2*time.Second)
	rec.burst(2, 80*time.Millisecond)
	rec.frame(800 * time.Millisecond)
	addShot(app, "sidebar-photo", "Photo + Folders Sidebar")

	// Browse folders interactively: Osaka -> Kyoto -> Day 1 -> Parent -> Kyoto.
	app.Press("id:sidebar-dir:Osaka")
	app.WaitUntil(3*time.Second, func() bool {
		vs := app.Query("id:photo:castle.png")
		return len(vs) > 0 && vs[0].Style.Opacity == 1
	})
	rec.frame(750 * time.Millisecond)

	app.Press("id:sidebar-dir:Kyoto")
	app.WaitUntil(3*time.Second, func() bool {
		vs := app.Query("id:photo:bamboo.png")
		return len(vs) > 0 && vs[0].Style.Opacity == 1
	})
	rec.frame(650 * time.Millisecond)

	app.Key("right")
	app.WaitUntil(2*time.Second, func() bool {
		vs := app.Query("id:photo:lantern.png")
		return len(vs) > 0 && vs[0].Style.Opacity == 1
	})
	rec.frame(600 * time.Millisecond)

	app.Key("end")
	app.WaitUntil(2*time.Second, func() bool {
		vs := app.Query("id:photo:temple.png")
		return len(vs) > 0 && vs[0].Style.Opacity == 1
	})
	rec.frame(550 * time.Millisecond)

	// Toggle Info panel.
	app.Key("i")
	slidePanels(app)
	app.WaitFor("id:info", 2*time.Second)
	rec.frame(800 * time.Millisecond)
	addShot(app, "sidebar-info", "Sidebar + Info Panel")

	// Open top navigation dropdown menu.
	app.Press("id:nav-menu")
	app.WaitFor("role:menuitem Open Folder…", 2*time.Second)
	rec.frame(850 * time.Millisecond)
	addShot(app, "nav-menu", "Navigation & Folder Menu")
	app.Key("escape")
	app.WaitForGone("role:menu", time.Second)
	rec.frame(350 * time.Millisecond)

	// Switch to Grid view.
	app.Press("id:nav-mode-grid")
	app.WaitFor("id:grid", 2*time.Second)
	rec.frame(850 * time.Millisecond)
	addShot(app, "grid", "All Photos Grid")

	// Return to Single Photo, show filmstrip + zoom 100% + refit.
	app.Press("id:nav-mode-photo")
	app.WaitForGone("id:grid", 2*time.Second)
	rec.frame(500 * time.Millisecond)

	app.Key("t")
	slidePanels(app)
	app.WaitFor("id:filmstrip", 2*time.Second)
	rec.frame(700 * time.Millisecond)

	app.Key("1")
	rec.frame(650 * time.Millisecond)
	app.Key("0")
	rec.frame(500 * time.Millisecond)

	// Hide filmstrip & collapse sidebar to show clean photo + info view.
	app.Key("t")
	slidePanels(app)
	app.WaitForGone("id:filmstrip", 2*time.Second)
	app.Key("b")
	slidePanels(app)
	app.WaitForGone("id:sidebar", 2*time.Second)
	rec.frame(800 * time.Millisecond)
	addShot(app, "photo-info", "Collapsed Sidebar + Info Panel")

	// Hide info panel for a final calm frame.
	app.Key("i")
	slidePanels(app)
	app.WaitForGone("id:info", 2*time.Second)
	rec.frame(650 * time.Millisecond)

	videoRel := filepath.Join("videos", id+"-interactions.mp4")
	if rec.encodeMP4(filepath.Join(outDir, videoRel)) {
		m.Videos = append(m.Videos, previewMediaEntry{
			ID:    id + "-interactions",
			Title: label + " — Sidebar, Folder Browsing, Grid, Info & Zoom",
			Path:  filepath.ToSlash(videoRel),
		})
	}
	return m
}

// TestPreviewPackOnMac generates multi-platform screenshots and interaction
// videos into $PICA_PREVIEW_DIR for fast visual review (invoked by
// ./scripts/preview.sh). Skipped during normal `nsgo test`.
func TestPreviewPackOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("preview pack renders real windows via -target macos")
	}
	outDir := strings.TrimSpace(os.Getenv("PICA_PREVIEW_DIR"))
	if outDir == "" {
		t.Skip("set PICA_PREVIEW_DIR (or run ./scripts/preview.sh) to build the preview pack")
	}
	want := []string{"windows", "macos"}
	if raw := strings.TrimSpace(os.Getenv("PICA_PREVIEW_PLATFORMS")); raw != "" {
		want = nil
		for _, p := range strings.Split(raw, ",") {
			if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
				want = append(want, p)
			}
		}
	}

	_, firstPhoto := buildPreviewAlbum(t)
	manifest := previewManifest{GeneratedAt: time.Now().Format(time.RFC3339)}

	if slices.Contains(want, "windows") {
		manifest.Platforms = append(manifest.Platforms, capturePlatformPreview(
			t, outDir,
			"windows",
			"Windows 11",
			"Dedicated 40 pt Fluent title bar, clickable system menu (☰), flush 46×40 pt caption buttons, sidebar directly below title bar.",
			core.OSWindows,
			firstPhoto,
		))
	}
	if slices.Contains(want, "macos") {
		manifest.Platforms = append(manifest.Platforms, capturePlatformPreview(
			t, outDir,
			"macos",
			"macOS",
			"Unified 52 pt hidden title bar, traffic lights, circular Liquid Glass sidebar toggle, floating navigation pill.",
			"",
			firstPhoto,
		))
	}

	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "manifest.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}
