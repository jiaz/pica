package rendercache

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

// FileDigest is the SHA-256 of the file at path, for Env.Engine.
func FileDigest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// TreeStamp stamps the files under roots by their paths, sizes and
// modification times, for Env.Adobe and Env.Data: adding, removing or
// replacing a file changes it. A root that is missing stamps as missing, so
// one appearing later changes it too.
func TreeStamp(roots ...string) string {
	h := sha256.New()
	io.WriteString(h, "tree/1\x00")
	for _, root := range roots {
		fmt.Fprintf(h, "root\x00%s\x00", root)
		if st, err := os.Stat(root); err != nil || !st.IsDir() {
			io.WriteString(h, "missing\x00")
			continue
		}
		var lines []string
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || d.Name() == ".DS_Store" {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			lines = append(lines, fmt.Sprintf("%s\x00%d\x00%d\x00", filepath.ToSlash(rel), info.Size(), info.ModTime().UnixNano()))
			return nil
		})
		sort.Strings(lines)
		for _, l := range lines {
			io.WriteString(h, l)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}
