package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/exiftest"
	"github.com/jiaz/pica/internal/lensfun"
	"github.com/jiaz/pica/internal/rawengine"
)

func TestRightSidebarTogglePositionAndCollapsibleSections(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless right-sidebar collapsible sections test")
	}
	fake := &fakeRawEngine{
		fullW:  4608,
		fullH:  3072,
		camera: "Sony ILCE-7M4",
		profiles: []rawengine.ProfileOption{
			{Name: "RAWmakase Color", Group: rawengine.ProfileBuiltin},
			{Name: "Adobe Color", Group: rawengine.ProfileAdobe},
			{Name: "Camera FL", Group: rawengine.ProfileCamera},
		},
	}
	origEngine := newRawEngine
	origDelay := rawSettleDelay
	newRawEngine = func() rawengine.Engine { return fake }
	rawSettleDelay = 0
	t.Cleanup(func() {
		newRawEngine = origEngine
		rawSettleDelay = origDelay
	})

	dir := t.TempDir()
	rawPath := filepath.Join(dir, "DSC0001.ARW")
	if err := os.WriteFile(rawPath, []byte("fake raw"), 0o644); err != nil {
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
		fileURL(rawPath): {Width: 1616, Height: 1080},
	}
	app.DropFiles("id:stage", fileURL(rawPath))
	shown(t, app, "DSC0001.ARW")

	windowOrigin := func(v *nsgotest.View) (core.Points, core.Points) {
		x, y := v.Frame.Origin.X, v.Frame.Origin.Y
		for p := v.Parent; p != nil; p = p.Parent {
			x += p.Frame.Origin.X
			y += p.Frame.Origin.Y
		}
		return x, y
	}

	// Floating right-sidebar toggle sits at the top-right when closed.
	closedToggle := app.WaitFor("id:right-sidebar-toggle", time.Second)
	closedX, closedY := windowOrigin(closedToggle)

	// Opening the right sidebar keeps the toggle button in the exact same spot.
	app.Press("id:right-sidebar-toggle")
	app.WaitFor("id:right-sidebar", time.Second)
	openToggle := app.Find("id:right-sidebar-toggle")
	if gotX, gotY := windowOrigin(openToggle); gotX != closedX || gotY != closedY {
		t.Fatalf("right-sidebar-toggle moved on open: closed (%v,%v), open (%v,%v)", closedX, closedY, gotX, gotY)
	}

	// Floating bottom toolbar must not contain removed info or profile controls.
	app.Hover("id:stage")
	if app.Exists("id:toolbar-info") || app.Exists("id:toolbar-profile") {
		t.Fatal("floating toolbar should not contain toolbar-info or toolbar-profile")
	}

	// Both Basic Adjustment and Info sections start expanded, with no right-side header summary text.
	app.WaitFor("id:basic-profile-field", 2*time.Second)
	if !app.Find("id:inspector-section-toggle:basic-adjustment").Props.Expanded {
		t.Fatal("basic-adjustment section should start expanded")
	}
	if !app.Find("id:inspector-section-toggle:info").Props.Expanded {
		t.Fatal("info section should start expanded")
	}
	if app.Exists("id:inspector-section-summary:basic-adjustment") || app.Exists("id:inspector-section-summary:info") {
		t.Fatal("section headers should not render right-side summary text")
	}
	if got := app.Find("id:basic-profile-value").Text; got != "RAWmakase Color" {
		t.Fatalf("initial basic-profile-value = %q, want RAWmakase Color", got)
	}
	if !app.Exists("id:info") {
		t.Fatal("info section body should be mounted when expanded")
	}

	// Collapse Basic Adjustment: its body hides while Info remains expanded.
	app.Press("id:inspector-section-toggle:basic-adjustment")
	if app.Find("id:inspector-section-toggle:basic-adjustment").Props.Expanded {
		t.Fatal("basic-adjustment section did not collapse")
	}
	if app.Exists("id:basic-profile-field") {
		t.Fatal("basic-adjustment body should hide when collapsed")
	}
	if !app.Find("id:inspector-section-toggle:info").Props.Expanded || !app.Exists("id:info") {
		t.Fatal("collapsing basic-adjustment should leave info expanded")
	}

	// Collapse Info: its body hides cleanly with no header summary.
	app.Press("id:inspector-section-toggle:info")
	if app.Find("id:inspector-section-toggle:info").Props.Expanded {
		t.Fatal("info section did not collapse")
	}
	if app.Exists("id:info") {
		t.Fatal("info body should hide when collapsed")
	}
	if app.Exists("id:inspector-section-summary:info") {
		t.Fatal("collapsed info header should not show right-side summary")
	}

	// Expand Basic Adjustment again, open the profile browser, choose Camera
	// FL and close it.
	app.Press("id:inspector-section-toggle:basic-adjustment")
	app.WaitFor("id:basic-profile-field", time.Second)
	app.Press("id:basic-profile-field")
	app.WaitFor("id:profile:Camera FL", time.Second)
	app.Press("id:profile:Camera FL")
	app.Press("id:profile-browser-back")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:basic-profile-value").Text == "Camera FL"
	})

	// Closing and reopening via right-sidebar-toggle preserves each section's expand/collapse state.
	app.Press("id:right-sidebar-toggle")
	app.WaitForGone("id:right-sidebar", time.Second)
	app.Press("id:right-sidebar-toggle")
	app.WaitFor("id:right-sidebar", time.Second)
	if !app.Find("id:inspector-section-toggle:basic-adjustment").Props.Expanded {
		t.Fatal("basic-adjustment expanded state was not preserved across sidebar toggle")
	}
	if app.Find("id:inspector-section-toggle:info").Props.Expanded {
		t.Fatal("info collapsed state was not preserved across sidebar toggle")
	}
}

func TestRightSidebarSectionStatesPersistAcrossRunsAndShortcuts(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless right-sidebar persistence & shortcut test")
	}
	dir := t.TempDir()
	jpgPath, err := exiftest.PhoneJPEG(dir)
	if err != nil {
		t.Fatal(err)
	}

	app := nsgotest.Start(t, Root,
		nsgotest.Size(960, 640),
		nsgotest.Environment(core.Environment{
			OS:           core.OSMacOS,
			Idiom:        core.IdiomDesktop,
			ReduceMotion: true,
		}),
		nsgotest.Storage(map[string]string{
			"info.shown":         persistedJSON(t, true),
			"inspector.sections": persistedJSON(t, `{"basic-adjustment":false,"info":false}`),
		}),
	)
	app.ImageSizes = map[string]core.Size{
		fileURL(jpgPath): {Width: 4032, Height: 3024},
	}
	app.DropFiles("id:stage", fileURL(jpgPath))
	shown(t, app, "IMG_0001.jpg")
	app.WaitFor("id:right-sidebar", time.Second)

	// Both sections restore their persisted collapsed states.
	if app.Find("id:inspector-section-toggle:basic-adjustment").Props.Expanded {
		t.Fatal("basic-adjustment should restore persisted collapsed state")
	}
	if app.Find("id:inspector-section-toggle:info").Props.Expanded {
		t.Fatal("info should restore persisted collapsed state")
	}

	// Pressing 'i' while Info is collapsed expands Info rather than closing the sidebar.
	app.Key("i")
	if !app.Find("id:inspector-section-toggle:info").Props.Expanded {
		t.Fatal("pressing i should expand collapsed info section")
	}
	if !app.Exists("id:right-sidebar") {
		t.Fatal("right-sidebar should remain open after expanding info")
	}

	// Pressing 'p' expands collapsed Basic Adjustment (empty on JPEG: no Profile row);
	// pressing 'p' again collapses Basic Adjustment while Info stays open.
	app.Key("p")
	if !app.Find("id:inspector-section-toggle:basic-adjustment").Props.Expanded {
		t.Fatal("pressing p should expand collapsed basic-adjustment section")
	}
	if app.Exists("id:basic-profile-row") {
		t.Fatal("Profile row must not show for JPEG photos")
	}
	app.Key("p")
	if app.Find("id:inspector-section-toggle:basic-adjustment").Props.Expanded {
		t.Fatal("pressing p again should collapse basic-adjustment on JPEG while info is open")
	}
	if !app.Exists("id:right-sidebar") {
		t.Fatal("right-sidebar should stay open while info is expanded")
	}

	// Pressing 'i' while Info is already expanded closes the right sidebar.
	app.Key("i")
	app.WaitForGone("id:right-sidebar", time.Second)
}

func TestRightSidebarVisualOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("real macOS window test")
	}
	makeGradientImg := func(w, h int, c0, c1 color.RGBA) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				t := float64(x+y) / float64(w+h)
				img.SetRGBA(x, y, color.RGBA{
					R: uint8(float64(c0.R)*(1-t) + float64(c1.R)*t),
					G: uint8(float64(c0.G)*(1-t) + float64(c1.G)*t),
					B: uint8(float64(c0.B)*(1-t) + float64(c1.B)*t),
					A: 255,
				})
			}
		}
		return img
	}
	encodeJPEG := func(img image.Image) []byte {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}

	fake := &fakeRawEngine{
		fullW:       4608,
		fullH:       3072,
		camera:      "Sony ILCE-7M4",
		lensProfile: "Adobe (Sony FE 24-70mm F2.8 GM II)",
		lensSource:  rawengine.LensSourceAdobe,
		profiles: []rawengine.ProfileOption{
			{Name: "RAWmakase Color", Group: rawengine.ProfileBuiltin},
			{Name: "RAWmakase Standard", Group: rawengine.ProfileBuiltin},
			{Name: "Adobe Color", Group: rawengine.ProfileAdobe},
			{Name: "Adobe Vivid", Group: rawengine.ProfileAdobe},
			{Name: "Adobe Landscape", Group: rawengine.ProfileAdobe},
			{Name: "Adobe Portrait", Group: rawengine.ProfileAdobe},
			{Name: "Camera FL", Group: rawengine.ProfileCamera},
			{Name: "Camera VV", Group: rawengine.ProfileCamera},
		},
		renderImg: func(w, h int) *image.RGBA {
			return makeGradientImg(w, h, color.RGBA{46, 122, 168, 255}, color.RGBA{222, 126, 74, 255})
		},
	}
	origEngine := newRawEngine
	origDelay := rawSettleDelay
	newRawEngine = func() rawengine.Engine { return fake }
	rawSettleDelay = 0
	t.Cleanup(func() {
		newRawEngine = origEngine
		rawSettleDelay = origDelay
	})

	dir := filepath.Join(t.TempDir(), "KyotoRAW")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	prevBytes := encodeJPEG(makeGradientImg(1200, 800, color.RGBA{46, 122, 168, 255}, color.RGBA{222, 126, 74, 255}))
	arwPath := filepath.Join(dir, "DSC0128.ARW")
	if err := os.WriteFile(arwPath, exiftest.TIFFWithJPEG(prevBytes, 1), 0o644); err != nil {
		t.Fatal(err)
	}

	launchPath = arwPath
	t.Cleanup(func() { launchPath = "" })
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1160, 760),
		nsgotest.Storage(map[string]string{
			"toolbar.pinned": persistedJSON(t, true),
		}),
	)
	app.WaitFor("id:right-sidebar-toggle", 3*time.Second)
	app.Settle()
	app.Screenshot("right-sidebar-closed")

	// Open the right sidebar via the top-right glass toggle: Basic Adjustment Profile field + Info.
	app.Press("id:right-sidebar-toggle")
	slidePanels(app)
	app.WaitFor("id:basic-profile-field", 3*time.Second)
	app.Settle()
	app.Screenshot("right-sidebar-open-both")

	// Open the profile browser to show grouped camera profiles.
	app.Press("id:basic-profile-field")
	app.WaitFor("id:profile:Camera FL", 2*time.Second)
	app.Settle()
	app.Screenshot("right-sidebar-profile-browser")

	// Choose Camera FL, close the browser and capture the settled state.
	app.Press("id:profile:Camera FL")
	app.Key("escape")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:basic-profile-value").Text == "Camera FL"
	})
	app.Settle()
	app.Screenshot("right-sidebar-profile-selected")

	// Collapse Basic Adjustment to verify clean header without right-side info.
	app.Press("id:inspector-section-toggle:basic-adjustment")
	time.Sleep(350 * time.Millisecond)
	app.Settle()
	app.Screenshot("right-sidebar-basic-collapsed")
}

func TestLensCorrectionToggleAndPersistence(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless lens correction toggle test")
	}
	fake := &fakeRawEngine{
		fullW:       6000,
		fullH:       4000,
		camera:      "Sony ILCE-7M4",
		lensProfile: "Adobe (Sony FE 24-70mm F2.8 GM II)",
		lensSource:  rawengine.LensSourceAdobe,
		profiles: []rawengine.ProfileOption{
			{Name: "RAWmakase Color", Group: rawengine.ProfileBuiltin},
			{Name: "Adobe Color", Group: rawengine.ProfileAdobe},
		},
	}
	origEngine := newRawEngine
	origDelay := rawSettleDelay
	newRawEngine = func() rawengine.Engine { return fake }
	rawSettleDelay = 0
	t.Cleanup(func() {
		newRawEngine = origEngine
		rawSettleDelay = origDelay
	})

	dir := t.TempDir()
	rawPath := filepath.Join(dir, "DSC0001.ARW")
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
		nsgotest.Storage(map[string]string{
			"info.shown": persistedJSON(t, true),
		}),
	)
	app.ImageSizes = map[string]core.Size{
		fileURL(rawPath): {Width: 1616, Height: 1080},
	}
	app.DropFiles("id:stage", fileURL(rawPath))
	shown(t, app, "DSC0001.ARW")

	// Default lens correction is ON and matched Adobe profile displays in Inspector.
	app.WaitFor("id:lens-correction-profile", 2*time.Second)
	if got := app.Find("id:lens-correction-profile").Text; got != "Adobe (Sony FE 24-70mm F2.8 GM II)" {
		t.Fatalf("lens-correction-profile = %q, want Adobe (Sony FE 24-70mm F2.8 GM II)", got)
	}
	if got := app.Find("id:lens-correction-source").Text; got != "Adobe Profile" {
		t.Fatalf("lens-correction-source = %q, want Adobe Profile", got)
	}
	if app.Exists("id:inspector-section-summary:lens-correction") {
		t.Fatal("lens-correction header should not render right-side summary text")
	}
	if !app.Find("id:lens-correction-toggle").Props.Checked {
		t.Fatal("lens-correction-toggle should start checked")
	}
	if req := fake.last(); !req.LensCorrection {
		t.Fatalf("initial RAW render request had LensCorrection=false, want true")
	}

	// Toggle lens correction OFF -> triggers immediate GPU re-render with LensCorrection=false.
	beforeCount := fake.count()
	app.Press("id:lens-correction-toggle")
	app.WaitUntil(2*time.Second, func() bool {
		return fake.count() > beforeCount && !fake.last().LensCorrection
	})
	if app.Find("id:lens-correction-toggle").Props.Checked {
		t.Fatal("lens-correction-toggle should be unchecked after toggle off")
	}
	if got := app.Find("id:lens-correction-source").Text; got != "Distortion and vignetting correction disabled." {
		t.Fatalf("lens-correction-source after toggle off = %q", got)
	}

	// Toggle lens correction back ON -> triggers immediate GPU re-render with LensCorrection=true.
	beforeCount = fake.count()
	app.Press("id:lens-correction-toggle")
	app.WaitUntil(2*time.Second, func() bool {
		return fake.count() > beforeCount && fake.last().LensCorrection
	})
	if !app.Find("id:lens-correction-toggle").Props.Checked {
		t.Fatal("lens-correction-toggle should be checked after toggle on")
	}
}

func TestLensCorrectionPersistedOffOnLaunch(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless lens correction persisted-off test")
	}
	fake := &fakeRawEngine{
		fullW:       6000,
		fullH:       4000,
		camera:      "Sony ILCE-7M4",
		lensProfile: "Sony built-in",
		lensSource:  rawengine.LensSourceBuiltin,
	}
	origEngine := newRawEngine
	origDelay := rawSettleDelay
	newRawEngine = func() rawengine.Engine { return fake }
	rawSettleDelay = 0
	t.Cleanup(func() {
		newRawEngine = origEngine
		rawSettleDelay = origDelay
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
		nsgotest.Storage(map[string]string{
			"info.shown":         persistedJSON(t, true),
			"raw.lensCorrection": persistedJSON(t, false),
		}),
	)
	app.ImageSizes = map[string]core.Size{
		fileURL(rawPath): {Width: 1616, Height: 1080},
	}
	app.DropFiles("id:stage", fileURL(rawPath))
	shown(t, app, "DSC0002.ARW")

	app.WaitFor("id:lens-correction-profile", 2*time.Second)
	if req := fake.last(); req.LensCorrection {
		t.Fatalf("expected LensCorrection=false when persisted off")
	}
	if app.Find("id:lens-correction-toggle").Props.Checked {
		t.Fatal("lens-correction-toggle should be unchecked when persisted off")
	}
}

func TestLensfunFallbackDownloadAndRemoveRefreshesRAW(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless Lensfun download & remove test")
	}

	installed := false
	manifest := lensfun.Manifest{
		Version: 1730000000,
		Lenses:  1578,
		Cameras: 1059,
	}

	fake := &fakeRawEngine{
		fullW:  6000,
		fullH:  4000,
		camera: "Canon EOS R6",
	}
	origEngine := newRawEngine
	origDelay := rawSettleDelay
	origDir := lensfunDir
	origStatus := statusLensfun
	origInstall := installLensfun
	origRemove := removeLensfun

	newRawEngine = func() rawengine.Engine { return fake }
	rawSettleDelay = 0
	lensfunDir = func() string { return filepath.Join(t.TempDir(), "lensfun") }
	statusLensfun = func(string) (lensfun.Manifest, bool) {
		if installed {
			return manifest, true
		}
		return lensfun.Manifest{}, false
	}
	installLensfun = func(_ context.Context, _ string, onProgress func(int64, int64)) (lensfun.Manifest, bool, error) {
		if onProgress != nil {
			onProgress(256000, 512000)
		}
		installed = true
		fake.mu.Lock()
		fake.lensProfile = "Canon EF 70-200mm f/2.8L IS II USM"
		fake.lensSource = rawengine.LensSourceLensfun
		fake.mu.Unlock()
		return manifest, true, nil
	}
	removeLensfun = func(string) error {
		installed = false
		fake.mu.Lock()
		fake.lensProfile = ""
		fake.lensSource = rawengine.LensSourceNone
		fake.mu.Unlock()
		return nil
	}
	t.Cleanup(func() {
		newRawEngine = origEngine
		rawSettleDelay = origDelay
		lensfunDir = origDir
		statusLensfun = origStatus
		installLensfun = origInstall
		removeLensfun = origRemove
	})

	dir := t.TempDir()
	rawPath := filepath.Join(dir, "IMG_0010.CR3")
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
		nsgotest.Storage(map[string]string{
			"info.shown": persistedJSON(t, true),
		}),
	)
	app.ImageSizes = map[string]core.Size{
		fileURL(rawPath): {Width: 1616, Height: 1080},
	}
	app.DropFiles("id:stage", fileURL(rawPath))
	shown(t, app, "IMG_0010.CR3")

	// No Adobe or built-in profile matched and Lensfun isn't installed -> fallback download card shows.
	app.WaitFor("id:lensfun-download", 2*time.Second)
	if got := app.Find("id:lens-correction-empty-profile").Text; got != "No matching lens profile found." {
		t.Fatalf("empty profile hint = %q, want No matching lens profile found.", got)
	}

	// Click Download Lensfun -> installs DB, evicts native cache, re-renders RAW with Lensfun profile.
	beforeCount := fake.count()
	app.Press("id:lensfun-download")
	app.WaitFor("id:lens-correction-profile", 2*time.Second)
	if fake.count() <= beforeCount {
		t.Fatal("expected RAW to re-render after Lensfun download")
	}
	if got := app.Find("id:lens-correction-profile").Text; got != "Canon EF 70-200mm f/2.8L IS II USM" {
		t.Fatalf("lens-correction-profile = %q, want Canon EF 70-200mm f/2.8L IS II USM", got)
	}
	if got := app.Find("id:lens-correction-source").Text; got != "Lensfun" {
		t.Fatalf("lens-correction-source = %q, want Lensfun", got)
	}
	if app.Exists("id:lensfun-fallback-card") {
		t.Fatal("lensfun fallback card should hide once matched")
	}

	// Open standalone Settings window and remove Lensfun database -> RAW refreshes back to None and fallback card returns.
	app.Key("mod+,")
	settings := app.Surface("title:Settings")
	settings.WaitFor("id:settings-lensfun-remove", 2*time.Second)
	settings.Press("id:settings-lensfun-remove")
	settings.WaitFor("id:settings-lensfun-download", 2*time.Second)
	settings.Close()
	app.WaitFor("id:lensfun-download", 2*time.Second)
	if app.Exists("id:lens-correction-profile") {
		t.Fatal("lens-correction-profile should hide after Lensfun remove")
	}
}

func TestLensfunFallbackVisualOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("real macOS window test")
	}
	makeGradientImg := func(w, h int, c0, c1 color.RGBA) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				t := float64(x+y) / float64(w+h)
				img.SetRGBA(x, y, color.RGBA{
					R: uint8(float64(c0.R)*(1-t) + float64(c1.R)*t),
					G: uint8(float64(c0.G)*(1-t) + float64(c1.G)*t),
					B: uint8(float64(c0.B)*(1-t) + float64(c1.B)*t),
					A: 255,
				})
			}
		}
		return img
	}
	encodeJPEG := func(img image.Image) []byte {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}

	fake := &fakeRawEngine{
		fullW:  6000,
		fullH:  4000,
		camera: "Canon EOS R6",
		profiles: []rawengine.ProfileOption{
			{Name: "RAWmakase Color", Group: rawengine.ProfileBuiltin},
			{Name: "Adobe Color", Group: rawengine.ProfileAdobe},
		},
		renderImg: func(w, h int) *image.RGBA {
			return makeGradientImg(w, h, color.RGBA{52, 86, 134, 255}, color.RGBA{186, 134, 92, 255})
		},
	}
	origEngine := newRawEngine
	origDelay := rawSettleDelay
	origStatus := statusLensfun
	newRawEngine = func() rawengine.Engine { return fake }
	rawSettleDelay = 0
	statusLensfun = func(string) (lensfun.Manifest, bool) { return lensfun.Manifest{}, false }
	t.Cleanup(func() {
		newRawEngine = origEngine
		rawSettleDelay = origDelay
		statusLensfun = origStatus
	})

	dir := filepath.Join(t.TempDir(), "CanonRAW")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	prevBytes := encodeJPEG(makeGradientImg(1200, 800, color.RGBA{52, 86, 134, 255}, color.RGBA{186, 134, 92, 255}))
	rawPath := filepath.Join(dir, "IMG_0042.CR3")
	if err := os.WriteFile(rawPath, exiftest.TIFFWithJPEG(prevBytes, 1), 0o644); err != nil {
		t.Fatal(err)
	}

	launchPath = rawPath
	t.Cleanup(func() { launchPath = "" })
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1160, 760),
		nsgotest.Storage(map[string]string{
			"info.shown": persistedJSON(t, true),
		}),
	)
	app.WaitFor("id:lensfun-download", 3*time.Second)
	app.Settle()
	app.Screenshot("lensfun-fallback-inspector")
}
