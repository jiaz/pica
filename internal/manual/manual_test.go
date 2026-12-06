package manual

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRepoManualValidAndGeneratesSite(t *testing.T) {
	manualDir := filepath.Join("..", "..", "docs", "manual")
	if err := CheckDir(manualDir); err != nil {
		t.Fatalf("CheckDir(%s): %v", manualDir, err)
	}

	outDir := t.TempDir()
	if err := GenerateSite(manualDir, outDir); err != nil {
		t.Fatalf("GenerateSite: %v", err)
	}

	indexBytes, err := os.ReadFile(filepath.Join(outDir, "index.html"))
	if err != nil {
		t.Fatalf("read generated index.html: %v", err)
	}
	indexHTML := string(indexBytes)
	if !strings.Contains(indexHTML, "Pica User Manual") {
		t.Errorf("index.html missing title")
	}
	if !strings.Contains(indexHTML, "/manual/raw-and-lens-correction/") {
		t.Errorf("index.html missing rewritten chapter link")
	}

	rawHTML, err := os.ReadFile(filepath.Join(outDir, "raw-and-lens-correction", "index.html"))
	if err != nil {
		t.Fatalf("read raw-and-lens-correction/index.html: %v", err)
	}
	if !strings.Contains(string(rawHTML), `/manual/images/lens-distortion-alignment.webp`) {
		t.Errorf("raw chapter missing rewritten image path")
	}
}
