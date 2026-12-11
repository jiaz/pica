package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/exiftest"
	"github.com/jiaz/pica/internal/rawengine"
	"github.com/jiaz/pica/internal/rawengine/rawenginetest"
)

func writeHistogramTestPNG(t *testing.T, path string, img image.Image) {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestHistogramSectionExposureHoverAndProbe(t *testing.T) {
	rawenginetest.Require(t)
	if nsgotest.Target() != "" {
		t.Skip("headless histogram section test")
	}
	origReady := onHistogramReady
	var histReady atomic.Int64
	onHistogramReady = func(string, time.Duration) { histReady.Add(1) }
	t.Cleanup(func() { onHistogramReady = origReady })

	dir := t.TempDir()
	jpgPath, err := exiftest.PhoneJPEG(dir)
	if err != nil {
		t.Fatal(err)
	}

	app := nsgotest.Start(t, Root,
		nsgotest.Size(1000, 680),
		nsgotest.Environment(core.Environment{
			OS:           core.OSMacOS,
			Idiom:        core.IdiomDesktop,
			TitleBar:     core.Edges{Top: titleBarHeight, Left: 78},
			ReduceMotion: true,
		}),
	)
	app.ImageSizes = map[string]core.Size{
		fileURL(jpgPath): {Width: 4032, Height: 3024},
	}
	app.DropFiles("id:stage", fileURL(jpgPath))
	shown(t, app, "IMG_0001.jpg")

	// Open the right inspector sidebar; Histogram is the first section, expanded by default.
	app.Key("i")
	app.WaitFor("id:histogram-panel", time.Second)
	if !app.Find("id:inspector-section-toggle:histogram").Props.Expanded {
		t.Fatal("histogram section should start expanded")
	}
	if !app.Exists("id:histogram-canvas") {
		t.Fatal("histogram canvas should be mounted")
	}
	if app.Exists("id:inspector-section-summary:histogram") {
		t.Fatal("histogram header should not render right-side summary text")
	}

	// Resting sub-bar shows Lightroom-style camera exposure summary from EXIF.
	app.WaitUntil(2*time.Second, func() bool {
		if !app.Exists("id:histogram-exposure") {
			return false
		}
		v := app.Find("id:histogram-exposure")
		return v != nil && strings.Contains(v.Text, "ISO") && strings.Contains(v.Text, "ƒ/")
	})

	// Hovering over the histogram graph shows the tonal zone label and level %.
	graph := app.Find("id:histogram-graph")
	if graph == nil {
		t.Fatal("missing histogram-graph")
	}
	app.HoverAt("id:histogram-graph", core.Point{X: graph.Frame.Size.Width * 0.5, Y: graph.Frame.Size.Height * 0.5})
	app.WaitFor("id:histogram-zone-label", time.Second)
	if got := app.Find("id:histogram-zone-label").Text; got != "Exposure" {
		t.Fatalf("mid-graph hover zone = %q, want Exposure", got)
	}
	if lvl := app.Find("id:histogram-level-value").Text; !strings.HasSuffix(lvl, "%") {
		t.Fatalf("expected level percentage, got %q", lvl)
	}

	// Moving mouse near the left edge switches tonal zone to Blacks.
	app.HoverAt("id:histogram-graph", core.Point{X: graph.Frame.Size.Width * 0.04, Y: graph.Frame.Size.Height * 0.5})
	app.WaitUntil(time.Second, func() bool {
		v := app.Find("id:histogram-zone-label")
		return v != nil && v.Text == "Blacks"
	})

	// Moving mouse onto the photo stage clears graph hover and shows live RGB probe.
	// Wait for the async histogram sample before hovering: updateStageProbe only
	// runs on pointer events and ignores hovers while entry.sample is still nil.
	app.WaitUntil(2*time.Second, func() bool { return histReady.Load() > 0 })
	stage := app.Find("id:stage")
	app.HoverAt("id:stage", core.Point{X: stage.Frame.Size.Width * 0.5, Y: stage.Frame.Size.Height * 0.5})
	app.WaitFor("id:histogram-rgb-probe", 2*time.Second)
	for _, id := range []string{"id:histogram-probe-r", "id:histogram-probe-g", "id:histogram-probe-b"} {
		if got := app.Find(id).Text; !strings.HasSuffix(got, "%") {
			t.Fatalf("%s = %q, want percentage", id, got)
		}
	}

	// Collapsing Histogram hides its body and persists across sidebar toggle.
	app.Press("id:inspector-section-toggle:histogram")
	if app.Find("id:inspector-section-toggle:histogram").Props.Expanded {
		t.Fatal("histogram section did not collapse")
	}
	if app.Exists("id:histogram-canvas") {
		t.Fatal("histogram body should hide when collapsed")
	}
	app.Press("id:right-sidebar-toggle")
	app.WaitForGone("id:right-sidebar", time.Second)
	app.Press("id:right-sidebar-toggle")
	app.WaitFor("id:right-sidebar", time.Second)
	if app.Find("id:inspector-section-toggle:histogram").Props.Expanded {
		t.Fatal("histogram collapsed state was not preserved")
	}
}

func TestHistogramClippingToggleAndOverlay(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless clipping overlay test")
	}
	// Create a high-contrast PNG with pure black (shadow clip), midtones, and pure white (highlight clip).
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "clipped.png")
	img := image.NewRGBA(image.Rect(0, 0, 120, 80))
	for y := range 80 {
		for x := range 120 {
			switch {
			case x < 40:
				img.SetRGBA(x, y, color.RGBA{0, 0, 0, 255})
			case x >= 80:
				img.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
			default:
				img.SetRGBA(x, y, color.RGBA{120, 140, 160, 255})
			}
		}
	}
	writeHistogramTestPNG(t, imgPath, img)

	app := nsgotest.Start(t, Root,
		nsgotest.Size(1000, 680),
		nsgotest.Environment(core.Environment{
			OS:           core.OSMacOS,
			Idiom:        core.IdiomDesktop,
			ReduceMotion: true,
		}),
	)
	app.ImageSizes = map[string]core.Size{
		fileURL(imgPath): {Width: 120, Height: 80},
	}
	app.DropFiles("id:stage", fileURL(imgPath))
	shown(t, app, "clipped.png")

	// Pressing J with the right sidebar closed still enables clipping overlay on the stage.
	if app.Exists("id:clipping-overlay") {
		t.Fatal("clipping overlay should start off")
	}
	app.Key("j")
	app.WaitFor("id:clipping-overlay", 2*time.Second)

	// Open Inspector: both corner clipping triangles reflect the active state.
	app.Key("i")
	app.WaitFor("id:histogram-shadow-clip", time.Second)
	if !app.Find("id:histogram-shadow-clip").Props.Pressed {
		t.Fatal("shadow clipping toggle should be pressed after J")
	}
	if !app.Find("id:histogram-highlight-clip").Props.Pressed {
		t.Fatal("highlight clipping toggle should be pressed after J")
	}

	// Pressing J again turns both off and unmounts the clipping overlay.
	app.Key("j")
	app.WaitForGone("id:clipping-overlay", time.Second)
	if app.Find("id:histogram-shadow-clip").Props.Pressed || app.Find("id:histogram-highlight-clip").Props.Pressed {
		t.Fatal("second J press should turn both clipping indicators off")
	}

	// Clicking only the highlight clipping triangle enables only highlight clipping.
	app.Press("id:histogram-highlight-clip")
	app.WaitFor("id:clipping-overlay", time.Second)
	if app.Find("id:histogram-shadow-clip").Props.Pressed {
		t.Fatal("shadow clipping should stay off when only highlight button is pressed")
	}
	if !app.Find("id:histogram-highlight-clip").Props.Pressed {
		t.Fatal("highlight clipping should be pressed")
	}

	// Clicking highlight button again turns it off.
	app.Press("id:histogram-highlight-clip")
	app.WaitForGone("id:clipping-overlay", time.Second)
}

type colorShiftRawEngine struct {
	fullW, fullH int
}

func (e *colorShiftRawEngine) Available() bool { return true }
func (e *colorShiftRawEngine) Warmup()         {}
func (e *colorShiftRawEngine) Evict(string)    {}
func (e *colorShiftRawEngine) Close()          {}

func (e *colorShiftRawEngine) Render(_ context.Context, req rawengine.Request) (rawengine.Frame, error) {
	prof := req.Profile
	if prof == "" {
		prof = "Adobe Color"
	}
	w, h := e.fullW, e.fullH
	if req.MaxEdge > 0 && max(w, h) > req.MaxEdge {
		if w >= h {
			h = max(1, h*req.MaxEdge/w)
			w = req.MaxEdge
		} else {
			w = max(1, w*req.MaxEdge/h)
			h = req.MaxEdge
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	c := color.RGBA{240, 40, 40, 255} // reddish for Adobe Color
	if prof == "Camera Vivid" {
		c = color.RGBA{30, 60, 245, 255} // bluish for Camera Vivid
	}
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, c)
		}
	}
	return rawengine.Frame{
		Image:      img,
		FullWidth:  e.fullW,
		FullHeight: e.fullH,
		Full:       req.Full,
		Camera:     "Sony ILCE-7M4",
		Profile:    prof,
		Profiles: []rawengine.ProfileOption{
			{Name: "Adobe Color", Group: rawengine.ProfileAdobe},
			{Name: "Camera Vivid", Group: rawengine.ProfileCamera},
		},
	}, nil
}

// probeText is the stage probe's readout for channel ("r", "g" or "b"), or ""
// while the probe isn't showing.
func probeText(app *nsgotest.App, channel string) string {
	vs := app.Query("id:histogram-probe-" + channel)
	if len(vs) == 0 {
		return ""
	}
	return vs[0].Text
}

// hoverUntilProbe moves the pointer about the stage's center until the
// probe's red and blue readouts start with r and b. The probe reads the
// histogram showing when the pointer moves, and a photo's histogram can
// arrive after a first hover (or an earlier frame's after it), so a single
// hover can read a stale one or none.
func hoverUntilProbe(t *testing.T, app *nsgotest.App, r, b string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for i := 0; ; i++ {
		stage := app.Find("id:stage")
		x := stage.Frame.Size.Width * 0.5
		if i%2 == 1 {
			x++
		}
		app.HoverAt("id:stage", core.Point{X: x, Y: stage.Frame.Size.Height * 0.5})
		app.Settle()
		gotR, gotB := probeText(app, "r"), probeText(app, "b")
		if strings.HasPrefix(gotR, r) && strings.HasPrefix(gotB, b) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("stage probe reads R %q, B %q; want R %s…, B %s…", gotR, gotB, r, b)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestHistogramRecomputesOnRawProfileSwitch(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless RAW profile histogram test")
	}
	origEngine := newRawEngine
	origReady := onHistogramReady
	origDelay := rawSettleDelay
	newRawEngine = func() rawengine.Engine { return &colorShiftRawEngine{fullW: 4000, fullH: 3000} }
	rawSettleDelay = 0
	var histReady atomic.Int64
	onHistogramReady = func(string, time.Duration) { histReady.Add(1) }
	t.Cleanup(func() {
		newRawEngine = origEngine
		rawSettleDelay = origDelay
		onHistogramReady = origReady
	})

	dir := t.TempDir()
	rawPath := filepath.Join(dir, "DSC0002.ARW")
	if err := os.WriteFile(rawPath, []byte("fake raw"), 0o644); err != nil {
		t.Fatal(err)
	}

	app := nsgotest.Start(t, Root,
		nsgotest.Size(1000, 680),
		nsgotest.Environment(core.Environment{
			OS:           core.OSMacOS,
			Idiom:        core.IdiomDesktop,
			ReduceMotion: true,
		}),
	)
	app.ImageSizes = map[string]core.Size{
		fileURL(rawPath): {Width: 4000, Height: 3000},
	}
	app.DropFiles("id:stage", fileURL(rawPath))
	shown(t, app, "DSC0002.ARW")

	app.Key("i")
	app.WaitFor("id:basic-profile-field", 2*time.Second)

	// Adobe Color renders reddish (R ~94%, B ~16%).
	hoverUntilProbe(t, app, "94.", "15.")

	// Switch to Camera Vivid -> histogram sample recomputes to bluish (R ~12%, B ~96%).
	readyBefore := histReady.Load()
	app.Press("id:basic-profile-field")
	app.WaitFor("id:profile:Camera Vivid", time.Second)
	app.Press("id:profile:Camera Vivid")
	app.Key("escape")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:basic-profile-value").Text == "Camera Vivid"
	})
	// The stage keeps probing the previous histogram until the new frame's
	// arrives.
	app.WaitUntil(5*time.Second, func() bool { return histReady.Load() > readyBefore })
	hoverUntilProbe(t, app, "11.", "96.")
}

func TestHistogramVisualOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("real macOS window test")
	}

	dir := t.TempDir()

	// Photo 1: Rich sunset mountain landscape with balanced shadows, warm highlights,
	// cool sky blues, and realistic EXIF metadata so the Lightroom RGB overlap
	// histogram and exposure strip look authentic.
	sunsetPath := filepath.Join(dir, "01_sunset.jpg")
	{
		const w, h = 1200, 800
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := range h {
			ty := float64(y) / float64(h)
			for x := range w {
				tx := float64(x) / float64(w)
				var r, g, b float64
				switch {
				case ty < 0.52:
					// Sky gradient: deep indigo-blue zenith -> warm peach/gold horizon.
					k := ty / 0.52
					r = 38*(1-k) + 242*k + 18*(tx-0.5)
					g = 72*(1-k) + 158*k - 14*(tx-0.5)
					b = 156*(1-k) + 92*k + 26*(1-tx)
					// Bright sun glow near right horizon.
					dx := (tx - 0.68) * 1.5
					dy := (ty - 0.42) * 2.2
					glow := 1.0 / (1.0 + 18*(dx*dx+dy*dy))
					r += 110 * glow
					g += 95 * glow
					b += 55 * glow
				case ty < 0.72:
					// Pine forest ridge (rich greens & teal shadows).
					k := (ty - 0.52) / 0.20
					r = 32 + 45*(1-k)*tx
					g = 86 + 62*(1-k)*(1-tx*0.4)
					b = 58 + 42*(1-k)
				default:
					// Reflective lake water mirroring sky + dark foreground shore.
					k := (ty - 0.72) / 0.28
					r = 128*(1-k) + 24*k + 22*tx
					g = 112*(1-k) + 32*k
					b = 148*(1-k) + 48*k
				}
				clamp := func(v float64) uint8 {
					if v < 0 {
						return 0
					}
					if v > 255 {
						return 255
					}
					return uint8(v)
				}
				img.SetRGBA(x, y, color.RGBA{clamp(r), clamp(g), clamp(b), 255})
			}
		}
		// Reuse PhoneJPEG's EXIF header by patching pixels? Simpler: write clean JPEG
		// with exiftest helper or write directly; let's attach real EXIF via PhoneJPEG
		// as Photo 2 and write rich sunset as Photo 1, plus a clipped photo as Photo 2.
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(sunsetPath, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Photo 2: High-contrast scene with deliberate pure-black shadow clipping
	// (left silhouette) and pure-white highlight clipping (sun disc) + rich midtones.
	clippedPath := filepath.Join(dir, "02_clipped.png")
	{
		const w, h = 1200, 800
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := range h {
			ty := float64(y) / float64(h)
			for x := range w {
				tx := float64(x) / float64(w)
				dx := (tx - 0.74) * 1.5
				dy := (ty - 0.28)
				switch {
				case tx < 0.24 && ty > 0.35:
					// Pure black shadow silhouette (clips shadows -> blue overlay).
					img.SetRGBA(x, y, color.RGBA{0, 0, 0, 255})
				case dx*dx+dy*dy < 0.025:
					// Blown-out sun disc (clips highlights -> red overlay).
					img.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
				default:
					r := uint8(45 + 175*tx)
					g := uint8(60 + 135*(1-ty))
					b := uint8(95 + 125*(1-tx*0.6))
					img.SetRGBA(x, y, color.RGBA{r, g, b, 255})
				}
			}
		}
		writeHistogramTestPNG(t, clippedPath, img)
	}

	// Photo 3: PhoneJPEG with full EXIF exposure metadata (ISO, focal length, aperture, shutter).
	if _, err := exiftest.PhoneJPEG(dir); err != nil {
		t.Fatal(err)
	}

	launchPath = sunsetPath
	defer func() { launchPath = "" }()

	app := nsgotest.Start(t, Root, nsgotest.Size(1160, 740))
	app.WaitUntil(5*time.Second, func() bool {
		vs := app.Query("id:photo:01_sunset.jpg")
		return len(vs) > 0 && vs[0].Style.Opacity == 1
	})

	// Open Inspector with Histogram at top.
	app.Key("i")
	slidePanels(app)
	app.WaitFor("id:histogram-canvas", 2*time.Second)
	time.Sleep(400 * time.Millisecond)
	app.Screenshot("histogram-sunset")

	// Hover over the Exposure tonal zone on the histogram graph.
	graph := app.Find("id:histogram-graph")
	if graph != nil {
		app.HoverAt("id:histogram-graph", core.Point{X: graph.Frame.Size.Width * 0.5, Y: graph.Frame.Size.Height * 0.5})
		app.WaitFor("id:histogram-zone-label", 2*time.Second)
		time.Sleep(250 * time.Millisecond)
		app.Screenshot("histogram-hover-zone")
	}

	// Hover over the bright sunset glow on the stage to show live RGB probe.
	stage := app.Find("id:stage")
	if stage != nil {
		app.HoverAt("id:stage", core.Point{X: stage.Frame.Size.Width * 0.62, Y: stage.Frame.Size.Height * 0.45})
		app.WaitFor("id:histogram-rgb-probe", 2*time.Second)
		time.Sleep(250 * time.Millisecond)
		app.Screenshot("histogram-rgb-probe")
	}

	// Move pointer to sidebar header (neutral resting state) before stepping.
	app.Hover("id:right-sidebar-header")

	// Step to 02_clipped.png and toggle Lightroom clipping warnings (J).
	app.Key("right")
	app.WaitUntil(5*time.Second, func() bool {
		vs := app.Query("id:photo:02_clipped.png")
		return len(vs) > 0 && vs[0].Style.Opacity == 1
	})
	app.Key("j")
	app.WaitFor("id:clipping-overlay", 3*time.Second)
	time.Sleep(400 * time.Millisecond)
	app.Screenshot("histogram-clipping-overlay")

	// Step to IMG_0001.jpg to verify EXIF exposure summary below the histogram.
	app.Key("j") // turn clipping off
	app.Key("right")
	app.WaitUntil(5*time.Second, func() bool {
		v := app.Find("id:histogram-exposure")
		return v != nil && strings.Contains(v.Text, "ISO")
	})
	time.Sleep(300 * time.Millisecond)
	app.Screenshot("histogram-exif-exposure")
}
