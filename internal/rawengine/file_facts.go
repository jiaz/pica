package rawengine

import (
	"bytes"
	"errors"
	"unsafe"
)

// Exif is a photo's EXIF as libpica_raw reads it (RAWmakase's camera EXIF,
// with a RAW header's lens and ISO where the EXIF lacks them). A field the
// file doesn't have is empty or zero.
type Exif struct {
	Make, Model, Lens string
	// FocalLength in millimeters, and its 35 mm equivalent.
	FocalLength, FocalLength35 float64
	Aperture                   float64 // the f-number
	ExposureTime               float64 // seconds
	ISO                        uint32
	// BiasNum/BiasDen is the exposure compensation in EV, as written.
	BiasNum, BiasDen int32
	// Flash is the Flash tag's value, when HasFlash.
	Flash    uint16
	HasFlash bool
	// Taken is DateTimeOriginal with SubSecTimeOriginal's fraction of a
	// second when it has one ("2024:05:01 14:03:22.517"), and Offset its
	// OffsetTimeOriginal ("+09:00").
	Taken, Offset string
	// Lat and Lon are degrees, when Located.
	Lat, Lon float64
	Located  bool
}

// cExif mirrors PicaExif in native/pica-raw-ffi/src/file_facts.rs.
type cExif struct {
	FocalLength   float64
	FocalLength35 float64
	Aperture      float64
	ExposureTime  float64
	Latitude      float64
	Longitude     float64
	ISO           uint32
	BiasNum       int32
	BiasDen       int32
	Flash         uint16
	HasFlash      uint8
	Located       uint8
	Make          [64]byte
	Model         [64]byte
	Lens          [128]byte
	Taken         [32]byte
	Offset        [16]byte
}

// cPreview mirrors PicaPreview in native/pica-raw-ffi/src/file_facts.rs.
type cPreview struct {
	Ptr         *byte
	Len         uintptr
	Cap         uintptr
	Orientation uint16
	Largest     uint8
	_pad        [5]byte
}

// ErrNoFacts says a file holds nothing libpica_raw reads: no EXIF, or no
// preview it can read without the RAW's sensor data.
var ErrNoFacts = errors.New("rawengine: nothing to read in the file")

func text(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}

func factsLib() (*ffiFuncs, error) {
	f, err := loadNativeLib()
	if err != nil {
		return nil, err
	}
	if !f.hasFileFactsAPI {
		return nil, ErrUnavailable
	}
	return f, nil
}

// FileFactsError says why ReadExif and ReadEmbeddedPreview can't read
// anything: the library isn't found or loaded, or predates them (ABI 5).
func FileFactsError() error {
	_, err := factsLib()
	return err
}

// ReadExif reads the camera EXIF of the photo at path, reading only the parts
// of the file it is in; ErrNoFacts when it has none that can be read.
func ReadExif(path string) (Exif, error) {
	f, err := factsLib()
	if err != nil {
		return Exif{}, err
	}
	var c cExif
	switch rc := f.photoExif(path, &c); rc {
	case 0:
	case 1:
		return Exif{}, ErrNoFacts
	default:
		return Exif{}, errors.New("rawengine: " + f.errString())
	}
	return Exif{
		Make:          text(c.Make[:]),
		Model:         text(c.Model[:]),
		Lens:          text(c.Lens[:]),
		FocalLength:   c.FocalLength,
		FocalLength35: c.FocalLength35,
		Aperture:      c.Aperture,
		ExposureTime:  c.ExposureTime,
		ISO:           c.ISO,
		BiasNum:       c.BiasNum,
		BiasDen:       c.BiasDen,
		Flash:         c.Flash,
		HasFlash:      c.HasFlash != 0,
		Taken:         text(c.Taken[:]),
		Offset:        text(c.Offset[:]),
		Lat:           c.Latitude,
		Lon:           c.Longitude,
		Located:       c.Located != 0,
	}, nil
}

// EmbeddedPreview is a preview a camera embedded in a RAW: a JPEG or a JPEG
// XL, stored as the sensor saw it.
type EmbeddedPreview struct {
	Data []byte
	// Orientation is the RAW's, as an EXIF orientation (1 to 8); 0 when
	// unknown.
	Orientation uint16
	// Largest says it is the largest preview in the file.
	Largest bool
}

// ReadEmbeddedPreview reads a preview embedded in the RAW at path without
// its sensor data: the largest when minSide is 0, else the smallest whose
// long side still reaches minSide pixels and has the largest's shape, else
// the largest. ErrNoFacts when the file can't be read that way: not a RAW,
// a format RAWmakase reads only whole, or no preview found.
func ReadEmbeddedPreview(path string, minSide int) (EmbeddedPreview, error) {
	f, err := factsLib()
	if err != nil {
		return EmbeddedPreview{}, err
	}
	var c cPreview
	switch rc := f.embeddedPreview(path, uint32(max(minSide, 0)), &c); rc {
	case 0:
	case 1:
		return EmbeddedPreview{}, ErrNoFacts
	default:
		return EmbeddedPreview{}, errors.New("rawengine: " + f.errString())
	}
	defer f.previewFree(&c)
	var data []byte
	if c.Ptr != nil && c.Len > 0 {
		data = bytes.Clone(unsafe.Slice(c.Ptr, c.Len))
	}
	return EmbeddedPreview{Data: data, Orientation: c.Orientation, Largest: c.Largest != 0}, nil
}
