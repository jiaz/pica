package main

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// panelApp shows a.png of two photos in a 1000×640 window whose animations
// move only as the test advances the clock.
func panelApp(t *testing.T) *nsgotest.App {
	t.Helper()
	app := nsgotest.Start(t, Root, nsgotest.Size(1000, 640), nsgotest.Idiom(core.IdiomDesktop), nsgotest.ManualFrames())
	dir := photos(t, app, image.Pt(600, 400), image.Pt(600, 400))
	app.DropFiles("id:stage", fileURL(filepath.Join(dir, "a.png")))
	shown(t, app, "a.png")
	return app
}

// mountedView returns the one view selector matches, shown or not.
func mountedView(t *testing.T, app *nsgotest.App, selector string) *nsgotest.View {
	t.Helper()
	vs := app.QueryMounted(selector)
	if len(vs) != 1 {
		t.Fatalf("%d views match %q", len(vs), selector)
	}
	return vs[0]
}

// extent is how far a panel's frame reaches into the window from its edge.
func extent(edge panelEdge, f core.Bounds) core.Points {
	if edge == panelBottom {
		return f.Size.Height
	}
	return f.Size.Width
}

func TestPanelsSlideWhenToggled(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("advances the test clock")
	}
	for _, tc := range []struct {
		name, key, slot, content string
		edge                     panelEdge
		size                     core.Points
	}{
		{"sidebar", "b", "sidebar-slot", "sidebar", panelLeft, sidebarWidth},
		{"inspector", "i", "right-sidebar-slot", "right-sidebar", panelRight, rightSidebarWidth},
		{"filmstrip", "t", "filmstrip-slot", "filmstrip", panelBottom, stripHeight},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := panelApp(t)
			slot := func() *nsgotest.View { return mountedView(t, app, "id:"+tc.slot) }
			photo := func() *nsgotest.View { return app.Find("id:photo:a.png") }
			// between says the panel and the photo are on their way, neither
			// where they started nor where they end.
			between := func(when string, photoFrom core.Bounds) {
				t.Helper()
				s, p := slot(), photo()
				if e := extent(tc.edge, s.ShownFrame); e <= 0 || e >= tc.size {
					t.Fatalf("%s: panel shows %v of %v", when, e, tc.size)
				}
				if p.ShownFrame == photoFrom || p.ShownFrame == p.Frame {
					t.Fatalf("%s: photo shows %+v, from %+v to %+v", when, p.ShownFrame, photoFrom, p.Frame)
				}
			}

			// Opening: the panel's slot starts with no size, the photo where
			// it was, and both move together. Opening again shows the
			// content the panel kept, as it was, and slides at once.
			before := photo().Frame
			open := func(when string, kept bool) {
				t.Helper()
				app.Key(tc.key)
				app.Settle()
				if !kept {
					if s := slot(); extent(tc.edge, s.Frame) != 0 || !app.Exists("id:stage") {
						t.Fatalf("%s: panel takes %v before its first frame", when, extent(tc.edge, s.Frame))
					}
					app.Advance(time.Second / 60)
				}
				if s := slot(); extent(tc.edge, s.Frame) != tc.size || extent(tc.edge, s.ShownFrame) != 0 {
					t.Fatalf("%s: panel heads for %v from %v, want %v from 0", when, extent(tc.edge, s.Frame), extent(tc.edge, s.ShownFrame), tc.size)
				}
				if p := photo(); p.ShownFrame != before || p.Frame == before {
					t.Fatalf("%s: photo shows %+v heading for %+v, want from %+v", when, p.ShownFrame, p.Frame, before)
				}
				app.Advance(panelSlideDuration / 2)
				between(when, before)
				app.Advance(panelSlideDuration)
				if s, p := slot(), photo(); s.ShownFrame != s.Frame || p.ShownFrame != p.Frame {
					t.Fatalf("%s: panel shows %+v of %+v, photo %+v of %+v", when, s.ShownFrame, s.Frame, p.ShownFrame, p.Frame)
				}
				if !app.Exists("id:" + tc.content) {
					t.Fatalf("%s: no %s", when, tc.content)
				}
			}
			open("opening", false)

			// Closing: the panel slides out, and its content stays built,
			// hidden, once it has.
			opened := photo().Frame
			app.Key(tc.key)
			app.Settle()
			if s := slot(); extent(tc.edge, s.Frame) != 0 || extent(tc.edge, s.ShownFrame) != tc.size {
				t.Fatalf("closing: panel heads for %v from %v, want 0 from %v", extent(tc.edge, s.Frame), extent(tc.edge, s.ShownFrame), tc.size)
			}
			app.Advance(panelSlideDuration / 2)
			between("closing", opened)
			app.Advance(panelSlideDuration)
			if s := slot(); extent(tc.edge, s.ShownFrame) != 0 {
				t.Fatalf("closed: panel shows %v", extent(tc.edge, s.ShownFrame))
			}
			if app.Exists("id:"+tc.content) || len(app.QueryMounted("id:"+tc.content)) != 1 {
				t.Fatalf("closed: %s shown %v, built %d times, want hidden and built once", tc.content, app.Exists("id:"+tc.content), len(app.QueryMounted("id:"+tc.content)))
			}
			if p := photo(); p.ShownFrame != before || p.Frame != before {
				t.Fatalf("closed: photo shows %+v of %+v, want %+v", p.ShownFrame, p.Frame, before)
			}

			open("opening again", true)
		})
	}
}

// The sidebar's one toggle slides with the sidebar between the window
// controls and the sidebar's top-right corner, at one height: never a
// second toggle fading in or out.
func TestSidebarToggleSlidesWithTheSidebar(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("advances the test clock")
	}
	app := panelApp(t)
	toggle := func() *nsgotest.View { return mountedView(t, app, "id:sidebar-toggle-bar") }
	closed := toggle().Frame
	slide := func(when string, from, to core.Bounds) {
		t.Helper()
		app.Settle()
		if when == "opening" {
			app.Advance(time.Second / 60) // the slot opens at the next frame
		}
		if tg := toggle(); tg.Frame != to || tg.ShownFrame != from {
			t.Fatalf("%s: toggle shows %+v heading for %+v, want from %+v to %+v", when, tg.ShownFrame, tg.Frame, from, to)
		}
		app.Advance(panelSlideDuration / 2)
		tg := toggle()
		lo, hi := min(from.Origin.X, to.Origin.X), max(from.Origin.X, to.Origin.X)
		if x := tg.ShownFrame.Origin.X; x <= lo || x >= hi || tg.ShownFrame.Origin.Y != from.Origin.Y {
			t.Fatalf("%s: toggle shows %+v midway, want between x %v and %v at y %v", when, tg.ShownFrame, lo, hi, from.Origin.Y)
		}
		app.Advance(panelSlideDuration)
		if tg := toggle(); tg.ShownFrame != to {
			t.Fatalf("%s: toggle shows %+v, want %+v", when, tg.ShownFrame, to)
		}
	}
	app.Key("b")
	slide("opening", closed, core.Bounds{Origin: core.Point{X: openSidebarToggleLeft, Y: closed.Origin.Y}, Size: closed.Size})
	opened := toggle().Frame
	app.Key("b")
	slide("closing", opened, closed)
}

func TestPanelSlidesBackWhenToggledMidway(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("advances the test clock")
	}
	app := panelApp(t)
	app.Key("b")
	app.Advance(panelSlideDuration / 2)
	mid := mountedView(t, app, "id:sidebar-slot").ShownFrame
	// Closed halfway in: it turns back from where it shows, and goes.
	app.Key("b")
	app.Settle()
	if s := mountedView(t, app, "id:sidebar-slot"); s.ShownFrame != mid || s.Frame.Size.Width != 0 {
		t.Fatalf("turning back: shows %+v heading for %+v, want from %+v", s.ShownFrame, s.Frame, mid)
	}
	// Opened again before it has gone: it stays, sliding in once more.
	app.Advance(panelSlideDuration / 5)
	app.Key("b")
	app.Advance(2 * panelSlideDuration)
	if s := mountedView(t, app, "id:sidebar-slot"); s.ShownFrame.Size.Width != sidebarWidth || s.Frame.Size.Width != sidebarWidth {
		t.Fatalf("reopened: shows %+v heading for %+v, want %v wide", s.ShownFrame, s.Frame, sidebarWidth)
	}
	app.WaitFor("id:sidebar", time.Second)
}

func TestFilmstripGoesAtOnceForTheGrid(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("advances the test clock")
	}
	app := panelApp(t)
	app.Key("t")
	app.Advance(2 * panelSlideDuration)
	// The grid takes the stage and the strip with it, without sliding.
	app.Key("g")
	app.Settle()
	if s := mountedView(t, app, "id:filmstrip-slot"); s.ShownFrame.Size.Height != 0 || app.Exists("id:filmstrip") {
		t.Fatalf("under the grid, the filmstrip shows %+v", s.ShownFrame)
	}
	// Back on the photo, it is there at once.
	app.Key("g")
	app.Settle()
	if s := mountedView(t, app, "id:filmstrip-slot"); s.ShownFrame.Size.Height != stripHeight {
		t.Fatalf("back from the grid, the filmstrip shows %+v", s.ShownFrame)
	}
}

// A closed filmstrip stays built for the folder it showed, whose cells'
// thumbnails it has, and goes once another folder opens rather than build
// cells and load thumbnails for a folder no one sees in it.
func TestClosedFilmstripStaysBuiltForItsFolder(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("advances the test clock")
	}
	app := panelApp(t)
	app.Key("t")
	app.Advance(2 * panelSlideDuration)
	app.Key("t")
	app.Advance(2 * panelSlideDuration)
	if app.Exists("id:filmstrip") || len(app.QueryMounted("id:filmstrip")) != 1 {
		t.Fatal("closed: the filmstrip is not kept, hidden")
	}
	// Stepping on, it stays as it is.
	app.Key("Right")
	shown(t, app, "b.png")
	if len(app.QueryMounted("id:filmstrip")) != 1 {
		t.Fatal("stepping: the closed filmstrip went")
	}

	other := photos(t, app, image.Pt(600, 400), image.Pt(600, 400), image.Pt(600, 400))
	app.DropFiles("id:stage", fileURL(filepath.Join(other, "c.png")))
	shown(t, app, "c.png")
	if n := len(app.QueryMounted("id:filmstrip")); n != 0 {
		t.Fatalf("another folder: the closed filmstrip is built %d times", n)
	}

	// Opened there, at the photo it closed on in the folder before, it is
	// built anew and slides in from no size.
	app.Key("Left")
	shown(t, app, "b.png")
	app.Key("Left")
	shown(t, app, "a.png")
	app.Key("t")
	app.Settle()
	if s := mountedView(t, app, "id:filmstrip-slot"); s.Frame.Size.Height != 0 || len(app.QueryMounted("id:filmstrip")) != 1 {
		t.Fatalf("reopening: the filmstrip takes %v before its first frame", s.Frame.Size.Height)
	}
	app.Advance(2 * panelSlideDuration)
	if s := mountedView(t, app, "id:filmstrip-slot"); s.ShownFrame.Size.Height != stripHeight || !app.Exists("id:filmstrip") {
		t.Fatalf("reopened: the filmstrip shows %+v", s.ShownFrame)
	}
}

// A closed Inspector keeps showing, hidden, the photo it showed, rather than
// follow each step unseen, and catches up as it opens: in its slot of no
// size first, then sliding in, as when it mounts.
func TestClosedInspectorCatchesUpAsItOpens(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("advances the test clock")
	}
	app := panelApp(t)
	name := func() string { t.Helper(); return mountedView(t, app, "id:info-name").Text }
	app.Key("i")
	app.Advance(2 * panelSlideDuration)
	if got := name(); got != "a.png" {
		t.Fatalf("open: the Inspector shows %q", got)
	}
	app.Key("i")
	app.Advance(2 * panelSlideDuration)
	app.Key("Right")
	shown(t, app, "b.png")
	if got := name(); got != "a.png" {
		t.Fatalf("closed: the Inspector follows the step to %q", got)
	}

	app.Key("i")
	app.Settle()
	if s := mountedView(t, app, "id:right-sidebar-slot"); s.Frame.Size.Width != 0 || name() != "b.png" {
		t.Fatalf("opening: the Inspector takes %v showing %q, want 0 showing b.png", s.Frame.Size.Width, name())
	}
	app.Advance(time.Second / 60)
	if s := mountedView(t, app, "id:right-sidebar-slot"); s.Frame.Size.Width != rightSidebarWidth || s.ShownFrame.Size.Width != 0 {
		t.Fatalf("opening: the Inspector heads for %v from %v", s.Frame.Size.Width, s.ShownFrame.Size.Width)
	}
	app.Advance(2 * panelSlideDuration)
	if !app.Exists("id:info-name") || name() != "b.png" {
		t.Fatalf("opened: the Inspector shows %q", name())
	}
}

// slidePanels runs a panel's slide to its end in a target run, where the
// app's clock moves only as the test moves it: the frame that opens a
// panel's slot and the timer that unmounts a closed one wait for it.
// Headless, a step already takes them.
func slidePanels(app *nsgotest.App) {
	if nsgotest.Target() != "" {
		app.Advance(panelSlideDuration + 50*time.Millisecond)
	}
}
