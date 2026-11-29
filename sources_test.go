package main

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/exiftest"
	"github.com/jiaz/pica/internal/thumbcache"
)

func TestSourcesHeroBusyPausesThumbsAndUnwatchSkipsQueued(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 640, 480)), nil); err != nil {
		t.Fatal(err)
	}
	raw1 := filepath.Join(dir, "a.arw")
	raw2 := filepath.Join(dir, "b.arw")
	rawBytes := exiftest.TIFFWithJPEG(buf.Bytes(), 1)
	if err := os.WriteFile(raw1, rawBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(raw2, rawBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	k1 := sourceKey{raw1, sourceStrip}
	k2 := sourceKey{raw2, sourceStrip}
	var s *sources

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		s = newSources(cx)
		s.thumbs = thumbcache.New(filepath.Join(dir, "cache"), thumbcache.DefaultMaxBytes)
		s.setHeroBusy(true)
		s.watch(k1)
		s.watch(k2)
		_, _ = s.of(raw1, sourceStrip)
		_, _ = s.of(raw2, sourceStrip)
		return core.Text{
			TestID: "state",
			ContentFunc: func() string {
				s.changed.Get()
				_, k1Kept := s.kept[k1]
				_, k2Kept := s.kept[k2]
				_, k2Full := s.kept[sourceKey{raw2, sourceFull}]
				return fmt.Sprintf("k1=%v k2=%v full=%v p1=%v", k1Kept, k2Kept, k2Full, s.pending[k1])
			},
		}
	})

	// While heroBusy is true, no thumbnail job should complete.
	time.Sleep(50 * time.Millisecond)
	app.Settle()
	if got := app.Find("id:state").Text; got != "k1=false k2=false full=false p1=true" {
		t.Fatalf("while heroBusy=true: state = %q, want all paused", got)
	}

	// Unwatch k1 before releasing heroBusy so k1 is skipped without reading.
	s.unwatch(k1)
	s.setHeroBusy(false)

	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:state").Text == "k1=false k2=true full=true p1=false"
	})
}
