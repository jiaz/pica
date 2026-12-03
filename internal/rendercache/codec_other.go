//go:build !darwin

package rendercache

import "image"

// Encode is macOS only; elsewhere the cache is left unused.
func Encode(*image.RGBA, float64) ([]byte, error) { return nil, ErrUnsupported }

// DecodeFit is macOS only; elsewhere the cache is left unused.
func DecodeFit([]byte, int) (*image.RGBA, error) { return nil, ErrUnsupported }
