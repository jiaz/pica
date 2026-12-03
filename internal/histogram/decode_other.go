//go:build !darwin

package histogram

import (
	"bytes"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
)

// DecodeSample decodes a sample RGBA image of path scaled to at most maxEdge
// pixels on its long side using Go's standard image decoders.
func DecodeSample(path string, maxEdge int) (*image.RGBA, error) {
	if path == "" {
		return nil, errors.New("histogram: empty path")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	return toSampleRGBA(img, maxEdge), nil
}

// DecodeSampleBytes decodes a sample RGBA image from encoded bytes scaled to
// at most maxEdge pixels on its long side.
func DecodeSampleBytes(data []byte, maxEdge int) (*image.RGBA, error) {
	if len(data) == 0 {
		return nil, errors.New("histogram: empty data")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return toSampleRGBA(img, maxEdge), nil
}

func toSampleRGBA(img image.Image, maxEdge int) *image.RGBA {
	if maxEdge <= 0 {
		maxEdge = 512
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return image.NewRGBA(image.Rect(0, 0, 0, 0))
	}
	long := max(w, h)
	ow, oh := w, h
	if long > maxEdge {
		ow = max(1, w*maxEdge/long)
		oh = max(1, h*maxEdge/long)
	}
	out := image.NewRGBA(image.Rect(0, 0, ow, oh))
	for y := range oh {
		sy := b.Min.Y + y*h/oh
		for x := range ow {
			sx := b.Min.X + x*w/ow
			r16, g16, b16, a16 := img.At(sx, sy).RGBA()
			off := y*out.Stride + x*4
			out.Pix[off] = uint8(r16 >> 8)
			out.Pix[off+1] = uint8(g16 >> 8)
			out.Pix[off+2] = uint8(b16 >> 8)
			out.Pix[off+3] = uint8(a16 >> 8)
		}
	}
	return out
}
