//go:build darwin

// Package memtest reads the current process's macOS physical footprint in
// process without external tools.
package memtest

import (
	"fmt"
	"os"
	"sync"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
)

// rusageInfoV4Flag matches RUSAGE_INFO_V4 in macOS <sys/resource.h>.
const rusageInfoV4Flag = 4

// rusageInfoV4 mirrors struct rusage_info_v4 in macOS <sys/resource.h>
// (296 bytes; ri_phys_footprint at offset 72, ri_lifetime_max_phys_footprint
// at offset 240).
type rusageInfoV4 struct {
	uuid                     [16]byte
	userTime                 uint64
	systemTime               uint64
	pkgIdleWkups             uint64
	interruptWkups           uint64
	pageins                  uint64
	wiredSize                uint64
	residentSize             uint64
	physFootprint            uint64
	procStartAbstime         uint64
	procExitAbstime          uint64
	childUserTime            uint64
	childSystemTime          uint64
	childPkgIdleWkups        uint64
	childInterruptWkups      uint64
	childPageins             uint64
	childElapsedAbstime      uint64
	diskioBytesread          uint64
	diskioByteswritten       uint64
	cpuTimeQosDefault        uint64
	cpuTimeQosMaintenance    uint64
	cpuTimeQosBackground     uint64
	cpuTimeQosUtility        uint64
	cpuTimeQosLegacy         uint64
	cpuTimeQosUserInitiated  uint64
	cpuTimeQosUserInteract   uint64
	billedSystemTime         uint64
	servicedSystemTime       uint64
	logicalWrites            uint64
	lifetimeMaxPhysFootprint uint64
	instructions             uint64
	cycles                   uint64
	billedEnergy             uint64
	servicedEnergy           uint64
	intervalMaxPhysFootprint uint64
	runnableTime             uint64
}

var (
	libOnce       sync.Once
	libErr        error
	procPIDRusage func(pid int32, flavor int32, buffer unsafe.Pointer) int32
)

func readRusage() (rusageInfoV4, error) {
	libOnce.Do(func() {
		h, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			libErr = fmt.Errorf("dlopen libSystem: %w", err)
			return
		}
		purego.RegisterLibFunc(&procPIDRusage, h, "proc_pid_rusage")
	})
	if libErr != nil {
		return rusageInfoV4{}, libErr
	}
	var info rusageInfoV4
	if rc := procPIDRusage(int32(os.Getpid()), rusageInfoV4Flag, unsafe.Pointer(&info)); rc != 0 {
		return rusageInfoV4{}, fmt.Errorf("proc_pid_rusage returned %d", rc)
	}
	return info, nil
}

// FootprintMB returns the process's physical footprint in MiB, matching the
// memory Activity Monitor displays (ri_phys_footprint).
//
// It reads in process via proc_pid_rusage instead of running footprint(1):
// footprint -p snapshots the live process as a Mach corpse, converting dirty
// anonymous mmap regions to copy-on-write (SM=COW) so XNU stops honoring Go's
// subsequent madvise(MADV_FREE_REUSABLE) calls and inflates later readings by
// hundreds of megabytes.
func FootprintMB(t testing.TB) float64 {
	t.Helper()
	info, err := readRusage()
	if err != nil {
		t.Fatalf("memtest: %v", err)
	}
	return float64(info.physFootprint) / (1 << 20)
}

// PeakFootprintMB returns the process's lifetime peak physical footprint in
// MiB (ri_lifetime_max_phys_footprint).
func PeakFootprintMB(t testing.TB) float64 {
	t.Helper()
	info, err := readRusage()
	if err != nil {
		t.Fatalf("memtest: %v", err)
	}
	return float64(info.lifetimeMaxPhysFootprint) / (1 << 20)
}
