//go:build darwin

package cardwatch

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jiaz/pica/internal/fakecard"
)

// TestMain lets the fake cards, attached hidden from Finder, be cards.
func TestMain(m *testing.M) {
	HiddenCards = true
	os.Exit(m.Run())
}

var dissenterPIDRE = regexp.MustCompile(`(?i)dissented\s+by\s+pid\s+(\d+)`)

// dissenterPID extracts the PID reported by diskutil ("Unmount was
// dissented by PID 12345 (…)") from an eject error, if present.
func dissenterPID(err error) (int, bool) {
	if err == nil {
		return 0, false
	}
	m := dissenterPIDRE.FindStringSubmatch(err.Error())
	if len(m) < 2 {
		return 0, false
	}
	pid, convErr := strconv.Atoi(m[1])
	if convErr != nil {
		return 0, false
	}
	return pid, true
}

// ejectEventually retries eject while another process briefly holds the
// volume busy (for example a running Pica app or Spotlight scanning the
// freshly mounted fake card). It stops immediately if eject succeeds,
// returns a non-ErrBusy error, or reports that selfPID itself dissented.
func ejectEventually(eject func() error, selfPID int, timeout, interval time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		err := eject()
		if err == nil || !errors.Is(err, ErrBusy) {
			return err
		}
		if pid, ok := dissenterPID(err); ok && pid == selfPID {
			return err
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return err
		}
		if interval < remaining {
			remaining = interval
		}
		time.Sleep(remaining)
	}
}

// fakeCard builds and attaches a card image with scripts/fake-card.sh,
// hidden from Finder, and returns its mount point, detached when the test
// ends. It skips the test when this Mac can't attach disk images.
func fakeCard(t *testing.T) string {
	t.Helper()
	image := filepath.Join(t.TempDir(), "card.dmg")
	fakecard.Create(t, image, "-c", "0")
	return fakecard.Attach(t, image)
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
	if !card.Hidden {
		t.Fatalf("card = %+v, want it hidden from Finder, as attached", card)
	}
	// The Pica a user runs leaves HiddenCards off: a card a test attached is
	// a volume to it, not a card.
	listed, err := list(false)
	if err != nil {
		t.Fatal(err)
	}
	if vol, ok := find(listed); !ok || vol.Card || !vol.Hidden {
		t.Fatalf("without HiddenCards, the card lists as %+v (listed %v), want a hidden volume that is no card", vol, ok)
	}

	held, err := os.Open(filepath.Join(mnt, "DCIM"))
	if err != nil {
		t.Fatal(err)
	}
	if err := Eject(mnt); !errors.Is(err, ErrBusy) {
		held.Close()
		t.Fatalf("Eject with a folder open on it = %v, want ErrBusy", err)
	}
	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
	if err := ejectEventually(func() error { return Eject(mnt) }, os.Getpid(), 10*time.Second, 200*time.Millisecond); err != nil {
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

func TestDissenterPID(t *testing.T) {
	for _, tc := range []struct {
		name    string
		err     error
		wantPID int
		wantOK  bool
	}{
		{
			name:    "nil",
			err:     nil,
			wantPID: 0,
			wantOK:  false,
		},
		{
			name: "multiline diskutil dissent",
			err: fmt.Errorf("%w: %s", ErrBusy,
				"Unmount of disk8 failed: at least one volume could not be unmounted\n"+
					"Unmount was dissented by PID 43210 (/Applications/Pica Preview.app/Contents/MacOS/Pica Preview)"),
			wantPID: 43210,
			wantOK:  true,
		},
		{
			name:    "kernel dissent",
			err:     fmt.Errorf("%w: Volume UNTITLED on disk8s1 failed to unmount: dissented by PID 0 (kernel)", ErrBusy),
			wantPID: 0,
			wantOK:  true,
		},
		{
			name:    "busy without pid",
			err:     fmt.Errorf("%w: Unmount of disk4 failed: at least one volume could not be unmounted", ErrBusy),
			wantPID: 0,
			wantOK:  false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pid, ok := dissenterPID(tc.err)
			if pid != tc.wantPID || ok != tc.wantOK {
				t.Fatalf("dissenterPID(%v) = (%d, %v), want (%d, %v)", tc.err, pid, ok, tc.wantPID, tc.wantOK)
			}
		})
	}
}

func TestEjectEventually(t *testing.T) {
	const selfPID = 12345
	externalBusy := fmt.Errorf("%w: Unmount was dissented by PID %d (/Applications/Pica Preview.app)", ErrBusy, selfPID+1)
	selfBusy := fmt.Errorf("%w: Unmount was dissented by PID %d (cardwatch.test)", ErrBusy, selfPID)
	unattributedBusy := fmt.Errorf("%w: Resource busy", ErrBusy)

	t.Run("succeeds immediately", func(t *testing.T) {
		calls := 0
		err := ejectEventually(func() error {
			calls++
			return nil
		}, selfPID, 50*time.Millisecond, 5*time.Millisecond)
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		if calls != 1 {
			t.Fatalf("calls = %d, want 1", calls)
		}
	})

	t.Run("retries external dissenter until clear", func(t *testing.T) {
		calls := 0
		err := ejectEventually(func() error {
			calls++
			if calls < 3 {
				return externalBusy
			}
			return nil
		}, selfPID, 200*time.Millisecond, 5*time.Millisecond)
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		if calls != 3 {
			t.Fatalf("calls = %d, want 3", calls)
		}
	})

	t.Run("retries unattributed busy until clear", func(t *testing.T) {
		calls := 0
		err := ejectEventually(func() error {
			calls++
			if calls < 2 {
				return unattributedBusy
			}
			return nil
		}, selfPID, 200*time.Millisecond, 5*time.Millisecond)
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		if calls != 2 {
			t.Fatalf("calls = %d, want 2", calls)
		}
	})

	t.Run("does not retry self dissenter", func(t *testing.T) {
		calls := 0
		err := ejectEventually(func() error {
			calls++
			return selfBusy
		}, selfPID, 200*time.Millisecond, 5*time.Millisecond)
		if !errors.Is(err, ErrBusy) {
			t.Fatalf("err = %v, want ErrBusy", err)
		}
		if calls != 1 {
			t.Fatalf("calls = %d, want 1 (must not retry self dissenter)", calls)
		}
	})

	t.Run("does not retry non-busy error", func(t *testing.T) {
		calls := 0
		err := ejectEventually(func() error {
			calls++
			return fmt.Errorf("%w: Unable to find disk", ErrGone)
		}, selfPID, 200*time.Millisecond, 5*time.Millisecond)
		if !errors.Is(err, ErrGone) {
			t.Fatalf("err = %v, want ErrGone", err)
		}
		if calls != 1 {
			t.Fatalf("calls = %d, want 1", calls)
		}
	})

	t.Run("returns busy on timeout", func(t *testing.T) {
		calls := 0
		err := ejectEventually(func() error {
			calls++
			return externalBusy
		}, selfPID, 30*time.Millisecond, 5*time.Millisecond)
		if !errors.Is(err, ErrBusy) {
			t.Fatalf("err = %v, want ErrBusy", err)
		}
		if calls < 2 {
			t.Fatalf("calls = %d, want at least 2 attempts before timeout", calls)
		}
	})
}
