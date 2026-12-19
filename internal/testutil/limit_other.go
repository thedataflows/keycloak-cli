//go:build !linux

package testutil

import "runtime/debug"

// LimitMemory limits the memory of the test process. On this system it sets
// only the Go memory limit (8 GiB): the address space limit is for Linux.
func LimitMemory() {
	debug.SetMemoryLimit(8 << 30)
}
