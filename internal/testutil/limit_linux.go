//go:build linux

package testutil

import (
	"runtime/debug"
	"syscall"
)

const (
	addressSpaceLimit = 10 << 30 // hard limit of the address space of a test process
	heapLimit         = 8 << 30  // soft limit of the Go heap: the collector works harder before the hard limit
)

// LimitMemory limits the memory of the test process, so that a test that
// keeps too much memory fails and does not take the memory of the machine.
// It sets the address space limit (RLIMIT_AS) to 10 GiB, or keeps a lower
// limit that the process already has, and the Go memory limit to 8 GiB.
// Call it first in TestMain of a package that loads the spec many times.
func LimitMemory() {
	debug.SetMemoryLimit(heapLimit)
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_AS, &limit); err != nil {
		return
	}
	if limit.Max > addressSpaceLimit {
		limit.Max = addressSpaceLimit
	}
	if limit.Cur > limit.Max {
		limit.Cur = limit.Max
	}
	_ = syscall.Setrlimit(syscall.RLIMIT_AS, &limit)
}
