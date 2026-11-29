// Package meta reads what a photo's file says about it: the camera and
// lens, the exposure, when and where it was taken, its color profile.
package meta

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/evanoberholster/imagemeta"
	"github.com/evanoberholster/imagemeta/meta"
)

// headReadBytes bounds the initial buffered read for EXIF and color profile
// parsing so small header reads over SMB/NAS resolve from RAM in one syscall.
const headReadBytes = 256 << 10

type prefixReader struct {
	f    *os.File
	head []byte
	size int64
	pos  int64
}

func newPrefixReader(f *os.File, prefix int) (*prefixReader, error) {
	buf := make([]byte, prefix)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	size := int64(-1)
	if n < prefix {
		size = int64(n)
	}
	return &prefixReader{f: f, head: buf[:n], size: size}, nil
}

func (r *prefixReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.pos < int64(len(r.head)) {
		n := copy(p, r.head[r.pos:])
		r.pos += int64(n)
		return n, nil
	}
	if r.size >= 0 && r.pos >= r.size {
		return 0, io.EOF
	}
	n, err := r.f.ReadAt(p, r.pos)
	r.pos += int64(n)
	return n, err
}

func (r *prefixReader) Seek(offset int64, whence int) (int64, error) {
	var base int64
	switch whence {
	case io.SeekStart:
		base = 0
	case io.SeekCurrent:
		base = r.pos
	case io.SeekEnd:
		if r.size < 0 {
			st, err := r.f.Stat()
			if err != nil {
				return 0, err
			}
			r.size = st.Size()
		}
		base = r.size
	default:
		return 0, errors.New("meta: invalid whence")
	}
	next := base + offset
	if next < 0 {
		return 0, errors.New("meta: negative seek")
	}
	r.pos = next
	return next, nil
}

// Info is a photo's metadata, as words and numbers ready to show. A field
// the file doesn't have is empty or zero.
type Info struct {
	Camera string // "Apple iPhone 15 Pro"
	Lens   string
	// FocalLength in millimeters, and its 35 mm equivalent.
	FocalLength, FocalLength35 float64
	Aperture                   float64 // the f-number: 1.8 for ƒ/1.8
	Exposure                   string  // "1/120" or "2.5" (seconds)
	ISO                        uint32
	Bias                       string // exposure compensation in EV: "+2/3", "-1"; "" for none
	Flash                      Flash
	// Taken is when the photo was taken, in its time zone when Zoned.
	Taken time.Time
	Zoned bool
	// Lat and Lon are where it was taken, in degrees, when Located.
	Lat, Lon float64
	Located  bool
	// Profile names the color space the pixels are in: "Display P3",
	// "Adobe RGB (1998)".
	Profile string
}

// Flash is whether the flash fired, when the file says.
type Flash uint8

const (
	FlashUnknown Flash = iota
	FlashFired
	FlashNotFired
)

// Read reads the metadata of the photo at path. A file whose format holds
// no metadata, or none this reader knows, gives an empty Info.
func Read(path string) (Info, error) {
	f, err := os.Open(path)
	if err != nil {
		return Info{}, err
	}
	defer f.Close()
	r, err := newPrefixReader(f, headReadBytes)
	if err != nil {
		return Info{}, err
	}
	profile := colorProfile(r)
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return Info{}, err
	}
	ex, err := imagemeta.Decode(r)
	if err != nil {
		// No metadata is not an error the user can act on.
		return Info{Profile: profile}, nil
	}
	in := Info{
		Profile:       profile,
		Camera:        camera(ex.IFD0.Make, ex.IFD0.Model),
		Lens:          clean(ex.ExifIFD.LensModel),
		FocalLength:   float64(ex.ExifIFD.FocalLength),
		FocalLength35: float64(ex.ExifIFD.FocalLengthIn35mmFormat),
		Aperture:      float64(ex.ExifIFD.FNumber),
		Exposure:      exposure(ex.ExifIFD.ExposureTime),
		ISO:           ex.ExifIFD.ISOSpeedRatings,
		Bias:          bias(ex.ExifIFD.ExposureBias),
	}
	if in.Aperture == 0 {
		in.Aperture = float64(ex.ExifIFD.ApertureValue)
	}
	// A camera always writes whether its flash fired; 0 is "did not".
	if in.Camera != "" {
		in.Flash = FlashNotFired
		if ex.ExifIFD.Flash.Fired() {
			in.Flash = FlashFired
		}
	}
	if t := ex.ExifIFD.DateTimeOriginal; !t.IsZero() {
		in.Taken = t
		if loc := ex.ExifIFD.OffsetTimeOriginal; loc != nil {
			in.Taken, in.Zoned = t.In(loc), true
		}
	}
	if lat, lon := ex.GPS.Latitude(), ex.GPS.Longitude(); (lat != 0 || lon != 0) && !math.IsNaN(lat) && !math.IsNaN(lon) {
		in.Lat, in.Lon, in.Located = lat, lon, true
	}
	return in, nil
}

// camera joins a camera's make and model, leaving out the make where the
// model repeats it ("Canon Canon EOS R5" is "Canon EOS R5").
func camera(make, model string) string {
	make, model = clean(make), clean(model)
	switch {
	case model == "":
		return make
	case make == "" || strings.HasPrefix(strings.ToLower(model), strings.ToLower(firstWord(make))):
		return model
	}
	return make + " " + model
}

func firstWord(s string) string {
	if i := strings.IndexByte(s, ' '); i > 0 {
		return s[:i]
	}
	return s
}

// exposure writes an exposure time as photographers do: a fraction of a
// second below one, else seconds.
func exposure(t meta.ExposureTime) string {
	s := float64(t)
	switch {
	case s <= 0:
		return ""
	case s < 0.3:
		return "1/" + strconv.Itoa(int(math.Round(1/s)))
	}
	return strconv.FormatFloat(math.Round(s*10)/10, 'f', -1, 64)
}

// bias writes an exposure compensation in EV as the camera set it, a
// signed fraction in its lowest terms: "+2/3", "-1"; "" for none.
func bias(b meta.ExposureBias) string {
	n, d, ok := strings.Cut(b.String(), "/")
	num, err1 := strconv.Atoi(n)
	den, err2 := strconv.Atoi(d)
	if !ok || err1 != nil || err2 != nil || num == 0 || den == 0 {
		return ""
	}
	g := gcd(abs(num), den)
	num, den = num/g, den/g
	s := strconv.Itoa(num)
	if num > 0 {
		s = "+" + s
	}
	if den != 1 {
		s += "/" + strconv.Itoa(den)
	}
	return s
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// Coordinates writes a place as degrees with their hemispheres:
// "37.7749° N, 122.4194° W".
func Coordinates(lat, lon float64) string {
	ns, ew := "N", "E"
	if lat < 0 {
		ns, lat = "S", -lat
	}
	if lon < 0 {
		ew, lon = "W", -lon
	}
	return fmt.Sprintf("%.4f° %s, %.4f° %s", lat, ns, lon, ew)
}
