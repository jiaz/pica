// Package viewport places a picture in a view: fitting it, and zooming and
// panning it. Lengths are in points; a picture's size is in its pixels,
// upright.
package viewport

// Size is a width and a height.
type Size struct{ W, H float64 }

// Rect is a picture's frame in the view.
type Rect struct{ X, Y, W, H float64 }

// Fit returns the scale, in points per picture pixel, that shows a picture
// of size pic whole in a view of size view, at most one picture pixel per
// screen pixel (1/ratio points): small pictures are not blown up. It is 0
// while either has no size.
func Fit(pic, view Size, ratio float64) float64 {
	if pic.W <= 0 || pic.H <= 0 || view.W <= 0 || view.H <= 0 {
		return 0
	}
	s := min(view.W/pic.W, view.H/pic.H)
	if ratio > 0 {
		s = min(s, 1/ratio)
	}
	return s
}

// Centered returns the frame of a picture of size pic at scale in the
// middle of a view of size view.
func Centered(pic, view Size, scale float64) Rect {
	w, h := pic.W*scale, pic.H*scale
	return Rect{X: (view.W - w) / 2, Y: (view.H - h) / 2, W: w, H: h}
}
