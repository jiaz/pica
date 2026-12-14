package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/project"
)

func TestFileTypesDeclareMIMEForLinux(t *testing.T) {
	cfg, err := project.Load(filetypesProjectDir(t))
	if err != nil {
		t.Fatalf("load nsgo.yaml: %v", err)
	}
	if len(cfg.FileTypes) == 0 {
		t.Fatal("nsgo.yaml declares no file_types")
	}
	for _, ft := range cfg.FileTypes {
		if ft.On("linux") && !strings.HasPrefix(ft.ID, cfg.ID+".") && len(ft.MIME) == 0 {
			t.Errorf("imported file_types entry %q (%s) has no mime types; Linux builds require mime for extensions outside NSGo's built-in table", ft.Name, ft.ID)
		}
	}
}

// filetypesProjectDir locates the repository root holding nsgo.yaml without
// assuming the test's working directory is the repo (under -target macos the
// test binary runs inside Pica.app/Contents/MacOS).
func filetypesProjectDir(t *testing.T) string {
	t.Helper()
	if _, file, _, ok := runtime.Caller(0); ok && filepath.IsAbs(file) {
		dir := filepath.Dir(file)
		if _, err := os.Stat(filepath.Join(dir, "nsgo.yaml")); err == nil || !errors.Is(err, os.ErrNotExist) {
			return dir
		}
	}
	if _, err := os.Stat("nsgo.yaml"); err == nil || !errors.Is(err, os.ErrNotExist) {
		return "."
	}
	if nsgotest.Target() != "" {
		t.Skip("nsgo.yaml is not accessible from the packaged target test binary")
	}
	return "."
}
