//go:build !darwin

package thumbcache

func encodeThumbFromBytes(data []byte, _ int) ([]byte, error) {
	return data, nil
}

func encodeThumbFromFile(_ string, _ int, _ bool) ([]byte, int, error) {
	return nil, 0, ErrUseOriginal
}
