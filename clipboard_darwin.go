package main

import (
	"path/filepath"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
)

// pasteTypes are the system's types of the formats apps paste as images.
var pasteTypes = map[string]string{
	"jpg": "public.jpeg", "jpeg": "public.jpeg", "jpe": "public.jpeg", "png": "public.png",
	"gif": "com.compuserve.gif", "webp": "org.webmproject.webp", "heic": "public.heic",
	"heif": "public.heif", "hif": "public.heif", "avif": "public.avif", "tif": "public.tiff",
	"tiff": "public.tiff", "bmp": "com.microsoft.bmp",
}

// copyToClipboard puts the photo at path, whose bytes are data, on the
// clipboard as the file, which Finder pastes as a copy and chat apps as an
// attachment, and as an image of its own type where apps paste one.
func copyToClipboard(cx *core.Scope, path string, data []byte) {
	reps := []core.ClipboardRepresentation{{Type: "public.file-url", Data: []byte(fileURL(path))}}
	if t, ok := pasteTypes[strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))]; ok {
		reps = append(reps, core.ClipboardRepresentation{Type: t, Data: data})
	}
	cx.WriteClipboardItems([]core.ClipboardItem{{Representations: reps}})
}
