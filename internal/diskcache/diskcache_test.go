package diskcache

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func key(i int) string {
	const hex = "0123456789abcdef"
	k := make([]byte, 64)
	for j := range k {
		k[j] = hex[(i*7+j)%16]
	}
	return string(k)
}

func newStore(t *testing.T, max int64) *Store {
	t.Helper()
	return newStoreTo(t, max, 0.5)
}

// newStoreTo opens a store that reports each background prune, and waits
// for the one its first write starts, so tests prune when they choose.
func newStoreTo(t *testing.T, max int64, pruneTo float64) *Store {
	t.Helper()
	s := New(t.TempDir(), Options{Ext: ".bin", MaxBytes: max, PruneTo: pruneTo, TouchAfter: time.Hour})
	s.pruned = make(chan struct{}, 64)
	return s
}

func waitPrune(t *testing.T, s *Store) {
	t.Helper()
	select {
	case <-s.pruned:
	case <-time.After(5 * time.Second):
		t.Fatal("no background prune")
	}
}

// age sets a file's modification time back, as if written that long ago.
func age(t *testing.T, s *Store, k string, d time.Duration) {
	t.Helper()
	when := time.Now().Add(-d)
	if err := os.Chtimes(s.Path(k), when, when); err != nil {
		t.Fatal(err)
	}
}

func TestWriteThenRead(t *testing.T) {
	s := newStore(t, 1<<20)
	if _, err := s.Read(key(1)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Read of a missing key = %v, want fs.ErrNotExist", err)
	}
	if err := s.Write(key(1), []byte("one")); err != nil {
		t.Fatal(err)
	}
	got, err := s.Read(key(1))
	if err != nil || string(got) != "one" {
		t.Fatalf("Read = %q, %v; want \"one\"", got, err)
	}
	if want := filepath.Join(s.Dir(), key(1)[:2], key(1)+".bin"); s.Path(key(1)) != want {
		t.Fatalf("Path = %s, want %s", s.Path(key(1)), want)
	}
	// Replacing keeps one file with the new contents.
	if err := s.Write(key(1), []byte("uno")); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Read(key(1)); string(got) != "uno" {
		t.Fatalf("after replace Read = %q, want \"uno\"", got)
	}
	if st := s.Stats(); st.Files != 1 || st.Bytes != 3 {
		t.Fatalf("Stats = %+v, want 1 file of 3 bytes", st)
	}
	s.Remove(key(1))
	if _, err := s.Read(key(1)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Read after Remove = %v, want fs.ErrNotExist", err)
	}
}

func TestRejectsKeysThatAreNotHex(t *testing.T) {
	s := newStore(t, 1<<20)
	for _, k := range []string{"", "ab", "../../etc", "ABCDEF", "ab/cd", "zzzz"} {
		if err := s.Write(k, []byte("x")); !errors.Is(err, ErrBadKey) {
			t.Errorf("Write(%q) = %v, want ErrBadKey", k, err)
		}
		if _, err := s.Read(k); !errors.Is(err, ErrBadKey) {
			t.Errorf("Read(%q) = %v, want ErrBadKey", k, err)
		}
	}
}

func TestPruneRemovesLeastRecentlyUsedFirst(t *testing.T) {
	s := newStoreTo(t, 1<<20, 0.6)
	payload := bytes.Repeat([]byte("x"), 30)
	for i := range 4 {
		if err := s.Write(key(i), payload); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			waitPrune(t, s)
		}
		// key(0) is the oldest, key(3) the newest.
		age(t, s, key(i), time.Duration(10-i)*time.Hour)
	}
	// Reading key(0) makes it the most recently used.
	if _, err := s.Read(key(0)); err != nil {
		t.Fatal(err)
	}
	s.maxBytes.Store(100)
	s.Prune() // 120 bytes over a budget of 100: down to 60.
	have := func(k string) bool { _, err := os.Stat(s.Path(k)); return err == nil }
	if !have(key(0)) || !have(key(3)) || have(key(1)) || have(key(2)) {
		t.Fatalf("after prune have 0:%v 1:%v 2:%v 3:%v; want 0 and 3 kept",
			have(key(0)), have(key(1)), have(key(2)), have(key(3)))
	}
	if st := s.Stats(); st.Bytes != 60 {
		t.Fatalf("Stats.Bytes = %d, want 60", st.Bytes)
	}
}

func TestReadRefreshesOnlyOldEntries(t *testing.T) {
	s := newStore(t, 1<<20)
	if err := s.Write(key(1), []byte("x")); err != nil {
		t.Fatal(err)
	}
	age(t, s, key(1), 10*time.Minute)
	before, _ := os.Stat(s.Path(key(1)))
	_, _ = s.Read(key(1))
	after, _ := os.Stat(s.Path(key(1)))
	if !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("a read refreshed an entry younger than TouchAfter")
	}
	age(t, s, key(1), 2*time.Hour)
	_, _ = s.Read(key(1))
	after, _ = os.Stat(s.Path(key(1)))
	if time.Since(after.ModTime()) > time.Minute {
		t.Fatal("a read left an entry older than TouchAfter unrefreshed")
	}
}

func TestWriteOverBudgetPrunesInBackground(t *testing.T) {
	s := newStoreTo(t, 50, 0.9)
	payload := bytes.Repeat([]byte("x"), 30)
	if err := s.Write(key(1), payload); err != nil {
		t.Fatal(err)
	}
	waitPrune(t, s) // the first write measures the cache
	age(t, s, key(1), time.Hour)
	if err := s.Write(key(2), payload); err != nil {
		t.Fatal(err)
	}
	waitPrune(t, s) // 60 bytes over a budget of 50: down to 45
	if _, err := os.Stat(s.Path(key(1))); err == nil {
		t.Fatal("the older entry survived a prune over budget")
	}
	if _, err := os.Stat(s.Path(key(2))); err != nil {
		t.Fatal("the newer entry was pruned")
	}
}

func TestPruneRemovesStaleTemporaryFiles(t *testing.T) {
	s := newStore(t, 1<<20)
	if err := s.Write(key(1), []byte("x")); err != nil {
		t.Fatal(err)
	}
	shard := filepath.Dir(s.Path(key(1)))
	stale := filepath.Join(shard, tempPrefix+"old")
	fresh := filepath.Join(shard, tempPrefix+"new")
	for _, p := range []string{stale, fresh} {
		if err := os.WriteFile(p, []byte("partial"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-2 * staleTemp)
	_ = os.Chtimes(stale, old, old)
	s.Prune()
	if _, err := os.Stat(stale); err == nil {
		t.Fatal("a stale temporary file survived a prune")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal("a prune removed a file still being written")
	}
	if st := s.Stats(); st.Files != 1 {
		t.Fatalf("Stats counted temporary files: %+v", st)
	}
}

func TestClearEmptiesAtOnce(t *testing.T) {
	s := newStore(t, 1<<20)
	for i := range 3 {
		_ = s.Write(key(i), []byte("abc"))
	}
	done := make(chan [2]int64, 1)
	s.Clear(func(files int, bytes int64) { done <- [2]int64{int64(files), bytes} })
	if _, err := s.Read(key(0)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Read right after Clear = %v, want a miss", err)
	}
	if got := <-done; got != [2]int64{3, 9} {
		t.Fatalf("Clear removed %v, want 3 files of 9 bytes", got)
	}
	if err := s.Write(key(5), []byte("new")); err != nil {
		t.Fatalf("Write after Clear: %v", err)
	}
}

func TestLoweringTheBudgetPrunes(t *testing.T) {
	s := newStore(t, 1<<20)
	for i := range 4 {
		_ = s.Write(key(i), bytes.Repeat([]byte("x"), 30))
		if i == 0 {
			waitPrune(t, s)
		}
		age(t, s, key(i), time.Duration(10-i)*time.Hour)
	}
	s.SetMaxBytes(70)
	waitPrune(t, s)
	if st := s.Stats(); st.Bytes > 35 {
		t.Fatalf("after lowering the budget to 70 the cache holds %d bytes, want <= 35", st.Bytes)
	}
}

func TestEmptyDirectoryCachesNothing(t *testing.T) {
	s := New("", Options{Ext: ".bin", MaxBytes: 100})
	if err := s.Write(key(1), []byte("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Read(key(1)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Read = %v, want a miss", err)
	}
	if st := s.Stats(); st != (Stats{}) {
		t.Fatalf("Stats = %+v, want zero", st)
	}
}
