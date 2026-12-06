package viewport

import (
	"math"
	"testing"
)

// photo is a 24-megapixel photo in a 1200×800-point window on a 2x screen:
// fitting it is 0.2 points per pixel, actual size 0.5.
var photo = Stage{Pic: Size{6000, 4000}, View: Size{1200, 800}, Ratio: 2}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func nearRect(a, b Rect) bool {
	return near(a.X, b.X) && near(a.Y, b.Y) && near(a.W, b.W) && near(a.H, b.H)
}

func TestFittedFrame(t *testing.T) {
	if got, want := photo.Frame(View{}), (Rect{0, 0, 1200, 800}); !nearRect(got, want) {
		t.Fatalf("Frame(fit) = %+v, want %+v", got, want)
	}
	if got := photo.Percent(View{}); !near(got, 40) {
		t.Fatalf("Percent(fit) = %v, want 40", got)
	}
}

func TestFillingStageFitsASmallPictureAsTheLargerOne(t *testing.T) {
	// A RAW's 1920x1280 preview in the 1200x800-point window on a 2x screen.
	small := Stage{Pic: Size{1920, 1280}, View: Size{1200, 800}, Ratio: 2}
	if got, want := small.Frame(View{}), (Rect{120, 80, 960, 640}); !nearRect(got, want) {
		t.Fatalf("Frame(fit) = %+v, want %+v: one picture pixel per screen pixel", got, want)
	}
	small.Fill = true
	if got, want := small.Frame(View{}), (Rect{0, 0, 1200, 800}); !nearRect(got, want) {
		t.Fatalf("Frame(fit) with Fill = %+v, want %+v: the window filled", got, want)
	}
}

func TestZoomKeepsThePointUnderThePointer(t *testing.T) {
	// Zoom to actual size around the top-left quarter of the window.
	x, y := 300.0, 200.0
	px, py := photo.PictureAt(View{}, x, y) // 1500, 1000
	v := photo.ZoomTo(View{}, photo.ActualSize(), x, y)
	if gx, gy := photo.PictureAt(v, x, y); !near(gx, px) || !near(gy, py) {
		t.Fatalf("after zooming, (%v, %v) is under the pointer, want (%v, %v)", gx, gy, px, py)
	}
	if !near(photo.Percent(v), 100) {
		t.Fatalf("Percent = %v, want 100", photo.Percent(v))
	}
}

func TestZoomNearTheEdgeIsClamped(t *testing.T) {
	// Around the top-left corner the picture's corner stays in the
	// window's: no gap opens.
	v := photo.ZoomTo(View{}, photo.ActualSize(), 0, 0)
	if r := photo.Frame(v); !near(r.X, 0) || !near(r.Y, 0) {
		t.Fatalf("frame = %+v, want the corner at 0, 0", r)
	}
}

func TestZoomOutPastTheFitFitsAgain(t *testing.T) {
	v := photo.ZoomTo(View{}, photo.ActualSize(), 600, 400)
	if v.Fitted() {
		t.Fatal("actual size fits")
	}
	if v = photo.ZoomBy(v, 0.1, 600, 400); !v.Fitted() {
		t.Fatalf("zoomed out past the fit: %+v, want fitted", v)
	}
}

func TestZoomStopsAtMax(t *testing.T) {
	v := photo.ZoomTo(View{}, 100, 600, 400)
	if !near(photo.Percent(v), 1600) {
		t.Fatalf("Percent = %v, want 1600", photo.Percent(v))
	}
}

func TestPanStaysInsideThePicture(t *testing.T) {
	v := photo.ZoomTo(View{}, photo.ActualSize(), 600, 400) // centered, 3000×2000 points
	v = photo.Pan(v, -100, 50)
	if r := photo.Frame(v); !near(r.X, -900-100) || !near(r.Y, -600+50) {
		t.Fatalf("frame after pan = %+v", r)
	}
	v = photo.Pan(v, 1e6, 1e6)
	if r := photo.Frame(v); !near(r.X, 0) || !near(r.Y, 0) {
		t.Fatalf("frame after a long pan = %+v, want the corner at 0, 0", r)
	}
	if fit := photo.Pan(View{}, 50, 50); !fit.Fitted() {
		t.Fatal("a fitted picture panned")
	}
}

func TestNarrowAxisStaysCentered(t *testing.T) {
	// A tall picture zoomed until it fills the height but not the width.
	s := Stage{Pic: Size{1000, 4000}, View: Size{1200, 800}, Ratio: 1}
	v := s.ZoomTo(View{}, 0.5, 600, 400) // 500×2000 points
	if r := s.Frame(s.Pan(v, 300, 0)); !near(r.X, 350) {
		t.Fatalf("frame = %+v, want x 350, centered across", r)
	}
}

func TestFrameOfAZoomBelowTheFitIsTheFit(t *testing.T) {
	if got, want := photo.Frame(View{Scale: 0.1, CX: 10, CY: 10}), photo.Frame(View{}); !nearRect(got, want) {
		t.Fatalf("Frame(below the fit) = %+v, want the fit %+v", got, want)
	}
}

func TestToggle(t *testing.T) {
	v := photo.Toggle(View{}, 600, 400)
	if r := photo.Frame(v); !near(photo.Percent(v), 100) || !near(r.X, -900) || !near(r.Y, -600) {
		t.Fatalf("toggle from fit: Percent = %v, want 100", photo.Percent(v))
	}
	if v = photo.Toggle(v, 600, 400); !v.Fitted() {
		t.Fatal("toggle from actual size doesn't fit")
	}
	small := Stage{Pic: Size{200, 100}, View: Size{1200, 800}, Ratio: 2}
	if v := small.Toggle(View{}, 600, 400); !v.Fitted() {
		t.Fatal("a picture fitted at actual size zoomed")
	}
}

func TestStep(t *testing.T) {
	v := photo.Step(View{}, 1) // from 40% to 50%
	if !near(photo.Percent(v), 50) {
		t.Fatalf("step in from fit: %v%%, want 50", photo.Percent(v))
	}
	v = photo.Step(v, 1)
	if !near(photo.Percent(v), 67) {
		t.Fatalf("step in: %v%%, want 67", photo.Percent(v))
	}
	v = photo.Step(photo.Step(v, -1), -1)
	if !v.Fitted() {
		t.Fatalf("stepping out below the fit: %v%%, want fitted", photo.Percent(v))
	}
}

func TestResizeKeepsZoomAndClamps(t *testing.T) {
	v := photo.ZoomTo(View{}, photo.ActualSize(), 1200, 800) // bottom-right
	bigger := photo
	bigger.View = Size{2400, 1600}
	r := bigger.Frame(v)
	if !near(r.W, 3000) || r.X+r.W < 2400-1e-6 || r.Y+r.H < 1600-1e-6 {
		t.Fatalf("frame in a bigger window = %+v, want 3000 wide covering it", r)
	}
}
