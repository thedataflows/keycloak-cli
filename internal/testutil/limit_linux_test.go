//go:build linux

package testutil

import (
	"syscall"
	"testing"
)

// TestLimitMemory: after LimitMemory the address space of the test process
// has a soft limit of 10 GiB at most.
func TestLimitMemory(t *testing.T) {
	LimitMemory()
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_AS, &limit); err != nil {
		t.Fatal(err)
	}
	if limit.Cur > 10<<30 {
		t.Fatalf("soft limit of the address space is %d, want at most %d", limit.Cur, uint64(10<<30))
	}
}
