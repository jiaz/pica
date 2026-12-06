//go:build !darwin

package thumbcache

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
