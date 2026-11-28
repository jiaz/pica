package main

import (
	"slices"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/jiaz/pica/internal/rawpreview"
)

// thumbSide is the long side, in pixels, a RAW's preview needs to stand in
// for it as a thumbnail: a grid cell's, at twice the points.
const thumbSide = 512

// previewBudget bounds the bytes of RAW previews kept for the views that
// show them: a grid full of RAW thumbnails fits, and a view keeps the bytes
// it was given after they leave the cache.
const previewBudget = 192 << 20

// sources says what a photo's views show: the file itself, or for a camera
// RAW file the JPEG its camera embedded, read off the engine and kept in a
// small cache. Everything here belongs to the engine goroutine.
type sources struct {
	cx *core.Scope
	// changed bumps as a preview is read, for the views waiting on it.
	changed *core.Signal[uint64]
	kept    map[sourceKey]core.ImageSource
	pending map[sourceKey]bool
	order   []sourceKey // least recently used first
	bytes   int
}

type sourceKey struct {
	path  string
	thumb bool
}

func newSources(cx *core.Scope) *sources {
	return &sources{
		cx:      cx,
		changed: core.NewSignal(cx, uint64(0)),
		kept:    map[sourceKey]core.ImageSource{},
		pending: map[sourceKey]bool{},
	}
}

// of returns what to show for the photo at path, the full picture or a
// thumbnail's, and false while a RAW's preview is still being read; it
// follows the read.
func (s *sources) of(path string, thumb bool) (core.ImageSource, bool) {
	if path == "" {
		return core.ImageSource{}, false
	}
	if !rawpreview.Is(path) {
		return core.Src(fileURL(path)), true
	}
	s.changed.Get()
	k := sourceKey{path, thumb}
	if src, ok := s.kept[k]; ok {
		s.touch(k)
		return src, true
	}
	if !s.pending[k] {
		s.pending[k] = true
		go func() {
			var data []byte
			var err error
			if thumb {
				data, err = rawpreview.Thumbnail(path, thumbSide)
			} else {
				data, err = rawpreview.Preview(path)
			}
			s.cx.Post(func() { s.keep(k, data, err) })
		}()
	}
	return core.ImageSource{}, false
}

// keep stores what was read for k: the preview, or the file when there is
// none.
func (s *sources) keep(k sourceKey, data []byte, err error) {
	delete(s.pending, k)
	src := core.Src(fileURL(k.path))
	if err == nil {
		src = core.ImageSource{Data: data}
	}
	s.kept[k] = src
	s.order = append(s.order, k)
	s.bytes += len(src.Data)
	for s.bytes > previewBudget && len(s.order) > 1 {
		old := s.order[0]
		s.order = s.order[1:]
		s.bytes -= len(s.kept[old].Data)
		delete(s.kept, old)
	}
	s.changed.Update(func(n uint64) uint64 { return n + 1 })
}

// touch marks k used now.
func (s *sources) touch(k sourceKey) {
	if i := slices.Index(s.order, k); i >= 0 && i < len(s.order)-1 {
		s.order = append(slices.Delete(s.order, i, i+1), k)
	}
}
