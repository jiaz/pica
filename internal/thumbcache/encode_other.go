//go:build !darwin

package thumbcache

import "time"

func encodeThumbFromBytes(data []byte, _ int) ([]byte, error) {
	return data, nil
}

func encodeEmbeddedThumbFromFile(_ string, _ int) ([]byte, int, error) {
	return nil, 0, ErrUseOriginal
}

func encodeThumbFromFileData(_ string, _ int) ([]byte, int, error) {
	return nil, 0, ErrUseOriginal
}

func encodeThumbFromFile(_ string, _ int, _ bool) ([]byte, int, error) {
	return nil, 0, ErrUseOriginal
}

// clipFrame reads no clips here: Pica plays them only on macOS.
func clipFrame(_ string, _ int) ([]byte, time.Duration, error) {
	return nil, 0, ErrNoFrame
}
