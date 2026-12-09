package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestClipBarAndInfoOnMac opens the 4K HEVC MOV of ./scripts/gen-clips.sh
// (PICA_CLIPS) in a real window: the scrubber is half the stage at two
// window widths, and the info panel says the clip's size, length and
// format and nothing only a photo has. With PICA_EVIDENCE_DIR it opens the
// clip from /tmp/Videos/2026-12-05, as an import files it, and saves the
// window at each width (clip-bar-1280.png, clip-bar-900.png) and with the
// info panel (clip-info.png).
func TestClipBarAndInfoOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("plays clips with AVFoundation: -target macos")
	}
	clip := filepath.Join(clipSamples(t), "IMG_0004.MOV")
	out := os.Getenv("PICA_EVIDENCE_DIR")
	if out != "" {
		// The manual's picture shows it where an import files it.
		dir := filepath.Join("/tmp", "Videos", "2026-12-05")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(filepath.Dir(dir)) })
		moved := filepath.Join(dir, "C0042.MOV")
		if err := os.Rename(clip, moved); err != nil {
			t.Fatal(err)
		}
		recorded := time.Date(2026, 12, 5, 17, 42, 0, 0, time.Local)
		if err := os.Chtimes(moved, recorded, recorded); err != nil {
			t.Fatal(err)
		}
		clip = moved
	}
	var v *viewer
	onViewerCreated = func(nv *viewer) { v = nv }
	launchPath = clip
	t.Cleanup(func() { onViewerCreated, launchPath = nil, "" })
	app := nsgotest.Start(t, Root, nsgotest.Size(1280, 800), nsgotest.Measure())
	app.WaitUntil(10*time.Second, func() bool {
		c := app.Query("id:clip:" + filepath.Base(clip))
		return len(c) == 1 && c[0].Style.Opacity == 1
	})
	app.WaitUntil(5*time.Second, func() bool { return app.Find("id:toolbar-clip-length").Text == "0:10" })
	save := func(name string) {
		t.Helper()
		if out == "" {
			return
		}
		if err := os.MkdirAll(out, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, name), app.CapturePNG(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		w, h core.Points
		want core.Points
	}{{1280, 800, 640}, {900, 700, 450}} {
		app.Resize(c.w, c.h)
		until(t, 5*time.Second, "the stage to take the window's width", func() bool {
			return onEngine(v, func() float64 { return v.stage.GetUntracked().W }) == float64(c.w)
		})
		app.Hover("id:toolbar-play")
		time.Sleep(400 * time.Millisecond)
		if got := app.Find("id:toolbar-clip-scrubber").Frame.Size.Width; got < c.want-1 || got > c.want+1 {
			t.Errorf("in a %v-point window the scrubber is %v points, want %v", c.w, got, c.want)
		}
		save("clip-bar-" + strings.TrimSuffix(trim(float64(c.w)), ".0") + ".png")
	}

	app.Resize(1280, 800)
	app.Key("i")
	app.WaitFor("text:3840 × 2160", 5*time.Second)
	texts := strings.Join(app.Texts(), "\n")
	for _, want := range []string{"Dimensions", "Length", "0:10", "MOV", "Size"} {
		if !strings.Contains(texts, want) {
			t.Errorf("the panel doesn't say %q:\n%s", want, texts)
		}
	}
	// With no recording date in it, its date is its file's.
	if out != "" && !strings.Contains(texts, "December 5, 2026 at 5:42") {
		t.Errorf("the panel doesn't date the clip by its file:\n%s", texts)
	}
	for _, not := range []string{"MP)", "Color profile", "CAMERA"} {
		if strings.Contains(texts, not) {
			t.Errorf("the panel says %q on a clip:\n%s", not, texts)
		}
	}
	time.Sleep(400 * time.Millisecond)
	save("clip-info.png")
}
