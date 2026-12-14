package folder

import (
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/project"
)

// TestManifestOffersTheClipsAFolderLists keeps nsgo.yaml's clip file types,
// which Finder's Open With offers Pica for, the kinds a folder lists as clips:
// on macOS only, as a viewer of a type Pica imports rather than owns, so
// Pica never becomes a clip's default app.
func TestManifestOffersTheClipsAFolderLists(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..", "..")
	if _, err := os.Stat(filepath.Join(root, "nsgo.yaml")); err != nil {
		t.Skipf("nsgo.yaml is out of reach of a packaged test: %v", err)
	}
	cfg, err := project.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	offered := map[string]bool{}
	for _, f := range cfg.FileTypes {
		if !slices.ContainsFunc(f.Extensions, func(ext string) bool { return videos[ext] }) {
			continue
		}
		for _, ext := range f.Extensions {
			if !videos[ext] {
				t.Errorf("%s lists %q beside clips, which a folder doesn't list as one", f.Name, ext)
			}
			offered[ext] = true
		}
		if !slices.Equal(f.Platforms, []string{"macos"}) {
			t.Errorf("%s registers on %v; only macOS lists clips", f.Name, f.Platforms)
		}
		if f.Role != "viewer" {
			t.Errorf("%s has role %q, not viewer", f.Name, f.Role)
		}
		if strings.HasPrefix(f.ID, cfg.ID+".") {
			t.Errorf("%s declares Pica's own type %s, which would make Pica its default app", f.Name, f.ID)
		}
	}
	got, want := slices.Sorted(maps.Keys(offered)), slices.Sorted(maps.Keys(videos))
	if !slices.Equal(got, want) {
		t.Errorf("nsgo.yaml offers Pica for the clips %v; a folder lists %v", got, want)
	}
}
