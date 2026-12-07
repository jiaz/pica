package main

import (
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// Optional performance instrumentation hooks. Every hook is nil in normal runs
// (a single pointer check) and is installed only by performance benchmarks.
var (
	onRawFrameInfo     func(path string, full bool, profile string)
	onThumbEnter       func(kind sourceKind, path string)
	onThumbLoad        func(kind sourceKind, path string, final bool)
	onStagePlaceholder func(path string)
	onFolderRead       func(dir string, count int, d time.Duration)
	onDetailsRead      func(path string, d time.Duration)
	onHistogramReady   func(path string, d time.Duration)
	onNeighborsReady   func(dir string, siblings int, d time.Duration)
	onViewerCreated    func(v *viewer)
	onListRef          func(kind sourceKind, ref *core.Ref)
	onGridScroll       func(offset core.Points)
	onGridListMount    func(cols int)
	// onImportListed reports the Import window's browser first showing
	// rows of items, after each read.
	onImportListed func(items int)
	// onImportPlanned reports a plan of the Import window's items landing.
	onImportPlanned func(items int)
)
