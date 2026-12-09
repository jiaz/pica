package folder

import (
	"slices"
	"testing"
)

func TestClipsAreListedBesidePicturesInFinderOrder(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "IMG_10.MOV", "IMG_2.jpg", "IMG_3.mp4", "clip.m4v", "clip.MTS", "notes.txt", "song.m4a")
	f, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"clip.m4v", "clip.MTS", "IMG_2.jpg", "IMG_3.mp4", "IMG_10.MOV"}; !slices.Equal(f.Names, want) {
		t.Fatalf("Names = %q, want %q", f.Names, want)
	}
	// Every kind an import copies as video, played or not.
	for _, name := range []string{"a.mp4", "b.MOV", "c.Mp4", "d.m4v", "e.MTS", "f.m2ts", "g.avi", "h.MXF", "i.crm"} {
		if !IsClip(name) || Supported(name) || !Listed(name) {
			t.Errorf("%q: IsClip %v, Supported %v, Listed %v; want a clip, not a picture", name, IsClip(name), Supported(name), Listed(name))
		}
	}
	for _, name := range []string{"a.jpg", "b.m4a", "c.mkv", "d.webm", "e.3gp"} {
		if IsClip(name) || IsVideo(name) {
			t.Errorf("IsClip(%q) = %v, IsVideo = %v; want neither", name, IsClip(name), IsVideo(name))
		}
	}
	// A folder holding only clips opens.
	only := t.TempDir()
	write(t, only, "b.mov", "a.mp4")
	f, i, err := Open(only)
	if err != nil || i != 0 || !slices.Equal(f.Names, []string{"a.mp4", "b.mov"}) {
		t.Fatalf("Open(clips only) = %q at %d, %v", f.Names, i, err)
	}
}
