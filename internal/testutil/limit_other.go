//go:build !linux

package testutil

import "runtime/debug"

// LimitMemory limits the memory of the test process. On this system it sets
// only the Go memory limit (1500 MiB): the watchdog of the resident memory
// is for Linux.
func LimitMemory() {
	debug.SetMemoryLimit(1500 << 20)
}
