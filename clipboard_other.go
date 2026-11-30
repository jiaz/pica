//go:build !darwin

package main

import (
	"path/filepath"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
)

// copyToClipboard puts the photo at path, whose bytes are data, on the
// clipboard as an image, in the formats the platform's clipboard takes.
func copyToClipboard(cx *core.Scope, path string, data []byte) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg", ".jpe", ".jfif", ".png", ".gif", ".webp":
		cx.SetClipboardImage(data)
	}
}
