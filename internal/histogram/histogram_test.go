package histogram

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestComputeFromRGBASolidAndClipping(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	// Fill 80% with midtone (120, 150, 180), 10% pure black, 10% red-only clipped (255, 80, 40).
	for y := range 100 {
		for x := range 100 {
			switch {
			case y < 10:
				img.SetRGBA(x, y, color.RGBA{0, 0, 0, 255})
			case y < 20:
				img.SetRGBA(x, y, color.RGBA{255, 80, 40, 255})
			default:
				img.SetRGBA(x, y, color.RGBA{120, 150, 180, 255})
			}
		}
	}

	d := ComputeFromRGBA(img)
	if !d.Valid {
		t.Fatal("expected valid histogram")
	}
	if d.Pixels != 10000 {
		t.Fatalf("Pixels = %d, want 10000", d.Pixels)
	}
	if d.R[120] != 8000 || d.G[150] != 8000 || d.B[180] != 8000 {
		t.Fatalf("unexpected midtone bins: R[120]=%d G[150]=%d B[180]=%d", d.R[120], d.G[150], d.B[180])
	}
	if !d.ShadowClip.R || !d.ShadowClip.G || !d.ShadowClip.B || !d.ShadowClip.Active() {
		t.Fatalf("expected all-channel shadow clipping, got %+v", d.ShadowClip)
	}
	if d.ShadowClip.AllPercent < 9.9 || d.ShadowClip.AllPercent > 10.1 {
		t.Fatalf("ShadowClip.AllPercent = %v, want ~10", d.ShadowClip.AllPercent)
	}
	if !d.HighlightClip.R || d.HighlightClip.G || d.HighlightClip.B {
		t.Fatalf("expected red-only highlight clipping, got %+v", d.HighlightClip)
	}
	if d.HighlightClip.AllPercent != 0 {
		t.Fatalf("HighlightClip.AllPercent = %v, want 0", d.HighlightClip.AllPercent)
	}
	if d.HighlightClip.AnyPercent < 9.9 || d.HighlightClip.AnyPercent > 10.1 {
		t.Fatalf("HighlightClip.AnyPercent = %v, want ~10", d.HighlightClip.AnyPercent)
	}
}

func TestComputeInteriorNormalizationIgnoresEndpointSpike(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	// 95% pure white (bin 255), 5% mid-gray (bin 128).
	for y := range 100 {
		for x := range 100 {
			if y < 95 {
				img.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
			} else {
				img.SetRGBA(x, y, color.RGBA{128, 128, 128, 255})
			}
		}
	}
	d := ComputeFromRGBA(img)
	// Interior peak at bin 128 should normalize to 1.0 instead of being crushed to 0.05.
	if d.NormR[128] < 0.99 {
		t.Fatalf("NormR[128] = %v, want ~1.0 (interior scaling)", d.NormR[128])
	}
	if d.NormR[255] != 1.0 {
		t.Fatalf("NormR[255] = %v, want 1.0 (clamped endpoint)", d.NormR[255])
	}
}

func TestComputeTransparentPixelsSkipped(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	// Leave all pixels transparent except 4 opaque green pixels.
	for x := range 4 {
		img.SetRGBA(x, 0, color.RGBA{10, 200, 20, 255})
	}
	d := ComputeFromRGBA(img)
	if !d.Valid || d.Pixels != 4 {
		t.Fatalf("Valid=%v Pixels=%d, want true, 4", d.Valid, d.Pixels)
	}
	if d.ShadowClip.Active() {
		t.Fatalf("transparent pixels should not count as shadow clipping: %+v", d.ShadowClip)
	}
}

func TestTonalZones(t *testing.T) {
	cases := []struct {
		x    float64
		want TonalZone
	}{
		{-0.1, ZoneNone},
		{0.0, ZoneBlacks},
		{0.09, ZoneBlacks},
		{0.10, ZoneShadows},
		{0.29, ZoneShadows},
		{0.30, ZoneExposure},
		{0.50, ZoneExposure},
		{0.70, ZoneHighlights},
		{0.89, ZoneHighlights},
		{0.90, ZoneWhites},
		{1.00, ZoneWhites},
		{1.1, ZoneNone},
	}
	for _, tc := range cases {
		if got := ZoneAt(tc.x); got != tc.want {
			t.Errorf("ZoneAt(%v) = %v, want %v", tc.x, got, tc.want)
		}
	}
	x0, x1 := ZoneBounds(ZoneExposure)
	if x0 != 0.30 || x1 != 0.70 {
		t.Fatalf("ZoneBounds(ZoneExposure) = (%v, %v), want (0.30, 0.70)", x0, x1)
	}
}

func TestClippingOverlay(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 2))
	img.SetRGBA(0, 0, color.RGBA{0, 0, 0, 255})       // pure black -> shadow clip
	img.SetRGBA(1, 0, color.RGBA{255, 255, 255, 255}) // pure white -> highlight clip
	img.SetRGBA(2, 0, color.RGBA{128, 128, 128, 255}) // midtone -> transparent
	img.SetRGBA(3, 0, color.RGBA{255, 0, 0, 255})     // single-channel only -> transparent

	if got := ClippingOverlay(img, false, false); got != nil {
		t.Fatal("expected nil overlay when both shadow and highlight are off")
	}

	ov := ClippingOverlay(img, true, true)
	if ov == nil {
		t.Fatal("expected non-nil clipping overlay")
	}
	shadowPx := ov.RGBAAt(0, 0)
	if shadowPx.A == 0 || shadowPx.B <= shadowPx.R {
		t.Fatalf("expected blue shadow pixel, got %+v", shadowPx)
	}
	highPx := ov.RGBAAt(1, 0)
	if highPx.A == 0 || highPx.R <= highPx.B {
		t.Fatalf("expected red highlight pixel, got %+v", highPx)
	}
	if midPx := ov.RGBAAt(2, 0); midPx.A != 0 {
		t.Fatalf("expected transparent midtone pixel, got %+v", midPx)
	}
	if singlePx := ov.RGBAAt(3, 0); singlePx.A != 0 {
		t.Fatalf("expected transparent single-channel pixel, got %+v", singlePx)
	}
}

func TestSamplePixelRotations(t *testing.T) {
	// 2x2 image: TL=Red, TR=Green, BL=Blue, BR=White.
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.SetRGBA(0, 0, color.RGBA{255, 0, 0, 255})
	img.SetRGBA(1, 0, color.RGBA{0, 255, 0, 255})
	img.SetRGBA(0, 1, color.RGBA{0, 0, 255, 255})
	img.SetRGBA(1, 1, color.RGBA{255, 255, 255, 255})

	// Top-left display corner (0.1, 0.1) under 0, 1, 2, 3 clockwise turns:
	// turns=0: TL=Red; turns=1 (90 CW): BL moved to TL -> Blue;
	// turns=2 (180): BR moved to TL -> White; turns=3 (270 CW): TR moved to TL -> Green.
	wants := [4][3]uint8{
		{255, 0, 0},
		{0, 0, 255},
		{255, 255, 255},
		{0, 255, 0},
	}
	for turns, w := range wants {
		r, g, b, ok := SamplePixel(img, 0.1, 0.1, turns)
		if !ok || r != w[0] || g != w[1] || b != w[2] {
			t.Errorf("SamplePixel(turns=%d) = (%d,%d,%d,%v), want (%d,%d,%d,true)",
				turns, r, g, b, ok, w[0], w[1], w[2])
		}
	}
	if _, _, _, ok := SamplePixel(img, -0.1, 0.5, 0); ok {
		t.Fatal("expected out-of-bounds sample to return ok=false")
	}
}

func TestDecodeSampleOrientationAndBytes(t *testing.T) {
	// Top half pure red, bottom half pure blue -> verifies top-row-first orientation.
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		c := color.RGBA{240, 20, 20, 255}
		if y >= 32 {
			c = color.RGBA{20, 40, 240, 255}
		}
		for x := range 64 {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "split.png")
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	for name, sample := range map[string]func() (*image.RGBA, error){
		"file":  func() (*image.RGBA, error) { return DecodeSample(p, 32) },
		"bytes": func() (*image.RGBA, error) { return DecodeSampleBytes(buf.Bytes(), 32) },
	} {
		t.Run(name, func(t *testing.T) {
			got, err := sample()
			if err != nil {
				t.Fatalf("decode failed: %v", err)
			}
			if got.Rect.Dx() > 32 || got.Rect.Dy() > 32 {
				t.Fatalf("unexpected sample size: %v", got.Rect)
			}
			rTop, _, bTop, ok := SamplePixel(got, 0.5, 0.25, 0)
			if !ok || rTop < 200 || bTop > 60 {
				t.Fatalf("top pixel = (%d,_,%d,ok=%v), want red", rTop, bTop, ok)
			}
			rBot, _, bBot, ok := SamplePixel(got, 0.5, 0.75, 0)
			if !ok || bBot < 200 || rBot > 60 {
				t.Fatalf("bottom pixel = (%d,_,%d,ok=%v), want blue", rBot, bBot, ok)
			}
		})
	}
}
