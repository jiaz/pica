//go:build darwin

package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestGridResizeEvidenceOnMac records a real-window video of resizing the All
// Photos grid across multiple column breakpoints (5 -> 6 -> 7 -> 8 columns)
// with synthetic colorful fixtures, for before/after PR evidence capture via:
//
//	./scripts/pr-evidence.sh capture --ref origin/main --run TestGridResizeEvidenceOnMac --test-file thumbs_darwin_test.go --out /tmp/ev/before
//	./scripts/pr-evidence.sh capture --run TestGridResizeEvidenceOnMac --out /tmp/ev/after
//
// Skipped during normal `nsgo test` unless PICA_EVIDENCE_DIR is set.
func TestGridResizeEvidenceOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("records a real window: -target macos")
	}
	outDir := strings.TrimSpace(os.Getenv("PICA_EVIDENCE_DIR"))
	if outDir == "" {
		t.Skip("set PICA_EVIDENCE_DIR (or run ./scripts/pr-evidence.sh capture) to record grid resize evidence")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Build a synthetic 48-photo album with distinct hue/luminance gradients so
	// individual cells, scroll position, and the selection ring are unmistakable.
	albumDir := filepath.Join(t.TempDir(), "GridResizeDemo")
	if err := os.MkdirAll(albumDir, 0o755); err != nil {
		t.Fatal(err)
	}
	var firstPhoto string
	for i := range 48 {
		const w, h = 320, 240
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		r0 := uint8((i*47 + 50) % 210)
		g0 := uint8((i*83 + 70) % 210)
		b0 := uint8((i*131 + 90) % 210)
		for y := range h {
			ty := float64(y) / h
			for x := range w {
				tx := float64(x) / w
				r := uint8(min(255, int(float64(r0)*(1-0.45*tx)+float64(255-b0)*0.45*tx)))
				g := uint8(min(255, int(float64(g0)*(1-0.45*ty)+float64(255-r0)*0.45*ty)))
				b := uint8(min(255, int(float64(b0)*(1-0.35*(tx+ty)/2)+80*(tx+ty)/2)))
				img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
			}
		}
		p := filepath.Join(albumDir, fmt.Sprintf("photo_%02d.png", i+1))
		writePNG(t, p, img)
		if i == 0 {
			firstPhoto = p
		}
	}

	const (
		startW, startH = 900, 620
		endW, endH     = 1440, 820
		canvasW        = endW + 40
		canvasH        = endH + 40
	)

	launchPath = firstPhoto
	defer func() { launchPath = "" }()

	var vRef *viewer
	prevCreated := onViewerCreated
	onViewerCreated = func(v *viewer) {
		vRef = v
		if prevCreated != nil {
			prevCreated(v)
		}
	}
	defer func() { onViewerCreated = prevCreated }()

	app := nsgotest.Start(t, Root, nsgotest.Size(startW, startH))
	app.WaitUntil(5*time.Second, func() bool {
		vs := app.Query("id:photo:photo_01.png")
		return vRef != nil && len(vs) > 0 && vs[0].Style.Opacity == 1
	})

	// Open All Photos grid, wait for thumbnails, scroll down, and select photo_14.
	app.Key("g")
	app.WaitFor("id:grid-list", 3*time.Second)
	app.WaitFor("id:grid >> label:photo_01.png", 3*time.Second)
	time.Sleep(400 * time.Millisecond)
	app.Scroll("id:grid-list", 240)
	app.WaitFor("id:grid >> label:photo_14.png", 3*time.Second)
	app.Press("id:grid >> label:photo_14.png")
	time.Sleep(350 * time.Millisecond)

	rec := newPreviewRecorder(t, app)
	scale := 0
	var canvas *image.RGBA
	capturePadded := func(hold time.Duration) {
		t.Helper()
		raw := app.CapturePNG()
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("decode frame: %v", err)
		}
		if scale == 0 {
			scale = max(1, (img.Bounds().Dx()+startW/2)/startW)
			canvas = image.NewRGBA(image.Rect(0, 0, canvasW*scale, canvasH*scale))
		}
		draw.Draw(canvas, canvas.Bounds(), &image.Uniform{color.RGBA{18, 19, 22, 255}}, image.Point{}, draw.Src)
		pad := 20 * scale
		dst := image.Rect(pad, pad, pad+img.Bounds().Dx(), pad+img.Bounds().Dy())
		draw.Draw(canvas, dst, img, img.Bounds().Min, draw.Src)

		var out bytes.Buffer
		if err := png.Encode(&out, canvas); err != nil {
			t.Fatalf("encode padded frame: %v", err)
		}
		name := fmt.Sprintf("f%04d.png", len(rec.frames)+1)
		if err := os.WriteFile(filepath.Join(rec.dir, name), out.Bytes(), 0o644); err != nil {
			t.Fatalf("write padded frame: %v", err)
		}
		rec.frames = append(rec.frames, recordedFrame{file: name, duration: hold})
	}

	capturePadded(500 * time.Millisecond)

	// Sweep width & height smoothly across column breakpoints (5 -> 6 -> 7 -> 8)
	// at ~30 Hz virtual time, mimicking a continuous user window-edge drag
	// without letting slow PNG encoding between frames expire the settle timer.
	const steps = 28
	for i := 1; i <= steps; i++ {
		p := float64(i) / float64(steps)
		w := core.Points(startW + p*(endW-startW))
		h := core.Points(startH + p*(endH-startH))
		app.Post(func() { desktop.SetWindowFrame(vRef.cx, core.WindowFrame{Width: w, Height: h}) })
		app.Advance(35 * time.Millisecond)
		capturePadded(45 * time.Millisecond)
	}

	// Pause after drag ends so the settled column transition is clearly visible.
	app.Advance(250 * time.Millisecond)
	app.Settle()
	capturePadded(900 * time.Millisecond)

	// Also capture final settled screenshot.
	if err := os.WriteFile(filepath.Join(outDir, "grid-resize-settled.png"), app.CapturePNG(), 0o644); err != nil {
		t.Fatal(err)
	}
	if !rec.encodeMP4(filepath.Join(outDir, "grid-resize.mp4")) {
		t.Fatal("failed to encode grid-resize.mp4")
	}
}
