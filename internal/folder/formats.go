package folder

import (
	"path/filepath"
	"strings"
)

// Supported says whether a file's name says it is a picture this
// platform's decoders show.
func Supported(name string) bool {
	return extensions[ext(name)]
}

// IsVideo says whether a file's name says it is a camera's clip: the kinds
// an import copies as video, on every platform.
func IsVideo(name string) bool {
	return videos[ext(name)]
}

// IsClip says whether a folder lists a file of this name as a clip: every
// IsVideo kind on macOS, which plays those AVFoundation can and says it
// can't play the rest; none elsewhere.
func IsClip(name string) bool {
	return listsClips && IsVideo(name)
}

// Listed says whether a folder lists a file of this name: a picture or a clip.
func Listed(name string) bool {
	return Supported(name) || IsClip(name)
}

func ext(name string) string {
	return strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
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

// ListedExtensions returns the extensions Listed takes, without dots: the
// pictures', and the clips' where a folder lists clips. File › Open offers
// them.
func ListedExtensions() []string {
	out := Extensions()
	if listsClips {
		for ext := range videos {
			out = append(out, ext)
		}
	}
	return out
}

// ListsClips says whether a folder lists clips on this platform.
func ListsClips() bool { return listsClips }

// videos are the clips cameras write: MP4 and QuickTime (mp4, mov, m4v),
// AVCHD (mts, m2ts), AVI, MXF and Canon's Cinema RAW Light (crm).
var videos = set([]string{"mp4", "mov", "m4v", "mts", "m2ts", "avi", "mxf", "crm"})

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
