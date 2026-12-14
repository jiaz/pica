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

// notOffered are the clips a folder lists that nsgo.yaml leaves out of Open
// With. LaunchServices makes the only app that names a type its default, at
// any rank, and QuickTime Player names none of these (it claims public.movie),
// so declaring them would make Pica their default app.
var notOffered = map[string]bool{"mts": true, "m2ts": true, "mxf": true, "crm": true}

// TestManifestOffersTheClipsAFolderLists keeps nsgo.yaml's clip file types,
// which Finder's Open With offers Pica for, the kinds a folder lists as clips
// other than notOffered: on macOS only, as a viewer of a type Pica imports
// rather than owns, so Pica never becomes a clip's default app.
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
			if notOffered[ext] {
				t.Errorf("%s offers Pica for %q, which would make Pica its default app", f.Name, ext)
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
	var want []string
	for ext := range videos {
		if !notOffered[ext] {
			want = append(want, ext)
		}
	}
	slices.Sort(want)
	if got := slices.Sorted(maps.Keys(offered)); !slices.Equal(got, want) {
		t.Errorf("nsgo.yaml offers Pica for the clips %v; want %v (a folder's clips but %v)", got, want, slices.Sorted(maps.Keys(notOffered)))
	}
	for ext := range notOffered {
		if !videos[ext] {
			t.Errorf("notOffered names %q, which a folder doesn't list as a clip", ext)
		}
	}
}
