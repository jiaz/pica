//go:build darwin

package rendercache

import (
	"bytes"
	"image"
	"image/color"
	"testing"
)

// testPhoto has smooth gradients and fine detail, as photos do.
func testPhoto(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			v := uint8(0)
			if (x/4+y/4)%2 == 0 {
				v = 24
			}
			img.SetRGBA(x, y, color.RGBA{uint8(x*200/w) + v, uint8(y*200/h) + v, 100 + v, 255})
		}
	}
	return img
}

func meanDiff(a, b *image.RGBA) float64 {
	var sum, n float64
	for i := 0; i < len(a.Pix); i += 4 {
		for c := range 3 {
			d := float64(a.Pix[i+c]) - float64(b.Pix[i+c])
			if d < 0 {
				d = -d
			}
			sum += d
			n++
		}
	}
	return sum / n
}

func TestEncodeThenDecodeKeepsThePicture(t *testing.T) {
	src := testPhoto(640, 400)
	data, err := Encode(src, Quality)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte{0xFF, 0xD8}) {
		t.Fatal("Encode did not produce a JPEG")
	}
	got, err := DecodeFit(data, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got.Rect.Dx() != 640 || got.Rect.Dy() != 400 {
		t.Fatalf("decoded %v, want 640×400", got.Rect)
	}
	if d := meanDiff(src, got); d > 3 {
		t.Fatalf("decoded picture differs by %.2f levels on average, want <= 3", d)
	}
	for i := 3; i < len(got.Pix); i += 4 {
		if got.Pix[i] != 255 {
			t.Fatal("decoded picture is not opaque")
		}
	}
}

func TestDecodeFitShrinksToTheLongEdge(t *testing.T) {
	for _, tc := range []struct{ w, h, edge, dw, dh int }{
		{640, 400, 320, 320, 200},
		{400, 640, 320, 200, 320},
		{640, 400, 1000, 640, 400}, // never enlarges
	} {
		data, err := Encode(testPhoto(tc.w, tc.h), Quality)
		if err != nil {
			t.Fatal(err)
		}
		got, err := DecodeFit(data, tc.edge)
		if err != nil {
			t.Fatal(err)
		}
		if got.Rect.Dx() != tc.dw || got.Rect.Dy() != tc.dh {
			t.Errorf("DecodeFit(%d×%d, %d) = %v, want %d×%d", tc.w, tc.h, tc.edge, got.Rect, tc.dw, tc.dh)
		}
	}
	// A smooth picture shrinks to the same colors.
	smooth := image.NewRGBA(image.Rect(0, 0, 400, 400))
	for i := 0; i < len(smooth.Pix); i += 4 {
		copy(smooth.Pix[i:], []byte{200, 120, 40, 255})
	}
	data, _ := Encode(smooth, Quality)
	got, err := DecodeFit(data, 100)
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := got.At(50, 50).RGBA()
	if d := max(absDiff(r>>8, 200), absDiff(g>>8, 120), absDiff(b>>8, 40)); d > 3 {
		t.Fatalf("shrunk color %d,%d,%d, want about 200,120,40", r>>8, g>>8, b>>8)
	}
}

func absDiff(a uint32, b uint32) uint32 {
	if a > b {
		return a - b
	}
	return b - a
}

func TestEncodeAcceptsASubImage(t *testing.T) {
	whole := testPhoto(300, 200)
	sub := whole.SubImage(image.Rect(50, 40, 250, 160)).(*image.RGBA)
	tight := image.NewRGBA(image.Rect(0, 0, 200, 120))
	for y := range 120 {
		copy(tight.Pix[y*tight.Stride:], whole.Pix[whole.PixOffset(50, 40+y):whole.PixOffset(250, 40+y)])
	}
	got, err := Encode(sub, Quality)
	if err != nil {
		t.Fatal(err)
	}
	want, err := Encode(tight, Quality)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("a sub-image encodes differently from the same pixels laid out tightly")
	}
}

func TestPutThenGetDecodes(t *testing.T) {
	c := New(t.TempDir(), 0)
	k := KeyFor(Env{Engine: "e"}, Fingerprint{3}, Settings{Profile: "Adobe Color", LensCorrection: true})
	if err := c.Put(k, testPhoto(512, 341), Meta{FullWidth: 7008, FullHeight: 4672}); err != nil {
		t.Fatal(err)
	}
	e, ok := c.Get(k)
	if !ok {
		t.Fatal("miss after Put")
	}
	if e.Meta.Width != 512 || e.Meta.Height != 341 || e.Meta.FullWidth != 7008 {
		t.Fatalf("Meta = %+v, want the master's and the photo's sizes", e.Meta)
	}
	got, err := DecodeFit(e.Data, 256)
	if err != nil {
		t.Fatal(err)
	}
	if got.Rect.Dx() != 256 || got.Rect.Dy() != 171 {
		t.Fatalf("decoded %v, want 256×171", got.Rect)
	}
}
