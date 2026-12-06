package thumbcache

import (
	"bytes"
	"image"
	"image/jpeg"
)

// barLuma is the brightest luma a bar's pixel has once JPEG compression has
// smeared its edge; barStray is the share of a bar's line allowed brighter.
const (
	barLuma  = 40
	barStray = 0.02
)

// trimLetterbox returns data, a small JPEG, without black bars on two
// opposite sides, re-encoded; or data itself when it has none. Cameras fit an
// EXIF thumbnail to 160x120 (4:3) whatever the photo's shape and fill the
// rest with black: a 3:2 photo's has a bar six or seven rows high above and
// below it. Without them a grid cell or the stage's placeholder shows the
// picture alone, at its shape. Bars count only in pairs about as thick, so a
// photo dark along one edge keeps that edge, and its bars.
func trimLetterbox(data []byte) []byte {
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return data
	}
	yc, ok := img.(*image.YCbCr)
	if !ok {
		return data
	}
	b := yc.Bounds()
	w, h := b.Dx(), b.Dy()
	rowDark := func(y int) bool {
		bright := 0
		for x := range w {
			if yc.Y[yc.YOffset(b.Min.X+x, b.Min.Y+y)] > barLuma {
				bright++
			}
		}
		return float64(bright) <= barStray*float64(w)
	}
	colDark := func(x int) bool {
		bright := 0
		for y := range h {
			if yc.Y[yc.YOffset(b.Min.X+x, b.Min.Y+y)] > barLuma {
				bright++
			}
		}
		return float64(bright) <= barStray*float64(h)
	}
	// A camera fits the picture to two of the frame's sides and fills the
	// other two: bars run along one axis only, above and below where both
	// could, as a picture dark at both sides would otherwise lose them.
	top, bottom := bars(h, rowDark)
	left, right := 0, 0
	if top == 0 {
		left, right = bars(w, colDark)
	}
	if top == 0 && left == 0 {
		return data
	}
	crop := image.Rect(b.Min.X+left, b.Min.Y+top, b.Max.X-right, b.Max.Y-bottom)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, yc.SubImage(crop), &jpeg.Options{Quality: 92}); err != nil {
		return data
	}
	return out.Bytes()
}

// bars returns how many lines to crop at each end of n lines, given which
// are dark: both ends' dark runs, when they are within two lines of each
// other and leave half the lines or more, each with the one line past it,
// which JPEG's blocks blend with the bar. Otherwise none.
func bars(n int, dark func(int) bool) (lo, hi int) {
	for lo < n && dark(lo) {
		lo++
	}
	for hi < n-lo && dark(n-1-hi) {
		hi++
	}
	if lo == 0 || hi == 0 || lo-hi > 2 || hi-lo > 2 {
		return 0, 0
	}
	lo, hi = lo+1, hi+1
	if n-lo-hi < n/2 {
		return 0, 0
	}
	return lo, hi
}
