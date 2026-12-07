//go:build darwin

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/fakecard"
)

// TestBusyCardIsDetachedOnMac attaches a card (internal/fakecard) in a
// subtest and keeps its volume busy, a folder on it open in this process
// and a process working in it, where a plain detach fails. When the subtest
// ends, its cleanup still leaves the image detached and the volume
// unmounted. The card tests run with -target macos, apart from the headless
// tests: a card's disk work beside them upsets their timing on CI.
func TestBusyCardIsDetachedOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("attaches disk images: -target macos")
	}
	image := filepath.Join(t.TempDir(), "card.dmg")
	fakecard.Create(t, image, "-n", "BUSYCARD", "-c", "0", "-s", "8m")
	var mnt string
	var held *os.File
	worker := exec.Command("/bin/sleep", "60")
	defer func() {
		if held != nil {
			held.Close()
		}
		if worker.Process != nil {
			worker.Process.Kill()
			worker.Wait()
		}
	}()
	t.Run("attached", func(t *testing.T) {
		mnt = fakecard.Attach(t, image)
		var err error
		if held, err = os.Open(filepath.Join(mnt, "DCIM")); err != nil {
			t.Fatal(err)
		}
		worker.Dir = mnt
		if err := worker.Start(); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("hdiutil", "detach", mnt).CombinedOutput(); err == nil {
			t.Fatalf("a plain detach of the busy card worked: %s", out)
		}
	})
	if mnt == "" {
		t.Skip("no card attached")
	}
	if attached, err := fakecard.Attached(image); err != nil || attached {
		t.Fatalf("once its test ended the busy card's image is attached: %v (%v)", attached, err)
	}
	if fakecard.Mounted(mnt) {
		t.Fatalf("once its test ended the busy card is still mounted at %s", mnt)
	}
	if err := fakecard.Detach(fakecard.Script(t), image); err != nil {
		t.Fatalf("detaching a card already detached = %v, want nothing done", err)
	}
}

// TestCardLeftAttachedIsAnErrorOnMac detaches a card with a detach that
// does nothing and sees fakecard.Detach say the image is still attached, as
// a test's cleanup then fails the test.
func TestCardLeftAttachedIsAnErrorOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("attaches disk images: -target macos")
	}
	image := filepath.Join(t.TempDir(), "card.dmg")
	fakecard.Create(t, image, "-n", "LEFTCARD", "-c", "0", "-s", "8m")
	fakecard.Attach(t, image)
	noop := filepath.Join(t.TempDir(), "noop.sh")
	if err := os.WriteFile(noop, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	err := fakecard.Detach(noop, image)
	if err == nil || !strings.Contains(err.Error(), "still attached") {
		t.Fatalf("Detach with a detach that does nothing = %v, want the image still attached", err)
	}
}
