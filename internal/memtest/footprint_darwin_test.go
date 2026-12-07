//go:build darwin

package memtest

import (
	"syscall"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
)

func TestRusageInfoV4Layout(t *testing.T) {
	var info rusageInfoV4
	if got := unsafe.Sizeof(info); got != 296 {
		t.Fatalf("sizeof(rusageInfoV4) = %d, want 296", got)
	}
	if got := unsafe.Offsetof(info.physFootprint); got != 72 {
		t.Fatalf("offsetof(physFootprint) = %d, want 72", got)
	}
	if got := unsafe.Offsetof(info.lifetimeMaxPhysFootprint); got != 240 {
		t.Fatalf("offsetof(lifetimeMaxPhysFootprint) = %d, want 240", got)
	}
}

func TestFootprintMBDoesNotBlockMadviseReusable(t *testing.T) {
	const (
		size             = 64 << 20 // 64 MiB
		madvFreeReusable = 7        // MADV_FREE_REUSABLE in <sys/mman.h>
	)
	h, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Fatalf("dlopen libSystem: %v", err)
	}
	var madviseFn func(addr unsafe.Pointer, length uintptr, advice int32) int32
	purego.RegisterLibFunc(&madviseFn, h, "madvise")

	before := FootprintMB(t)
	if before <= 0 {
		t.Fatalf("FootprintMB = %.2f, want > 0", before)
	}
	if peak := PeakFootprintMB(t); peak < before {
		t.Fatalf("PeakFootprintMB (%.2f) < FootprintMB (%.2f)", peak, before)
	}

	buf, err := syscall.Mmap(-1, 0, size, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if err != nil {
		t.Fatalf("mmap: %v", err)
	}
	defer func() { _ = syscall.Munmap(buf) }()
	for i := 0; i < len(buf); i += 4096 {
		buf[i] = 0x42
	}

	dirty := FootprintMB(t)
	if gain := dirty - before; gain < 56 {
		t.Fatalf("footprint gain after dirtying 64 MiB = %.1f MiB (before=%.1f dirty=%.1f), want >= 56", gain, before, dirty)
	}
	if peak := PeakFootprintMB(t); peak < dirty {
		t.Fatalf("PeakFootprintMB (%.2f) < dirty FootprintMB (%.2f)", peak, dirty)
	}

	if rc := madviseFn(unsafe.Pointer(&buf[0]), uintptr(len(buf)), madvFreeReusable); rc != 0 {
		t.Fatalf("madvise(MADV_FREE_REUSABLE) = %d, want 0", rc)
	}
	after := FootprintMB(t)
	if drop := dirty - after; drop < 56 {
		t.Fatalf("footprint drop after MADV_FREE_REUSABLE = %.1f MiB (dirty=%.1f after=%.1f), want >= 56", drop, dirty, after)
	}
}
