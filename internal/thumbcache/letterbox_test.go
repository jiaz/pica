package thumbcache

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/evanoberholster/imagemeta"
)

// barredJPEG draws a w x h picture inside a bw x bh black frame, centered, as
// a camera's thumbnail of a photo of another shape, and encodes it the way
// cameras do, at a middling quality. Outside the frame's bars, the picture is
// dark along its top darkTop rows.
func barredJPEG(t *testing.T, bw, bh, w, h, darkTop int) []byte {
	t.Helper()
	return barredJPEGDarkSides(t, bw, bh, w, h, darkTop, 0)
}

// barredJPEGDarkSides is barredJPEG with the picture also dark along its
// left and right darkSides columns.
func barredJPEGDarkSides(t *testing.T, bw, bh, w, h, darkTop, darkSides int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, bw, bh))
	x0, y0 := (bw-w)/2, (bh-h)/2
	for y := range bh {
		for x := range bw {
			c := color.RGBA{A: 255}
			inside := x >= x0 && x < x0+w && y >= y0 && y < y0+h
			if inside && y-y0 >= darkTop && x-x0 >= darkSides && x0+w-1-x >= darkSides {
				c = color.RGBA{R: uint8(90 + x%120), G: uint8(140 + y%90), B: 200, A: 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 75}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// edgeLuma returns the mean luma of the first and last rows and columns.
func edgeLuma(t *testing.T, data []byte) (top, bottom, left, right float64) {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	mean := func(x0, y0, x1, y1 int) float64 {
		sum, n := 0.0, 0
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				sum += float64(color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y)
				n++
			}
		}
		return sum / float64(n)
	}
	return mean(b.Min.X, b.Min.Y, b.Max.X, b.Min.Y+1), mean(b.Min.X, b.Max.Y-1, b.Max.X, b.Max.Y),
		mean(b.Min.X, b.Min.Y, b.Min.X+1, b.Max.Y), mean(b.Max.X-1, b.Min.Y, b.Max.X, b.Max.Y)
}

func TestTrimLetterboxCropsBarsAboveAndBelow(t *testing.T) {
	// A 3:2 photo's thumbnail: 160x106 inside 160x120.
	out := trimLetterbox(barredJPEG(t, 160, 120, 160, 106, 0))
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != 160 || cfg.Height < 102 || cfg.Height > 106 {
		t.Fatalf("trimmed = %dx%d, want 160 x 102..106", cfg.Width, cfg.Height)
	}
	if top, bottom, _, _ := edgeLuma(t, out); top < 100 || bottom < 100 {
		t.Fatalf("edge rows' luma = %.0f, %.0f; want the picture's (over 100), not a bar's", top, bottom)
	}
}

func TestTrimLetterboxKeepsDarkSidesOfALetterboxedPicture(t *testing.T) {
	// A 3:2 photo of a canyon, dark along both its sides.
	out := trimLetterbox(barredJPEGDarkSides(t, 160, 120, 160, 106, 0, 24))
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != 160 || cfg.Height < 102 || cfg.Height > 106 {
		t.Fatalf("trimmed = %dx%d, want 160 x 102..106: the bars cropped and the dark sides kept", cfg.Width, cfg.Height)
	}
}

func TestTrimLetterboxCropsBarsBesideAPicture(t *testing.T) {
	// A square photo's thumbnail: 120x120 inside 160x120.
	out := trimLetterbox(barredJPEG(t, 160, 120, 120, 120, 0))
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Height != 120 || cfg.Width < 116 || cfg.Width > 120 {
		t.Fatalf("trimmed = %dx%d, want 116..120 x 120", cfg.Width, cfg.Height)
	}
	if _, _, left, right := edgeLuma(t, out); left < 100 || right < 100 {
		t.Fatalf("edge columns' luma = %.0f, %.0f; want the picture's (over 100), not a bar's", left, right)
	}
}

func TestTrimLetterboxKeepsPicturesWithoutPairedBars(t *testing.T) {
	for name, data := range map[string][]byte{
		"no bars":            barredJPEG(t, 160, 120, 160, 120, 0),
		"dark along the top": barredJPEG(t, 160, 120, 160, 120, 30),
		"bars too uneven":    barredJPEG(t, 160, 120, 160, 106, 6),
	} {
		if out := trimLetterbox(data); !bytes.Equal(out, data) {
			cfg, _ := jpeg.DecodeConfig(bytes.NewReader(out))
			t.Errorf("%s: trimmed to %dx%d, want it as it was", name, cfg.Width, cfg.Height)
		}
	}
}

func TestStripThumbOfLetterboxedExifThumbIsCroppedAndUpright(t *testing.T) {
	dir := t.TempDir()
	photo := filepath.Join(dir, "DSCF0001.JPG")
	data := jpegWithExifThumbData(t, makeJPEG(t, 1200, 800), barredJPEG(t, 160, 120, 160, 106, 0), 6)
	if err := os.WriteFile(photo, data, 0o644); err != nil {
		t.Fatal(err)
	}
	c := New(filepath.Join(dir, "cache"), DefaultMaxBytes)
	res, err := c.Get(photo, TierStrip)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(res.Data))
	if err != nil || cfg.Width != 160 || cfg.Height < 102 || cfg.Height > 106 {
		t.Fatalf("strip thumb = %dx%d (err=%v), want 160 x 102..106", cfg.Width, cfg.Height, err)
	}
	ex, err := imagemeta.Decode(bytes.NewReader(res.Data))
	if err != nil || uint16(ex.IFD0.Orientation) != 6 {
		t.Fatalf("strip thumb orientation = %v (err=%v), want 6", ex.IFD0.Orientation, err)
	}
}
