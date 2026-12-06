package viewport

import "math"

// MaxZoom is the largest zoom, in screen pixels per picture pixel: 1600%.
const MaxZoom = 16

// View is how a picture is zoomed and panned. The zero View fits it to
// the view, following the view's size; any other has a scale and the
// picture point at the view's center.
type View struct {
	// Scale is in points per picture pixel; 0 fits the picture.
	Scale float64
	// CX and CY are the picture point, in its pixels, at the view's center.
	CX, CY float64
}

// Fitted says whether v fits the picture rather than zooming it.
func (v View) Fitted() bool { return v.Scale == 0 }

// Stage is what places a picture: its size in pixels, the view's in
// points, and the screen's pixels per point.
type Stage struct {
	Pic, View Size
	Ratio     float64
	// Fill says the picture stands in for a larger one of its shape, as a
	// camera's small preview does for its RAW: fitting enlarges it as it
	// would the larger one.
	Fill bool
}

// Fit is the scale that fits the picture (the package's Fit), not limited
// to one picture pixel per screen pixel when it fills.
func (s Stage) Fit() float64 {
	if s.Fill {
		return Fit(s.Pic, s.View, 0)
	}
	return Fit(s.Pic, s.View, s.Ratio)
}

// ActualSize is the scale of one picture pixel per screen pixel: 100%.
func (s Stage) ActualSize() float64 {
	if s.Ratio <= 0 {
		return 1
	}
	return 1 / s.Ratio
}

// Scale returns the scale v shows the picture at.
func (s Stage) Scale(v View) float64 {
	if v.Fitted() {
		return s.Fit()
	}
	return v.Scale
}

// Percent returns v's zoom as screen pixels per picture pixel, 100 for
// actual size.
func (s Stage) Percent(v View) float64 { return s.Scale(v) / s.ActualSize() * 100 }

// Frame returns where the picture shows in the view under v: centered on
// each axis it is narrower than the view along, and elsewhere placed so
// v's center point is at the view's center, kept from leaving a gap at
// the view's edges.
func (s Stage) Frame(v View) Rect {
	if v = s.Clamp(v); v.Fitted() {
		return Centered(s.Pic, s.View, s.Fit())
	}
	w, h := s.Pic.W*v.Scale, s.Pic.H*v.Scale
	r := Rect{W: w, H: h}
	r.X = place(w, s.View.W, s.View.W/2-v.CX*v.Scale)
	r.Y = place(h, s.View.H, s.View.H/2-v.CY*v.Scale)
	return r
}

// place returns the offset of a length within room: centered when it is
// shorter, else want kept from leaving a gap at either end.
func place(length, room, want float64) float64 {
	if length <= room {
		return (room - length) / 2
	}
	return min(0, max(room-length, want))
}

// Clamp keeps v's scale within fit and MaxZoom and its center where the
// picture covers the view, centered along an axis it doesn't fill. Zooming
// out to the fit, or past it, fits again.
func (s Stage) Clamp(v View) View {
	if v.Fitted() {
		return v
	}
	fit := s.Fit()
	if fit == 0 {
		return v
	}
	if v.Scale <= fit*1.0001 {
		return View{}
	}
	v.Scale = min(v.Scale, MaxZoom*s.ActualSize())
	v.CX = clampCenter(v.CX, s.Pic.W, s.View.W/v.Scale)
	v.CY = clampCenter(v.CY, s.Pic.H, s.View.H/v.Scale)
	return v
}

// clampCenter keeps a center between half the visible span from each end
// of a picture's length, or at its middle when the span covers it.
func clampCenter(c, length, span float64) float64 {
	if span >= length {
		return length / 2
	}
	return min(max(c, span/2), length-span/2)
}

// PictureAt returns the picture point, in its pixels, under the view
// point (x, y) as v shows it.
func (s Stage) PictureAt(v View, x, y float64) (px, py float64) {
	r := s.Frame(v)
	scale := s.Scale(v)
	if scale == 0 {
		return 0, 0
	}
	return (x - r.X) / scale, (y - r.Y) / scale
}

// ZoomTo returns v at scale, keeping the picture point under the view
// point (x, y) where it is, as a pinch or a click around the pointer does.
func (s Stage) ZoomTo(v View, scale, x, y float64) View {
	if s.Fit() == 0 {
		return v
	}
	px, py := s.PictureAt(v, x, y)
	n := View{Scale: scale}
	// The center that puts (px, py) under (x, y).
	n.CX = px + (s.View.W/2-x)/scale
	n.CY = py + (s.View.H/2-y)/scale
	return s.Clamp(n)
}

// ZoomBy returns v zoomed by factor around the view point (x, y).
func (s Stage) ZoomBy(v View, factor, x, y float64) View {
	return s.ZoomTo(v, s.Scale(v)*factor, x, y)
}

// steps are the zooms the zoom-in and zoom-out keys stop at, in screen
// pixels per picture pixel.
var steps = []float64{0.1, 0.125, 0.25, 0.33, 0.5, 0.67, 1, 1.5, 2, 3, 4, 6, 8, 12, 16}

// Step returns v zoomed in (dir > 0) or out (dir < 0) to the next of the
// usual zooms, around the view's center.
func (s Stage) Step(v View, dir int) View {
	cur := s.Scale(v) / s.ActualSize()
	next := cur
	if dir > 0 {
		next = MaxZoom
		for _, z := range steps {
			if z > cur*1.001 {
				next = z
				break
			}
		}
	} else {
		next = 0
		for i := len(steps) - 1; i >= 0; i-- {
			if steps[i] < cur*0.999 {
				next = steps[i]
				break
			}
		}
		if next == 0 {
			return View{}
		}
	}
	return s.ZoomTo(v, next*s.ActualSize(), s.View.W/2, s.View.H/2)
}

// Pan returns v moved by (dx, dy) points, as a drag moves the picture.
func (s Stage) Pan(v View, dx, dy float64) View {
	if v.Fitted() {
		return v
	}
	v.CX -= dx / v.Scale
	v.CY -= dy / v.Scale
	return s.Clamp(v)
}

// Toggle returns the view a double click at (x, y) gives: actual size
// around that point from a fitted picture, or the fit from a zoomed one.
// A picture already at actual size when fitted stays fitted.
func (s Stage) Toggle(v View, x, y float64) View {
	if !v.Fitted() {
		return View{}
	}
	return s.ZoomTo(v, s.ActualSize(), x, y)
}

// Zoomed says whether the picture shows larger than its fit, so it pans.
func (s Stage) Zoomed(v View) bool {
	return !v.Fitted() && v.Scale > s.Fit()*1.0001 && !math.IsNaN(v.Scale)
}
