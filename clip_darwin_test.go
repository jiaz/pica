//go:build darwin

package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/fakecard"
)

// clipFirstFrameTarget is how soon a clip's first frame shows after
// arriving at it (docs/requirements.md).
const clipFirstFrameTarget = 500 * time.Millisecond

// clipSamples copies the folder ./scripts/gen-clips.sh writes, named by
// PICA_CLIPS, to a folder of the test's own: the clips then play from the
// Mac's own disk, as a folder of imported clips does. It skips without one.
func clipSamples(t *testing.T) string {
	t.Helper()
	src := os.Getenv("PICA_CLIPS")
	if src == "" {
		t.Skip("set PICA_CLIPS to a folder ./scripts/gen-clips.sh wrote")
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, e.Name()), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "IMG_0004.MOV")); err != nil {
		t.Fatalf("%s is not a folder ./scripts/gen-clips.sh wrote: %v", src, err)
	}
	return dir
}

// clipLoads hears when each clip's player opens, by file name.
type clipLoads struct {
	mu sync.Mutex
	at map[string][]time.Time
}

func hearClipLoads(t *testing.T) *clipLoads {
	l := &clipLoads{at: map[string][]time.Time{}}
	onClipLoad = func(p string) {
		now := time.Now()
		l.mu.Lock()
		defer l.mu.Unlock()
		l.at[filepath.Base(p)] = append(l.at[filepath.Base(p)], now)
	}
	t.Cleanup(func() { onClipLoad = nil })
	return l
}

// wait waits for clip name's player to open after since and returns when it
// did.
func (l *clipLoads) wait(t *testing.T, name string, since time.Time, timeout time.Duration) time.Time {
	t.Helper()
	var at time.Time
	if !waitCond(t, timeout, name+" opening", func() bool {
		l.mu.Lock()
		defer l.mu.Unlock()
		for _, a := range l.at[name] {
			if a.After(since) {
				at = a
				return true
			}
		}
		return false
	}) {
		t.Fatalf("%s did not open within %v", name, timeout)
	}
	return at
}

// picture is a coarse look at the middle of the window, clear of the title
// bar and the HUD: a grid of its colours.
type picture []float64

func lookAt(app *nsgotest.App) picture {
	img := app.Capture()
	b := img.Bounds()
	const cols, rows = 32, 16
	p := make(picture, 0, cols*rows*3)
	for gy := range rows {
		for gx := range cols {
			x := b.Min.X + int(float64(b.Dx())*(0.2+0.6*(float64(gx)+0.5)/cols))
			y := b.Min.Y + int(float64(b.Dy())*(0.25+0.4*(float64(gy)+0.5)/rows))
			r, g, bl, _ := img.At(x, y).RGBA()
			p = append(p, float64(r>>8), float64(g>>8), float64(bl>>8))
		}
	}
	return p
}

// diff is the mean difference of two looks, 0 to 255.
func (p picture) diff(q picture) float64 {
	var sum float64
	for i := range p {
		sum += math.Abs(p[i] - q[i])
	}
	return sum / float64(len(p))
}

// clipRecorder, with PICA_CLIP_RECORD naming a folder, has
// scripts/record-window.swift record the window with its sound
// (./scripts/clip-evidence.sh starts it), and paces the test for watching.
type clipRecorder struct {
	dir string
}

func startClipRecorder(t *testing.T, v *viewer) *clipRecorder {
	t.Helper()
	dir := os.Getenv("PICA_CLIP_RECORD")
	if dir == "" {
		return nil
	}
	id := onEngine(v, func() uintptr {
		h, _ := desktop.NativeWindow(v.cx)
		return h.Handle
	})
	f := onEngine(v, func() desktop.WindowFrame { return desktop.Frame(v.cx) })
	if id == 0 || f.Width == 0 {
		t.Fatal("the window has no CGWindowID or frame to record")
	}
	hs, _ := json.Marshal(map[string]any{
		"window_id": id,
		"region":    map[string]float64{"x": float64(f.X), "y": float64(f.Y), "width": float64(f.Width), "height": float64(f.Height)},
		"fps":       60,
		"audio":     true,
	})
	if err := os.WriteFile(filepath.Join(dir, "window.json"), hs, 0o644); err != nil {
		t.Fatal(err)
	}
	if !waitCond(t, 60*time.Second, "the recorder", func() bool {
		_, err := os.Stat(filepath.Join(dir, "recording"))
		return err == nil
	}) {
		t.Fatal("the recorder did not start")
	}
	t.Cleanup(func() { _ = os.WriteFile(filepath.Join(dir, "done"), nil, 0o644) })
	time.Sleep(time.Second)
	return &clipRecorder{dir: dir}
}

// hold waits d while recording, for the video to show a step.
func (r *clipRecorder) hold(d time.Duration) {
	if r != nil {
		time.Sleep(d)
	}
}

// clipReport logs a measurement, and appends it to the file
// PICA_CLIP_PERF_OUT names, as a target run shows a passing test's logs
// nowhere.
func clipReport(t *testing.T, format string, args ...any) {
	t.Helper()
	t.Logf(format, args...)
	if out := os.Getenv("PICA_CLIP_PERF_OUT"); out != "" {
		f, err := os.OpenFile(out, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		fmt.Fprintf(f, "%s: "+format+"\n", append([]any{t.Name()}, args...)...)
	}
}

// TestClipPlaybackOnMac plays the clips of ./scripts/gen-clips.sh in a real
// window (PICA_CLIPS names them), on the system's clock: the H.264 1080p MP4
// opens on its first frame and plays; arriving at the 4K HEVC MOV is timed ten times, from the
// key to its player opening and to its first frame in a capture of the
// window; the MOV plays, pauses on a click, mutes, scrubs, ends on its last
// frame and plays again from the start; leaving it stops it; and the files
// macOS can't play (not a video, a codec it has no decoder for, sound with
// no picture, an Xvid AVI) say so; an M4V and an AVCHD MTS play. With PICA_CLIP_RECORD it is paced for
// ./scripts/clip-evidence.sh to record with sound.
func TestClipPlaybackOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("plays clips with AVFoundation: -target macos")
	}
	dir := clipSamples(t)
	loads := hearClipLoads(t)
	var v *viewer
	onViewerCreated = func(nv *viewer) { v = nv }
	launchPath = filepath.Join(dir, "IMG_0001.jpg")
	t.Cleanup(func() { onViewerCreated, launchPath = nil, "" })
	// On the system's clock, as users run it: the HUD fades as it plays,
	// and steps don't wait for a playing clip to stop committing.
	app := nsgotest.Start(t, Root, nsgotest.Size(1280, 800), nsgotest.Measure())
	shown(t, app, "IMG_0001.jpg")
	app.WaitUntil(5*time.Second, func() bool {
		return onEngine(v, func() int {
			if f := v.folder.GetUntracked(); f != nil {
				return f.Len()
			}
			return 0
		}) == 12
	})
	rec := startClipRecorder(t, v)
	rec.hold(time.Second)
	state := func() clipTime { return onEngine(v, v.clipTime.GetUntracked) }
	playing := func() bool { return onEngine(v, func() bool { return core.Untracked(v.cx, v.clipIsPlaying) }) }
	opaque := func(name string) func() bool {
		return func() bool {
			q := app.Query("id:clip:" + name)
			return len(q) == 1 && q[0].Style.Opacity == 1
		}
	}

	// The H.264 1080p MP4 opens on its first frame, paused, and plays.
	photo := lookAt(app)
	t0 := time.Now()
	app.Key("right")
	opened := loads.wait(t, "IMG_0002.mp4", t0, 5*time.Second)
	clipReport(t, "H.264 1080p MP4: its player opened %v after the key", opened.Sub(t0).Round(time.Millisecond))
	app.WaitUntil(2*time.Second, opaque("IMG_0002.mp4"))
	time.Sleep(300 * time.Millisecond)
	if d := lookAt(app).diff(photo); d < 20 {
		t.Errorf("the MP4's picture does not show: %.1f from the photo before it", d)
	}
	if !paused(t, app, "IMG_0002.mp4") || state().pos != 0 {
		t.Fatalf("the MP4 opened playing, at %v", state().pos)
	}
	rec.hold(time.Second)
	app.Key("space")
	until(t, 6*time.Second, "the MP4 playing", func() bool { return playing() && state().pos > time.Second })
	rec.hold(2 * time.Second)

	// Arriving at the 4K HEVC MOV, ten times, from the photo before it.
	app.Key("right")
	shown(t, app, "IMG_0003.jpg")
	app.WaitForGone("id:clip:IMG_0002.mp4", 2*time.Second)
	time.Sleep(300 * time.Millisecond)
	photo = lookAt(app)
	t0 = time.Now()
	app.Key("right")
	cold := loads.wait(t, "IMG_0004.MOV", t0, 5*time.Second).Sub(t0)
	app.WaitUntil(2*time.Second, opaque("IMG_0004.MOV"))
	time.Sleep(time.Second)
	first := lookAt(app)
	if d := first.diff(photo); d < 20 {
		t.Fatalf("the MOV's first frame does not show: %.1f from the photo before it", d)
	}
	clipReport(t, "4K HEVC MOV, first arrival: its player opened %v after the key", cold.Round(time.Millisecond))
	// Each arrival opens a player of its own: leaving the clip unmounts it.
	// The player opening is when its first frame can show; on screen it
	// shows a frame or so later (./scripts/clip-first-frames.py times that
	// from a recording: a capture of the window lags behind the player's
	// layer).
	var opens []time.Duration
	for range 10 {
		app.Key("left")
		shown(t, app, "IMG_0003.jpg")
		app.WaitForGone("id:clip:IMG_0004.MOV", 2*time.Second)
		time.Sleep(300 * time.Millisecond)
		t0 := time.Now()
		app.Key("right")
		opens = append(opens, loads.wait(t, "IMG_0004.MOV", t0, 5*time.Second).Sub(t0).Round(time.Millisecond))
		app.WaitUntil(2*time.Second, opaque("IMG_0004.MOV"))
	}
	clipReport(t, "4K HEVC MOV, 10 arrivals: player opened after %v (median %v, max %v)", opens, median(opens), slices.Max(opens))
	time.Sleep(300 * time.Millisecond)
	if d := lookAt(app).diff(first); d > 2 {
		t.Errorf("the MOV's first frame does not show on the last arrival: %.1f from the first", d)
	}
	if m := slices.Max(opens); m > 2*clipFirstFrameTarget {
		t.Errorf("the MOV's player opened %v after arriving, target %v", m, clipFirstFrameTarget)
	}
	app.WaitUntil(2*time.Second, opaque("IMG_0004.MOV"))
	if !paused(t, app, "IMG_0004.MOV") {
		t.Fatal("the MOV opened playing")
	}
	rec.hold(1500 * time.Millisecond)

	const mov = "id:clip:IMG_0004.MOV"

	// M mutes clips and gives them their sound back.
	app.Key("m")
	if !app.FindMounted(mov).Video.Muted {
		t.Error("M did not mute the clip")
	}
	app.Key("m")
	if app.FindMounted(mov).Video.Muted {
		t.Error("M again did not give the clip its sound back")
	}

	// A click on the picture plays it, with its sound. While it plays the
	// test reads the viewer, not the window: the window settles only
	// between the clip's reports of where it is.
	app.Press(mov)
	until(t, 6*time.Second, "the MOV playing", func() bool { return playing() && state().pos > time.Second })
	if rec != nil {
		rec.hold(2 * time.Second)
		app.Key("m")
		rec.hold(2 * time.Second)
		app.Key("m")
		rec.hold(time.Second)
	}

	// Space pauses it where it is, on a later frame than its first.
	app.Key("space")
	until(t, 2*time.Second, "the MOV pausing", func() bool { return !playing() })
	if s := state(); s.pos >= s.duration {
		t.Fatalf("the MOV played to its end, %v, before Space paused it", s.duration)
	}
	at := state().pos
	time.Sleep(600 * time.Millisecond)
	if d := state().pos - at; d > 150*time.Millisecond {
		t.Errorf("paused, the clip went on %v", d)
	}
	if !paused(t, app, "IMG_0004.MOV") {
		t.Error("Space did not pause the clip")
	}
	if d := lookAt(app).diff(first); d < 1 {
		t.Errorf("the picture did not move while it played: %.2f from the first frame", d)
	}
	rec.hold(time.Second)

	// A click on the scrubber's middle moves it there, still paused.
	before := lookAt(app)
	scrub := app.Find("id:toolbar-clip-scrubber").Frame.Size
	app.DragAt("id:toolbar-clip-scrubber", core.Point{X: scrub.Width / 2, Y: scrub.Height / 2})
	until(t, 2*time.Second, "the scrubber moving the MOV", func() bool {
		p := state().pos
		return p > 4*time.Second && p < 6*time.Second
	})
	time.Sleep(500 * time.Millisecond)
	if d := lookAt(app).diff(before); d < 1 {
		t.Errorf("the picture did not move with the scrubber: %.2f", d)
	}
	if playing() {
		t.Error("scrubbing a paused clip played it")
	}
	rec.hold(1500 * time.Millisecond)

	// Played from near its end, it stops on its last frame.
	app.DragAt("id:toolbar-clip-scrubber", core.Point{X: scrub.Width * 0.85, Y: scrub.Height / 2})
	until(t, 2*time.Second, "the scrubber moving the MOV near its end", func() bool { return state().pos > 7*time.Second })
	app.Key("space")
	until(t, 5*time.Second, "the MOV ending", func() bool {
		s := state()
		return s.duration > 0 && s.pos == s.duration && !playing()
	})
	// The picture stays: nsgotest's copy of the player's props misses the
	// pause sent from the end's report, which the replay below shows the
	// player had.
	time.Sleep(300 * time.Millisecond)
	last := lookAt(app)
	time.Sleep(600 * time.Millisecond)
	if d := lookAt(app).diff(last); d > 1 {
		t.Errorf("the last frame did not stay: %.2f", d)
	}
	if d := last.diff(first); d < 1 {
		t.Errorf("the clip ended on its first frame: %.2f", d)
	}
	clipReport(t, "4K HEVC MOV ended at %v of %v", state().pos, state().duration)
	rec.hold(2 * time.Second)

	// Played again, it starts over.
	again := time.Now()
	app.Key("space")
	until(t, 3*time.Second, "the MOV playing again", func() bool { return playing() && state().pos > 0 })
	if p, since := state().pos, time.Since(again); p > since+500*time.Millisecond {
		t.Errorf("played again, the clip is at %v %v later: it did not start over", p, since)
	}
	rec.hold(2 * time.Second)

	// Leaving it stops it: its player goes.
	app.Key("right")
	shown(t, app, "IMG_0005.jpg")
	app.WaitForGone("id:clip:IMG_0004.MOV", 2*time.Second)
	if onEngine(v, v.clipPlaying.GetUntracked) != nil {
		t.Error("a clip still plays after leaving it")
	}
	rec.hold(1500 * time.Millisecond)

	// The files macOS can't play say so, and offer their default app.
	for _, name := range []string{"IMG_0006.mp4", "IMG_0007.mov", "IMG_0008.mp4"} {
		t0 := time.Now()
		app.Key("right")
		app.WaitUntil(5*time.Second, func() bool {
			return app.Exists("id:open-in-default-app") && strings.Contains(app.Find("id:message").Text, name)
		})
		clipReport(t, "%s: says Pica can't play it %v after the key", name, time.Since(t0).Round(time.Millisecond))
		if app.Exists("id:toolbar-play") && app.Enabled("id:toolbar-play") {
			t.Errorf("%s: Play is offered on a clip that can't play", name)
		}
		rec.hold(2500 * time.Millisecond)
	}
	app.Key("right")
	shown(t, app, "IMG_0009.jpg")
	rec.hold(time.Second)

	// An M4V plays as MP4 and MOV do.
	photo = lookAt(app)
	t0 = time.Now()
	app.Key("right")
	opened = loads.wait(t, "IMG_0010.m4v", t0, 5*time.Second)
	clipReport(t, "H.264 720p M4V: its player opened %v after the key", opened.Sub(t0).Round(time.Millisecond))
	app.WaitUntil(2*time.Second, opaque("IMG_0010.m4v"))
	time.Sleep(300 * time.Millisecond)
	first = lookAt(app)
	if d := first.diff(photo); d < 20 {
		t.Errorf("the M4V's picture does not show: %.1f from the photo before it", d)
	}
	rec.hold(time.Second)
	app.Key("space")
	until(t, 6*time.Second, "the M4V playing", func() bool { return playing() && state().pos > time.Second })
	app.Key("space")
	until(t, 2*time.Second, "the M4V pausing", func() bool { return !playing() })
	if d := lookAt(app).diff(first); d < 1 {
		t.Errorf("the M4V's picture did not move while it played: %.2f", d)
	}
	rec.hold(time.Second)

	// AVCHD's MPEG-TS opens too.
	t0 = time.Now()
	app.Key("right")
	opened = loads.wait(t, "IMG_0011.MTS", t0, 5*time.Second)
	clipReport(t, "H.264 1080p MTS: its player opened %v after the key", opened.Sub(t0).Round(time.Millisecond))
	app.WaitUntil(2*time.Second, opaque("IMG_0011.MTS"))
	rec.hold(1500 * time.Millisecond)

	// An Xvid AVI, which macOS has no decoder for, says so.
	t0 = time.Now()
	app.Key("right")
	app.WaitUntil(5*time.Second, func() bool {
		return app.Exists("id:open-in-default-app") && strings.Contains(app.Find("id:message").Text, "IMG_0012.avi")
	})
	clipReport(t, "IMG_0012.avi: says Pica can't play it %v after the key", time.Since(t0).Round(time.Millisecond))
	rec.hold(2500 * time.Millisecond)
}

// TestClipOnCardOnMac plays the clip of a fake card
// (./scripts/fake-card.sh -v), steps to the card's photos from its row in
// Devices and ejects it: the player lets the file go. It skips where disk
// images can't be built or attached, or without ffmpeg for a playable clip.
func TestClipOnCardOnMac(t *testing.T) {
	clipOnCard(t, false)
}

// TestEjectingACardWhileItsClipPlaysOnMac ejects a fake card from its row
// while its clip plays on the stage: the stage leaves the card, which then
// ejects.
func TestEjectingACardWhileItsClipPlaysOnMac(t *testing.T) {
	clipOnCard(t, true)
}

func clipOnCard(t *testing.T, ejectWhilePlaying bool) {
	if nsgotest.Target() != "macos" {
		t.Skip("mounts a disk image in a real window: -target macos")
	}
	img := filepath.Join(t.TempDir(), "card.dmg")
	fakecard.Create(t, img, "-c", "3", "-v")
	mnt := fakecard.Attach(t, img)
	name := filepath.Base(mnt)
	loads := hearClipLoads(t)
	var v *viewer
	onViewerCreated = func(nv *viewer) { v = nv }
	launchPath = filepath.Join(mnt, "PRIVATE", "M4ROOT", "CLIP", "C0001.MP4")
	t.Cleanup(func() { onViewerCreated, launchPath = nil, "" })
	start := time.Now()
	app := nsgotest.Start(t, Root, nsgotest.Size(1200, 800), nsgotest.Measure(),
		nsgotest.Storage(map[string]string{"sidebar.shown": persistedJSON(t, true)}))
	app.WaitUntil(10*time.Second, func() bool {
		return app.Exists("id:open-in-default-app") || app.Exists("id:clip:C0001.MP4") && app.Find("id:clip:C0001.MP4").Style.Opacity == 1
	})
	if app.Exists("id:open-in-default-app") {
		t.Skip("the card's clip is not a video: fake-card.sh makes one with ffmpeg")
	}
	loads.wait(t, "C0001.MP4", start, time.Second)
	app.Key("space")
	until(t, 6*time.Second, "the card's clip playing", func() bool {
		return onEngine(v, func() bool { return v.clipTime.GetUntracked().pos > time.Second })
	})
	row := "id:sidebar-device:" + name
	app.WaitFor(row, 10*time.Second)
	if !ejectWhilePlaying {
		app.Press(row)
		shown(t, app, "DSC00001.JPG")
		app.WaitForGone("id:clip:C0001.MP4", 2*time.Second)
	}
	app.Press("id:sidebar-eject:" + name)
	app.WaitForGone(row, 10*time.Second)
	app.WaitUntil(10*time.Second, func() bool {
		_, err := os.Stat(mnt)
		return os.IsNotExist(err)
	})
	app.WaitForGone("id:clip:C0001.MP4", 2*time.Second)
}

// until waits for cond, reading the viewer rather than the window, and
// fails the test when it doesn't hold within timeout.
func until(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	if !waitCond(t, timeout, what, cond) {
		t.Fatalf("%s: not within %v", what, timeout)
	}
}

func median(ds []time.Duration) time.Duration {
	s := slices.Clone(ds)
	slices.Sort(s)
	return s[len(s)/2]
}
