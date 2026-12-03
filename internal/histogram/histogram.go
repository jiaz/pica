// Package histogram computes Lightroom-style RGB and luminance histograms,
// tonal-zone mappings, clipping statistics, clipping warning overlays, and
// live RGB pixel sampling for photos.
package histogram

import (
	"image"
	"image/color"
	"math"
)

// TonalZone identifies one of Lightroom's five tonal regions across the
// horizontal luminance axis (Blacks, Shadows, Exposure, Highlights, Whites).
type TonalZone uint8

const (
	ZoneNone TonalZone = iota
	ZoneBlacks
	ZoneShadows
	ZoneExposure
	ZoneHighlights
	ZoneWhites
)

// ZoneDividers are the four normalized [0..1] boundaries separating Lightroom's
// five tonal zones (Blacks | Shadows | Exposure | Highlights | Whites).
var ZoneDividers = [4]float64{0.10, 0.30, 0.70, 0.90}

// ZoneAt returns the tonal zone for a normalized horizontal coordinate t in [0, 1].
func ZoneAt(t float64) TonalZone {
	if math.IsNaN(t) || t < 0 || t > 1 {
		return ZoneNone
	}
	switch {
	case t < ZoneDividers[0]:
		return ZoneBlacks
	case t < ZoneDividers[1]:
		return ZoneShadows
	case t < ZoneDividers[2]:
		return ZoneExposure
	case t < ZoneDividers[3]:
		return ZoneHighlights
	default:
		return ZoneWhites
	}
}

// ZoneBounds returns the normalized [x0, x1] horizontal span of z.
func ZoneBounds(z TonalZone) (float64, float64) {
	switch z {
	case ZoneBlacks:
		return 0, ZoneDividers[0]
	case ZoneShadows:
		return ZoneDividers[0], ZoneDividers[1]
	case ZoneExposure:
		return ZoneDividers[1], ZoneDividers[2]
	case ZoneHighlights:
		return ZoneDividers[2], ZoneDividers[3]
	case ZoneWhites:
		return ZoneDividers[3], 1
	default:
		return 0, 0
	}
}

// ClipInfo summarizes shadow (level 0) or highlight (level 255) clipping across
// RGB channels, driving Lightroom's color-coded corner indicator triangles.
type ClipInfo struct {
	R, G, B    bool    // per-channel clipping exceeded threshold
	AllPercent float64 // percentage [0..100] of pixels clipped in all 3 channels
	AnyPercent float64 // percentage [0..100] of pixels clipped in at least 1 channel
}

// Active reports whether at least one channel is clipped.
func (c ClipInfo) Active() bool { return c.R || c.G || c.B }

// Data holds raw and display-normalized 256-bin histograms for a photo.
type Data struct {
	R, G, B, Lum        [256]uint32
	NormR, NormG, NormB [256]float32
	NormLum             [256]float32
	Pixels              int
	ShadowClip          ClipInfo
	HighlightClip       ClipInfo
	Valid               bool
}

// ComputeFromRGBA computes a 256-bin RGB + Rec.709 luminance histogram from
// an 8-bit RGBA image. Large images are strided uniformly so even a full-res
// RAW frame computes in under a millisecond while preserving accuracy.
// Fully transparent pixels (A == 0) are ignored.
func ComputeFromRGBA(img *image.RGBA) Data {
	if img == nil || img.Rect.Empty() {
		return Data{}
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	// Target at most ~300k sampled pixels for fast, rock-solid 256-bin stats.
	step := 1
	if area := w * h; area > 320_000 {
		step = max(1, int(math.Sqrt(float64(area)/262_144.0)))
	}

	var d Data
	var shadowAll, shadowAny, highAll, highAny int
	pix := img.Pix
	stride := img.Stride

	for y := 0; y < h; y += step {
		row := y * stride
		for x := 0; x < w; x += step {
			off := row + x*4
			a := pix[off+3]
			if a == 0 {
				continue
			}
			r, g, b := pix[off], pix[off+1], pix[off+2]
			if a < 255 {
				// Unpremultiply so semi-transparent PNG edges don't skew toward black.
				ai := uint32(a)
				r = uint8(min(255, (uint32(r)*255+ai/2)/ai))
				g = uint8(min(255, (uint32(g)*255+ai/2)/ai))
				b = uint8(min(255, (uint32(b)*255+ai/2)/ai))
			}
			d.R[r]++
			d.G[g]++
			d.B[b]++
			lum := (2126*uint32(r) + 7152*uint32(g) + 722*uint32(b) + 5000) / 10000
			if lum > 255 {
				lum = 255
			}
			d.Lum[lum]++
			d.Pixels++

			if r == 0 || g == 0 || b == 0 {
				shadowAny++
				if r == 0 && g == 0 && b == 0 {
					shadowAll++
				}
			}
			if r == 255 || g == 255 || b == 255 {
				highAny++
				if r == 255 && g == 255 && b == 255 {
					highAll++
				}
			}
		}
	}
	if d.Pixels == 0 {
		return Data{}
	}
	d.Valid = true

	// Clipping threshold: >= 0.01% of pixels (at least 1 pixel) so stray single
	// hot/dead pixels in a huge image don't falsely light up clipping warnings.
	clipThresh := uint32(max(1, d.Pixels/10000))
	d.ShadowClip = ClipInfo{
		R:          d.R[0] >= clipThresh,
		G:          d.G[0] >= clipThresh,
		B:          d.B[0] >= clipThresh,
		AllPercent: float64(shadowAll) * 100.0 / float64(d.Pixels),
		AnyPercent: float64(shadowAny) * 100.0 / float64(d.Pixels),
	}
	d.HighlightClip = ClipInfo{
		R:          d.R[255] >= clipThresh,
		G:          d.G[255] >= clipThresh,
		B:          d.B[255] >= clipThresh,
		AllPercent: float64(highAll) * 100.0 / float64(d.Pixels),
		AnyPercent: float64(highAny) * 100.0 / float64(d.Pixels),
	}

	// Lightroom-style robust vertical normalization: scale by the interior peak
	// (bins 1..254) so extreme clipped spikes at 0 or 255 never flatten the
	// midtone mountain; fall back to full 0..255 peak for pure black/white images.
	smoothR := smoothInterior(d.R)
	smoothG := smoothInterior(d.G)
	smoothB := smoothInterior(d.B)
	smoothL := smoothInterior(d.Lum)

	var peak float64
	for i := 1; i <= 254; i++ {
		if smoothR[i] > peak {
			peak = smoothR[i]
		}
		if smoothG[i] > peak {
			peak = smoothG[i]
		}
		if smoothB[i] > peak {
			peak = smoothB[i]
		}
		if smoothL[i] > peak {
			peak = smoothL[i]
		}
	}
	if peak <= 0 {
		for _, i := range []int{0, 255} {
			for _, v := range []float64{smoothR[i], smoothG[i], smoothB[i], smoothL[i]} {
				if v > peak {
					peak = v
				}
			}
		}
	}
	if peak <= 0 {
		return d
	}

	inv := 1.0 / peak
	for i := range 256 {
		d.NormR[i] = clamp01(smoothR[i] * inv)
		d.NormG[i] = clamp01(smoothG[i] * inv)
		d.NormB[i] = clamp01(smoothB[i] * inv)
		d.NormLum[i] = clamp01(smoothL[i] * inv)
	}
	return d
}

// smoothInterior applies a gentle [0.15, 0.70, 0.15] smoothing kernel to
// interior bins 1..254 to suppress 8-bit quantization comb artifacts while
// keeping endpoint clipping spikes at 0 and 255 exact.
func smoothInterior(bins [256]uint32) [256]float64 {
	var out [256]float64
	out[0] = float64(bins[0])
	out[255] = float64(bins[255])
	out[1] = 0.85*float64(bins[1]) + 0.15*float64(bins[2])
	out[254] = 0.15*float64(bins[253]) + 0.85*float64(bins[254])
	for i := 2; i <= 253; i++ {
		out[i] = 0.15*float64(bins[i-1]) + 0.70*float64(bins[i]) + 0.15*float64(bins[i+1])
	}
	return out
}

func clamp01(v float64) float32 {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 1
	}
	return float32(v)
}

// ClippingOverlay builds a transparent RGBA overlay highlighting pure shadow
// clipping (R==0 && G==0 && B==0) in Lightroom blue and pure highlight clipping
// (R==255 && G==255 && B==255) in Lightroom red. Returns nil when neither mode
// is enabled or no pixels in img clip.
func ClippingOverlay(img *image.RGBA, shadow, highlight bool) *image.RGBA {
	if img == nil || img.Rect.Empty() || (!shadow && !highlight) {
		return nil
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	// Cap overlay resolution at 768px so RAW stage frames produce instant,
	// lightweight clipping masks.
	scale := 1
	if long := max(w, h); long > 768 {
		scale = (long + 767) / 768
	}
	ow := max(1, (w+scale-1)/scale)
	oh := max(1, (h+scale-1)/scale)
	out := image.NewRGBA(image.Rect(0, 0, ow, oh))

	shadowCol := color.RGBA{R: 41, G: 112, B: 255, A: 218}   // Lightroom shadow-clipping blue
	highlightCol := color.RGBA{R: 239, G: 56, B: 56, A: 218} // Lightroom highlight-clipping red
	any := false

	src := img.Pix
	sStride := img.Stride
	dst := out.Pix
	dStride := out.Stride

	for oy := range oh {
		sy := min(oy*scale, h-1)
		sRow := sy * sStride
		dRow := oy * dStride
		for ox := range ow {
			sx := min(ox*scale, w-1)
			so := sRow + sx*4
			a := src[so+3]
			if a == 0 {
				continue
			}
			r, g, b := src[so], src[so+1], src[so+2]
			if a < 255 {
				ai := uint32(a)
				r = uint8(min(255, (uint32(r)*255+ai/2)/ai))
				g = uint8(min(255, (uint32(g)*255+ai/2)/ai))
				b = uint8(min(255, (uint32(b)*255+ai/2)/ai))
			}
			do := dRow + ox*4
			if highlight && r == 255 && g == 255 && b == 255 {
				dst[do] = highlightCol.R
				dst[do+1] = highlightCol.G
				dst[do+2] = highlightCol.B
				dst[do+3] = highlightCol.A
				any = true
			} else if shadow && r == 0 && g == 0 && b == 0 {
				dst[do] = shadowCol.R
				dst[do+1] = shadowCol.G
				dst[do+2] = shadowCol.B
				dst[do+3] = shadowCol.A
				any = true
			}
		}
	}
	if !any {
		return nil
	}
	return out
}

// SamplePixel samples the unpremultiplied 8-bit sRGB pixel at normalized
// displayed coordinates (u, v) in [0, 1] x [0, 1] after undoing turns
// clockwise 90-degree view rotations.
func SamplePixel(img *image.RGBA, u, v float64, turns int) (r, g, b uint8, ok bool) {
	if img == nil || img.Rect.Empty() {
		return 0, 0, 0, false
	}
	if math.IsNaN(u) || math.IsNaN(v) || u < 0 || u > 1 || v < 0 || v > 1 {
		return 0, 0, 0, false
	}
	// Map rotated display coordinates (u, v) back to upright image coordinates (iu, iv).
	var iu, iv float64
	switch ((turns % 4) + 4) % 4 {
	case 0:
		iu, iv = u, v
	case 1: // 90 deg clockwise: display (u, v) came from upright (v, 1-u)
		iu, iv = v, 1-u
	case 2: // 180 deg
		iu, iv = 1-u, 1-v
	case 3: // 270 deg clockwise: display (u, v) came from upright (1-v, u)
		iu, iv = 1-v, u
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	x := min(max(int(iu*float64(w)), 0), w-1)
	y := min(max(int(iv*float64(h)), 0), h-1)
	off := y*img.Stride + x*4
	a := img.Pix[off+3]
	if a == 0 {
		return 0, 0, 0, false
	}
	r, g, b = img.Pix[off], img.Pix[off+1], img.Pix[off+2]
	if a < 255 {
		ai := uint32(a)
		r = uint8(min(255, (uint32(r)*255+ai/2)/ai))
		g = uint8(min(255, (uint32(g)*255+ai/2)/ai))
		b = uint8(min(255, (uint32(b)*255+ai/2)/ai))
	}
	return r, g, b, true
}
