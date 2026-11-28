package main

import (
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// processStart returns when the kernel started this process, before the
// dynamic loader and the Go runtime ran.
func processStart() time.Time {
	kp, err := unix.SysctlKinfoProc("kern.proc.pid", os.Getpid())
	if err != nil {
		return mainStart
	}
	t := kp.Proc.P_starttime
	return time.Unix(t.Sec, int64(t.Usec)*1000)
}
