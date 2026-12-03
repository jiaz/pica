package rendercache

import "math"

// fitSize is the size of a w×h picture shrunk to maxEdge on its long side,
// or w×h when it already fits or maxEdge is not positive.
func fitSize(w, h, maxEdge int) (int, int) {
	long := max(w, h)
	if maxEdge <= 0 || long <= maxEdge {
		return w, h
	}
	scale := float64(maxEdge) / float64(long)
	dw := max(1, int(math.Round(float64(w)*scale)))
	dh := max(1, int(math.Round(float64(h)*scale)))
	if w >= h {
		dw = maxEdge
	} else {
		dh = maxEdge
	}
	return dw, dh
}
