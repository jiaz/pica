package folder

import (
	"path/filepath"
	"strings"
)

// Supported says whether a file's name says it is a picture this
// platform's decoders show.
func Supported(name string) bool {
	return extensions[strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))]
}

// Extensions returns the extensions Supported takes, without dots, for a
// file picker and the app's file types.
func Extensions() []string {
	out := make([]string, 0, len(extensions))
	for ext := range extensions {
		out = append(out, ext)
	}
	return out
}

// common are the formats NSGo decodes on every platform.
var common = []string{"jpg", "jpeg", "jpe", "jfif", "png", "apng", "gif", "webp", "svg", "svgz"}

func set(lists ...[]string) map[string]bool {
	m := map[string]bool{}
	for _, l := range lists {
		for _, ext := range l {
			m[ext] = true
		}
	}
	return m
}
