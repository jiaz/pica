//go:build darwin

// Package fakecard builds and attaches, for tests, the camera cards
// scripts/fake-card.sh makes: disk images attached hidden from Finder. It
// leaves none attached: a card left over shows in this Mac's Pica as a
// card, and makes the next test's card mount as UNTITLED 1. A test whose
// card is still attached at its end fails.
package fakecard

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// Script finds scripts/fake-card.sh from the working folder up: a test
// runs in its package's folder headless, and inside the test app's bundle
// under .nsgo with -target.
func Script(t testing.TB) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		p := filepath.Join(dir, "scripts", "fake-card.sh")
		if _, err := os.Stat(p); err == nil {
			return p
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no scripts/fake-card.sh above the test's folder")
		}
		dir = parent
	}
}

// Create builds image with the script's create command and its options,
// args; t skips where disk images can't be built.
func Create(t testing.TB, image string, args ...string) {
	t.Helper()
	args = append(append([]string{"create"}, args...), image)
	if out, err := exec.Command(Script(t), args...).CombinedOutput(); err != nil {
		t.Skipf("cannot build a card image: %v\n%s", err, out)
	}
}

// Attach attaches image hidden from Finder and returns its mount point; t
// skips where it can't be attached. When t ends, Detach detaches it, and t
// fails if it is still attached.
func Attach(t testing.TB, image string) string {
	t.Helper()
	script := Script(t)
	out, err := exec.Command(script, "attach", image).Output()
	mnt := strings.TrimSpace(string(out))
	if err != nil || mnt == "" {
		t.Skipf("cannot attach a card image: %v", err)
	}
	t.Cleanup(func() {
		if err := Detach(script, image); err != nil {
			t.Error(err)
		}
	})
	return mnt
}

// Detach detaches image with script's detach command, which tries again
// while the card's volume is busy and then forces it, and returns an error
// when image is still attached after it. An image already detached (a card
// the test ejected) is left as it is.
func Detach(script, image string) error {
	out, err := exec.Command(script, "detach", image).CombinedOutput()
	attached, aerr := Attached(image)
	switch {
	case aerr != nil:
		return aerr
	case attached:
		return fmt.Errorf("card image %s is still attached after its detach (%v): %s", image, err, bytes.TrimSpace(out))
	case err != nil:
		return fmt.Errorf("detaching card image %s: %v: %s", image, err, bytes.TrimSpace(out))
	}
	return nil
}

// Attached reports whether hdiutil lists image as attached, by its path
// as given, made absolute or with its symbolic links resolved.
func Attached(image string) (bool, error) {
	out, err := exec.Command("hdiutil", "info").Output()
	if err != nil {
		return false, fmt.Errorf("listing attached images: %v", err)
	}
	paths := []string{image}
	if abs, err := filepath.Abs(image); err == nil {
		paths = append(paths, abs)
	}
	if real, err := filepath.EvalSymlinks(image); err == nil {
		paths = append(paths, real)
	}
	lines := bufio.NewScanner(bytes.NewReader(out))
	for lines.Scan() {
		key, value, ok := strings.Cut(lines.Text(), ":")
		if !ok || strings.TrimSpace(key) != "image-path" {
			continue
		}
		value = strings.TrimSpace(value)
		for _, p := range paths {
			if value == p {
				return true, nil
			}
		}
	}
	return false, lines.Err()
}

// Mounted reports whether dir is a mount point.
func Mounted(dir string) bool {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return false
	}
	var on []byte
	for _, c := range st.Mntonname {
		if c == 0 {
			break
		}
		on = append(on, byte(c))
	}
	return string(on) == filepath.Clean(dir)
}
