package main

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/folder"
	"github.com/jiaz/pica/internal/thumbcache"
)

// clipInfo is what a headless test's clips report as they open: 1080p, 5 s.
var clipInfo = core.VideoInfo{Duration: 5 * time.Second, Size: core.Size{Width: 1920, Height: 1080}}

// clipApp opens a folder of a.png, b.mp4, c.MOV, d.png and e.png at a.png,
// shown, and returns the app, the folder and the viewer. Headless nothing
// plays: a test reports a clip opening with app.Play.
func clipApp(t *testing.T) (*nsgotest.App, string, *viewer) {
	t.Helper()
	if !folder.IsClip("x.mp4") {
		t.Skip("clips play on macOS")
	}
	if nsgotest.Target() != "" {
		t.Skip("reports clips opening as a platform does: headless")
	}
	var v *viewer
	onViewerCreated = func(nv *viewer) { v = nv }
	t.Cleanup(func() { onViewerCreated = nil })
	app := nsgotest.Start(t, Root, nsgotest.Size(900, 600))
	dir := photos(t, app, image.Pt(400, 300), image.Pt(300, 400), image.Pt(300, 300))
	// photos names them a.png, b.png, c.png: make them a.png, d.png, e.png
	// around the clips.
	for from, to := range map[string]string{"c.png": "e.png", "b.png": "d.png"} {
		if err := os.Rename(filepath.Join(dir, from), filepath.Join(dir, to)); err != nil {
			t.Fatal(err)
		}
		app.ImageSizes[fileURL(filepath.Join(dir, to))] = app.ImageSizes[fileURL(filepath.Join(dir, from))]
	}
	for _, name := range []string{"b.mp4", "c.MOV"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("not decoded headless"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	app.DropFiles("id:stage", fileURL(filepath.Join(dir, "a.png")))
	shown(t, app, "a.png")
	app.WaitUntil(2*time.Second, func() bool { f := v.folder.GetUntracked(); return f != nil && f.Len() == 5 })
	return app, dir, v
}

// arriveAtClip waits for clip name's player and reports it open.
func arriveAtClip(t *testing.T, app *nsgotest.App, name string) {
	t.Helper()
	app.WaitFor("id:clip:"+name, 2*time.Second)
	app.Play("id:clip:"+name, clipInfo)
	app.WaitUntil(time.Second, func() bool {
		v := app.Query("id:clip:" + name)
		return len(v) == 1 && v[0].Style.Opacity == 1
	})
}

func paused(t *testing.T, app *nsgotest.App, name string) bool {
	t.Helper()
	return app.FindMounted("id:clip:" + name).Video.Paused
}

func TestClipsAreListedInOrderAndOpenPausedOnTheirFirstFrame(t *testing.T) {
	app, dir, v := clipApp(t)
	if got, want := v.folder.GetUntracked().Names, []string{"a.png", "b.mp4", "c.MOV", "d.png", "e.png"}; !slices.Equal(got, want) {
		t.Fatalf("folder = %q, want %q", got, want)
	}
	app.Key("right")
	// The player mounts at once, hidden, while a.png still shows.
	if c := app.WaitFor("id:clip:b.mp4", time.Second); c.Style.Opacity != 0 {
		t.Fatalf("b.mp4 before it opened: opacity %v, want hidden", c.Style.Opacity)
	}
	if a := app.Find("id:photo:a.png"); a.Style.Opacity != 1 {
		t.Fatalf("a.png while b.mp4 opens: opacity %v, want shown", a.Style.Opacity)
	}
	arriveAtClip(t, app, "b.mp4")
	c := app.FindMounted("id:clip:b.mp4")
	if !c.Video.Paused || c.Video.Source != filepath.Join(dir, "b.mp4") || c.Video.Controls {
		t.Fatalf("b.mp4's player = %+v, want paused on its file with Pica's own controls", c.Video)
	}
	if c.Frame.Size.Width != 900 {
		t.Fatalf("b.mp4's frame = %+v, want the stage's", c.Frame)
	}
	app.Surface("title:b.mp4")
	// No photo view decodes a clip.
	if app.Exists("id:photo:b.mp4") || app.Exists("id:photo:c.MOV") {
		t.Fatal("a clip mounted an image view")
	}
	// The HUD holds while it is paused, with the clip's controls in place of
	// zoom and rotate.
	app.Advance(3 * time.Second)
	if op := app.Find("id:toolbar").Style.Opacity; op != 1 {
		t.Fatalf("HUD opacity on a paused clip = %v, want 1", op)
	}
	if got := app.Find("id:toolbar-clip-length").Text; got != "0:05" {
		t.Fatalf("length = %q, want 0:05", got)
	}
	if got := app.Find("id:toolbar-clip-elapsed").Text; got != "0:00" {
		t.Fatalf("elapsed = %q, want 0:00", got)
	}
}

func TestSpacePlaysAndPausesAClipAndStepsOnAPhoto(t *testing.T) {
	app, _, _ := clipApp(t)
	app.Key("space") // a photo: the next item
	arriveAtClip(t, app, "b.mp4")
	app.Key("space")
	if paused(t, app, "b.mp4") {
		t.Fatal("Space didn't play the clip")
	}
	if got := app.Find("id:toolbar-play").Props.Label; got != "Pause" {
		t.Fatalf("play button = %q, want Pause", got)
	}
	// Held, Space toggles once.
	app.KeyDown("space")
	app.KeyDown("space")
	app.KeyDown("space")
	app.KeyUp("space")
	if !paused(t, app, "b.mp4") {
		t.Fatal("a held Space didn't pause the clip once")
	}
	app.Surface("title:b.mp4")
	// A click on the picture plays it, and again pauses it.
	app.Press("id:clip:b.mp4")
	if paused(t, app, "b.mp4") {
		t.Fatal("a click didn't play the clip")
	}
	// Playing, the HUD fades after 2 s without the pointer moving.
	app.Advance(3 * time.Second)
	if op := app.Find("id:toolbar").Style.Opacity; op != 0 {
		t.Fatalf("HUD opacity on a playing clip = %v, want hidden", op)
	}
	app.Press("id:clip:b.mp4")
	if !paused(t, app, "b.mp4") {
		t.Fatal("a second click didn't pause the clip")
	}
	// The play button does the same.
	app.Press("id:toolbar-play")
	if paused(t, app, "b.mp4") {
		t.Fatal("the play button didn't play the clip")
	}
}

func TestArrowsStepFromAPlayingClipAndLeavingStopsIt(t *testing.T) {
	app, _, v := clipApp(t)
	app.Key("right")
	arriveAtClip(t, app, "b.mp4")
	app.Key("space")
	app.Key("right")
	app.WaitForGone("id:clip:b.mp4", time.Second)
	arriveAtClip(t, app, "c.MOV")
	if !paused(t, app, "c.MOV") {
		t.Fatal("the next clip played on arriving")
	}
	// Back to the first: it opens again, paused at its start.
	app.Key("left")
	app.WaitForGone("id:clip:c.MOV", time.Second)
	arriveAtClip(t, app, "b.mp4")
	if !paused(t, app, "b.mp4") {
		t.Fatal("a clip left playing played again on coming back")
	}
	if got := app.Find("id:toolbar-clip-elapsed").Text; got != "0:00" {
		t.Fatalf("elapsed on coming back = %q, want 0:00", got)
	}
	// Playing, Right goes on to the photo after the clips; the players go.
	app.Key("space")
	app.Key("right")
	app.Key("right")
	shown(t, app, "d.png")
	if app.Exists("id:clip:b.mp4") || app.Exists("id:clip:c.MOV") {
		t.Fatal("a player stayed after leaving its clip")
	}
	if core.Untracked(v.cx, v.clipIsPlaying) || v.clipPlaying.GetUntracked() != nil {
		t.Fatal("a clip still counts as playing on a photo")
	}
	// The grid covers the stage: the clip's player goes.
	app.Key("left")
	arriveAtClip(t, app, "c.MOV")
	app.Key("space")
	app.Key("g")
	app.WaitForGone("id:clip:c.MOV", time.Second)
	app.Key("g")
	arriveAtClip(t, app, "c.MOV")
	if !paused(t, app, "c.MOV") {
		t.Fatal("the clip played again after the grid")
	}
}

func TestHoldingRightThroughClipsMountsNoPlayerUntilItStops(t *testing.T) {
	app, _, v := clipApp(t)
	app.Key("right")
	app.Key("right")
	app.Key("right")
	// Fast steps past clips not yet open sweep by: no player mounts until
	// the keys stop.
	app.Key("left")
	if !v.scrubbing.GetUntracked() {
		t.Fatal("four quick steps didn't sweep")
	}
	if app.Exists("id:clip:b.mp4") || app.Exists("id:clip:c.MOV") {
		t.Fatal("a player mounted while sweeping")
	}
	app.Advance(scrubSettleDelay * 2)
	arriveAtClip(t, app, "c.MOV")
	if !paused(t, app, "c.MOV") {
		t.Fatal("the clip played after a sweep")
	}
}

func TestClipEndsOnItsLastFrameAndPlaysAgainFromTheStart(t *testing.T) {
	app, _, _ := clipApp(t)
	app.Key("right")
	arriveAtClip(t, app, "b.mp4")
	app.Key("space")
	app.Progress("id:clip:b.mp4", 2*time.Second, clipInfo.Duration)
	if got := app.Find("id:toolbar-clip-elapsed").Text; got != "0:02" {
		t.Fatalf("elapsed = %q, want 0:02", got)
	}
	app.Progress("id:clip:b.mp4", clipInfo.Duration, clipInfo.Duration)
	if !paused(t, app, "b.mp4") {
		t.Fatal("the clip didn't stop at its end")
	}
	if got := app.Find("id:toolbar-clip-elapsed").Text; got != "0:05" {
		t.Fatalf("elapsed at the end = %q, want 0:05", got)
	}
	// Space plays it again: unpaused at its end, the player starts over.
	app.Key("space")
	if paused(t, app, "b.mp4") {
		t.Fatal("Space didn't play the clip again")
	}
	app.Progress("id:clip:b.mp4", 100*time.Millisecond, clipInfo.Duration)
	if got := app.Find("id:toolbar-clip-elapsed").Text; got != "0:00" {
		t.Fatalf("elapsed after playing again = %q, want 0:00", got)
	}
}

func TestScrubbingMovesTheClip(t *testing.T) {
	app, _, v := clipApp(t)
	app.Key("right")
	arriveAtClip(t, app, "b.mp4")
	app.Post(func() { v.seekClip(3 * time.Second) })
	app.Settle()
	c := app.FindMounted("id:clip:b.mp4")
	if len(c.Seeks) != 1 || c.Seeks[0] != 3*time.Second {
		t.Fatalf("seeks = %v, want [3s]", c.Seeks)
	}
	if got := app.Find("id:toolbar-clip-elapsed").Text; got != "0:03" {
		t.Fatalf("elapsed after a scrub = %q, want 0:03", got)
	}
	// The player's late report of where it was doesn't move the knob back.
	app.Progress("id:clip:b.mp4", time.Second, clipInfo.Duration)
	if got := app.Find("id:toolbar-clip-elapsed").Text; got != "0:03" {
		t.Fatalf("elapsed after a late report = %q, want 0:03", got)
	}
	// Past its end or before its start it stops at the clip's ends.
	app.Post(func() { v.seekClip(time.Minute) })
	app.Settle()
	if got := app.FindMounted("id:clip:b.mp4").Seeks; got[len(got)-1] != clipInfo.Duration {
		t.Fatalf("seeks = %v, want the last at 5s", got)
	}
	// The scrubber reads the position for assistive technology.
	if !app.Enabled("id:toolbar-clip-scrubber") {
		t.Fatal("scrubber disabled on an open clip")
	}
}

func TestMuteIsKeptAcrossClips(t *testing.T) {
	app, _, _ := clipApp(t)
	app.Key("right")
	arriveAtClip(t, app, "b.mp4")
	if app.FindMounted("id:clip:b.mp4").Video.Muted {
		t.Fatal("a clip opened muted")
	}
	app.Press("id:toolbar-mute")
	if !app.FindMounted("id:clip:b.mp4").Video.Muted {
		t.Fatal("the mute button didn't mute")
	}
	if got := app.Find("id:toolbar-mute").Props.Label; got != "Unmute" {
		t.Fatalf("mute button = %q, want Unmute", got)
	}
	app.Key("right")
	arriveAtClip(t, app, "c.MOV")
	if !app.FindMounted("id:clip:c.MOV").Video.Muted {
		t.Fatal("the next clip wasn't muted")
	}
	app.Key("m")
	if app.FindMounted("id:clip:c.MOV").Video.Muted {
		t.Fatal("M didn't give the sound back")
	}
}

func TestPhotoOnlyToolsDoNotShowOrActOnAClip(t *testing.T) {
	app, _, v := clipApp(t)
	app.Hover("id:stage")
	for _, id := range []string{"toolbar-zoom-in", "toolbar-zoom", "toolbar-rotate-left"} {
		app.Find("id:" + id)
	}
	app.Key("right")
	arriveAtClip(t, app, "b.mp4")
	for _, id := range []string{"toolbar-zoom-in", "toolbar-zoom-out", "toolbar-zoom", "toolbar-rotate-left", "toolbar-rotate-right"} {
		if app.Exists("id:" + id) {
			t.Errorf("%s shows on a clip", id)
		}
	}
	app.Find("id:toolbar-play")
	app.Find("id:toolbar-mute")
	app.Find("id:toolbar-clip-scrubber")
	// The keys of the photo tools do nothing.
	app.Key("]")
	app.Key("=")
	app.Key("1")
	app.Key("j")
	app.Key("p")
	if r := app.FindMounted("id:clip:b.mp4").Style.Transform.Rotate; r != 0 || v.turns[v.currentUntracked()] != 0 {
		t.Fatalf("a clip rotated: %v", r)
	}
	if core.Untracked(v.cx, v.clippingEnabled) || !v.zoom.GetUntracked().Fitted() {
		t.Fatal("clipping warning or zoom turned on on a clip")
	}
	if app.Exists("id:stage-clipping") || v.pb.open.GetUntracked() {
		t.Fatal("a photo tool opened on a clip")
	}
	// The inspector shows Info, without the histogram and adjustments.
	app.Key("i")
	app.WaitFor("text:Info", time.Second)
	for _, text := range []string{"Histogram", "Basic Adjustment"} {
		if app.Exists("text:" + text) {
			t.Errorf("%s shows on a clip", text)
		}
	}
	// On a photo again, they are back.
	app.Key("right")
	app.Key("right")
	shown(t, app, "d.png")
	app.WaitFor("text:Histogram", time.Second)
	app.Find("id:toolbar-zoom-in")
}

func TestActionsWorkOnAPlayingClip(t *testing.T) {
	app, dir, v := clipApp(t)
	app.Key("right")
	arriveAtClip(t, app, "b.mp4")
	app.Key("space")
	// Copy puts the clip's file on the clipboard, and nothing else.
	app.Key("mod+c")
	app.WaitUntil(time.Second, func() bool { return len(app.ClipboardItems) == 1 })
	reps := app.ClipboardItems[0].Representations
	if len(reps) != 1 || reps[0].Type != "public.file-url" || string(reps[0].Data) != fileURL(filepath.Join(dir, "b.mp4")) {
		t.Fatalf("clipboard = %+v, want b.mp4's file alone", reps)
	}
	app.Key("mod+alt+c")
	if got := app.Clipboard; got != filepath.Join(dir, "b.mp4") {
		t.Fatalf("copied path = %q", got)
	}
	// Show in Finder, then the Trash: the next item shows, its player gone.
	app.Post(v.reveal)
	app.Settle()
	if want := []string{filepath.Join(dir, "b.mp4")}; !slices.Equal(app.RevealedFiles, want) {
		t.Fatalf("revealed %q, want %q", app.RevealedFiles, want)
	}
	app.Key("mod+backspace")
	app.WaitUntil(time.Second, func() bool { return len(app.TrashedFiles) == 1 })
	if want := []string{filepath.Join(dir, "b.mp4")}; !slices.Equal(app.TrashedFiles, want) {
		t.Fatalf("trashed %q, want %q", app.TrashedFiles, want)
	}
	app.WaitForGone("id:clip:b.mp4", time.Second)
	arriveAtClip(t, app, "c.MOV")
	if !paused(t, app, "c.MOV") {
		t.Fatal("the clip after a trashed one plays")
	}
}

func TestAClipThatCannotPlaySaysSoAndOpensInItsApp(t *testing.T) {
	app, dir, v := clipApp(t)
	app.Key("right")
	app.WaitFor("id:clip:b.mp4", time.Second)
	// It opens without a picture: only sound, or a codec macOS lacks.
	app.Play("id:clip:b.mp4", core.VideoInfo{Duration: clipInfo.Duration})
	app.WaitForGone("id:clip:b.mp4", time.Second)
	if got := app.Find("id:message").Text; got != "Pica can't play “b.mp4”." {
		t.Fatalf("message = %q", got)
	}
	for _, control := range []string{"id:toolbar-play", "id:toolbar-clip-scrubber", "id:toolbar-mute"} {
		if app.Enabled(control) {
			t.Errorf("%s is enabled on a clip that can't play", control)
		}
	}
	app.Key("space") // no player: Space goes on
	arriveAtClip(t, app, "c.MOV")
	// It fails to open: not a video at all.
	app.Post(func() { v.clipFailed(v.currentUntracked(), v.clipRef, errors.New("Cannot Open")) })
	app.WaitForGone("id:clip:c.MOV", time.Second)
	if got := app.Find("id:message").Text; got != "Pica can't play “c.MOV”." {
		t.Fatalf("message = %q", got)
	}
	app.Press("id:open-in-default-app")
	if n := len(app.OpenedFiles); n != 1 || app.OpenedFiles[0].Path != filepath.Join(dir, "c.MOV") {
		t.Fatalf("opened %+v, want c.MOV", app.OpenedFiles)
	}
	// Stepping goes on, and back it still says so without opening again.
	app.Key("right")
	shown(t, app, "d.png")
	app.Key("left")
	app.WaitFor("id:message", time.Second)
	if app.Exists("id:clip:c.MOV") {
		t.Fatal("a clip that can't play opened again")
	}
}

func TestClipCellsShowTheirFrameMarkAndLength(t *testing.T) {
	useTempThumbs(t)
	app, dir, _ := clipApp(t)
	// b.mp4's first frame and length, cached as a clip's thumbnail is; c.MOV
	// has no frame (it is no clip), so its cell shows the placeholder and
	// its size.
	cache := defaultThumbCache()
	if !cache.SaveClip(filepath.Join(dir, "b.mp4"), clipFrameJPEG(t), 8*time.Second) {
		t.Fatal("caching b.mp4's thumbnail")
	}
	frame, ok := cache.ReadCached(filepath.Join(dir, "b.mp4"), thumbcache.TierGrid)
	if !ok {
		t.Fatal("b.mp4's thumbnail is not cached")
	}
	movSize := fileSize(int64(len("not decoded headless")))

	check := func(where string) {
		t.Helper()
		app.WaitUntil(2*time.Second, func() bool { return gridShows(app, "b.mp4", frame) })
		app.WaitUntil(2*time.Second, func() bool {
			var got []string
			for _, b := range app.Query("id:clip-tile-badge") {
				got = append(got, b.Text)
			}
			slices.Sort(got)
			return slices.Equal(got, []string{"0:08", movSize})
		})
		if n := len(app.Query("id:clip-tile")); n != 2 {
			t.Fatalf("%s: %d cells have clip marks, want the 2 clips'", where, n)
		}
		for _, v := range app.Query("label:c.MOV") {
			if v.Kind == nsgotest.KindImage && (len(v.Image.Source.Data) > 0 || v.Image.Source.URI != "") {
				t.Fatalf("%s: c.MOV's cell shows %q, want the placeholder", where, v.Image.Source.URI)
			}
		}
		// The photos' cells show their pictures, with no clip marks.
		for _, name := range []string{"a.png", "d.png", "e.png"} {
			found := false
			for _, v := range app.Query("label:" + name) {
				found = found || (v.Kind == nsgotest.KindImage && (len(v.Image.Source.Data) > 0 || v.Image.Source.URI != ""))
			}
			if !found {
				t.Fatalf("%s: %s's cell shows no picture", where, name)
			}
		}
	}
	app.Key("t")
	app.WaitFor("id:filmstrip", time.Second)
	check("filmstrip")
	app.Key("g")
	app.WaitFor("id:grid", time.Second)
	check("grid")
	// The grid's toolbar counts the clips apart from the photos.
	if got := app.Find("id:nav-position").Text; got != "3 photos, 2 videos" {
		t.Fatalf("the grid's count reads %q, want 3 photos, 2 videos", got)
	}
}

// clipFrameJPEG is a 640 by 360 JPEG, a clip's frame.
func clipFrameJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 640, 360))
	for y := range 360 {
		for x := range 640 {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 0x40, 0xff})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestTheScrubberGrowsWithTheWindow(t *testing.T) {
	app, _, v := clipApp(t)
	app.Key("right")
	arriveAtClip(t, app, "b.mp4")
	width := func() core.Points { return app.Find("id:toolbar-clip-scrubber").Frame.Size.Width }
	for _, c := range []struct {
		window core.Points
		want   core.Points
	}{
		// About half the stage: 640 points of a 1280-point window, where a
		// 20-minute clip moves under 2 s a point.
		{1280, 640},
		{1800, 900},
		{900, 450},
		// Half the stage while the bar fits, never shorter than before.
		{640, 220},
		{620, 200},
		// A window too narrow for the bar shortens it.
		{560, 140},
	} {
		app.Resize(c.window, 700)
		app.WaitUntil(time.Second, func() bool { return v.stage.GetUntracked().W == float64(c.window) })
		if got := width(); got < c.want-1 || got > c.want+1 {
			t.Errorf("in a %v-point window the scrubber is %v points, want %v", c.window, got, c.want)
		}
		// The bar fits the window.
		if bar := app.Find("id:toolbar-pill").Frame; bar.Origin.X < 0 || bar.Origin.X+bar.Size.Width > c.window {
			t.Errorf("in a %v-point window the bar spans %v to %v", c.window, bar.Origin.X, bar.Origin.X+bar.Size.Width)
		}
	}
}

func TestTheScrubberSitsOnTheBarsCenterLine(t *testing.T) {
	app, _, _ := clipApp(t)
	app.Key("right")
	arriveAtClip(t, app, "b.mp4")
	// A view's frame is in its parent's. The slider's knob is placed with
	// its top at the track's middle and drawn moved up half its height, so
	// its frame's top is where it shows its middle.
	top := func(id string) core.Points {
		var y core.Points
		for n := app.Find("id:" + id); n != nil; n = n.Parent {
			y += n.Frame.Origin.Y
		}
		return y
	}
	middle := func(id string) core.Points { return top(id) + app.Find("id:"+id).Frame.Size.Height/2 }
	play := middle("toolbar-play")
	shown := map[string]core.Points{
		"the knob":          top("toolbar-clip-scrubber-thumb"),
		"the time played":   middle("toolbar-clip-elapsed"),
		"the clip's length": middle("toolbar-clip-length"),
	}
	for what, got := range shown {
		if got < play-0.5 || got > play+0.5 {
			t.Errorf("%s's middle is at %v, Play's at %v", what, got, play)
		}
	}
}

func TestOpenPicksClipsToo(t *testing.T) {
	if !folder.ListsClips() {
		t.Skip("folders list clips on macOS")
	}
	dir := t.TempDir()
	clip := filepath.Join(dir, "C0001.MP4")
	if err := os.WriteFile(clip, []byte("not decoded headless"), 0o644); err != nil {
		t.Fatal(err)
	}
	app := nsgotest.Start(t, Root, nsgotest.Size(900, 600))
	app.PickFiles = func(nsgotest.FilePick) []core.File { return []core.File{{Path: clip}} }
	app.Press("id:empty-open")
	if len(app.FilePicks) != 1 {
		t.Fatalf("%d file picks, want 1", len(app.FilePicks))
	}
	pick := app.FilePicks[0]
	for _, ext := range []string{".jpg", ".heic", ".mp4", ".mov", ".m4v", ".mts", ".m2ts", ".avi", ".mxf", ".crm"} {
		if !slices.Contains(pick.Types, ext) {
			t.Errorf("the picker offers %v, without %s", pick.Types, ext)
		}
	}
	if pick.Title != "Choose a photo or video" {
		t.Errorf("the picker's title is %q", pick.Title)
	}
	// The clip picked opens on the stage.
	app.WaitFor("id:clip:C0001.MP4", 2*time.Second)
}

func TestClipControlsInTheTopBar(t *testing.T) {
	app, _, _ := clipApp(t)
	// Without desktop windows, Settings is a dialog in the window.
	app.Key("mod+,")
	app.Press("id:settings-toolbar-topbar")
	app.Key("escape")
	app.WaitForGone("id:settings-toolbar-topbar", time.Second)
	app.Key("right")
	arriveAtClip(t, app, "b.mp4")
	app.Hover("id:stage")
	app.WaitFor("id:toolbar-clip-track", time.Second)
	if !inTopBar(app) {
		t.Fatal("a clip's controls should sit in the top bar with the toolbar")
	}
	pill := app.Find("id:toolbar-controls").WindowFrame()
	nav := app.Find("id:nav-pill").WindowFrame()
	if w := app.Find("id:toolbar-clip-track").Frame.Size.Width; w < 80 || w > clipScrubberMin {
		t.Fatalf("scrubber in the top bar is %v wide, want 80 to %v", w, clipScrubberMin)
	}
	if pill.Origin.X <= nav.Origin.X+nav.Size.Width {
		t.Fatalf("the clip's toolbar %v runs into the navigation pill %v", pill, nav)
	}
	if toggle := app.Find("id:right-sidebar-toggle").WindowFrame(); pill.Origin.X+pill.Size.Width > toggle.Origin.X {
		t.Fatalf("the clip's toolbar %v runs into the Inspector toggle %v", pill, toggle)
	}
}
