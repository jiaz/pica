package main

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/project"
)

func TestFileTypesDeclareMIMEForLinux(t *testing.T) {
	cfg, err := project.Load(".")
	if err != nil {
		t.Fatalf("load nsgo.yaml: %v", err)
	}
	if len(cfg.FileTypes) == 0 {
		t.Fatal("nsgo.yaml declares no file_types")
	}
	for _, ft := range cfg.FileTypes {
		if !strings.HasPrefix(ft.ID, cfg.ID+".") && len(ft.MIME) == 0 {
			t.Errorf("imported file_types entry %q (%s) has no mime types; Linux builds require mime for extensions outside NSGo's built-in table", ft.Name, ft.ID)
		}
	}
}
