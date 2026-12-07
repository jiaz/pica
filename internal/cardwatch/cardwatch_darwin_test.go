//go:build darwin

package cardwatch

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeCard builds and attaches a card image with scripts/fake-card.sh,
// hidden from Finder, and returns its mount point. It skips the test when
// this Mac can't attach disk images.
func fakeCard(t *testing.T) string {
	t.Helper()
	script, err := filepath.Abs("../../scripts/fake-card.sh")
	if err != nil {
		t.Fatal(err)
	}
	image := filepath.Join(t.TempDir(), "card.dmg")
	if out, err := exec.Command(script, "create", "-c", "0", image).CombinedOutput(); err != nil {
		t.Skipf("cannot build a card image: %v\n%s", err, out)
	}
	out, err := exec.Command(script, "attach", image).Output()
	mnt := strings.TrimSpace(string(out))
	if err != nil || mnt == "" {
		t.Skipf("cannot attach a card image: %v", err)
	}
	t.Cleanup(func() {
		if _, err := os.Stat(mnt); err == nil {
			_ = exec.Command(script, "detach", image).Run()
		}
	})
	return mnt
}

// TestWatchSeesACardComeAndGo attaches a card image and sees its mount, as
// a card, and its unmount after Eject, which fails first while a file on
// it is open.
func TestWatchSeesACardComeAndGo(t *testing.T) {
	reports := make(chan []Volume, 16)
	stop, err := Watch(func(vols []Volume) { reports <- vols })
	if err != nil {
		t.Fatal(err)
	}
	defer stop()

	select {
	case <-reports:
	case <-time.After(5 * time.Second):
		t.Fatal("no first report")
	}

	mnt := fakeCard(t)
	find := func(vols []Volume) (Volume, bool) {
		i := slices.IndexFunc(vols, func(v Volume) bool { return v.Path == mnt })
		if i < 0 {
			return Volume{}, false
		}
		return vols[i], true
	}
	waitFor := func(what string, ok func([]Volume) bool) []Volume {
		t.Helper()
		deadline := time.After(10 * time.Second)
		for {
			select {
			case vols := <-reports:
				if ok(vols) {
					return vols
				}
			case <-deadline:
				t.Fatalf("no report %s", what)
			}
		}
	}

	vols := waitFor("with the card", func(vols []Volume) bool { _, ok := find(vols); return ok })
	card, _ := find(vols)
	if !card.Card || card.FSType != "exfat" || !card.Local || card.ReadOnly || card.Name != filepath.Base(mnt) {
		t.Fatalf("card = %+v, want a local, writable exFAT card named %q", card, filepath.Base(mnt))
	}
	if card.Total < 30<<20 || card.Free == 0 || card.Free > card.Total {
		t.Fatalf("card size %d, free %d: want about 40 MB with room", card.Total, card.Free)
	}

	held, err := os.Open(filepath.Join(mnt, "DCIM"))
	if err != nil {
		t.Fatal(err)
	}
	if err := Eject(mnt); !errors.Is(err, ErrBusy) {
		held.Close()
		t.Fatalf("Eject with a folder open on it = %v, want ErrBusy", err)
	}
	held.Close()
	if err := Eject(mnt); err != nil {
		t.Fatalf("Eject = %v", err)
	}
	waitFor("without the card", func(vols []Volume) bool { _, ok := find(vols); return !ok })

	if err := Eject(mnt); !errors.Is(err, ErrGone) {
		t.Fatalf("Eject of a card that is gone = %v, want ErrGone", err)
	}
}

// TestWatchStops checks that stop returns and no report follows it.
func TestWatchStops(t *testing.T) {
	calls := make(chan struct{}, 4)
	stop, err := Watch(func([]Volume) { calls <- struct{}{} })
	if err != nil {
		t.Fatal(err)
	}
	<-calls
	done := make(chan struct{})
	go func() { stop(); stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("stop did not return")
	}
	select {
	case <-calls:
		t.Fatal("a report after stop")
	default:
	}
}
