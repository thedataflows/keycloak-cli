//go:build linux

package testutil

import (
	"fmt"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	residentLimit = 2 << 30    // hard stop: resident memory of a test process
	heapLimit     = 1500 << 20 // soft limit of the Go heap: the collector works harder before the hard stop
	watchInterval = 100 * time.Millisecond
)

var watchOnce sync.Once

// LimitMemory limits the memory of the test process, so that a test that
// keeps too much memory fails and does not take the memory of the machine.
// It sets the Go memory limit to 1500 MiB and starts a watchdog that reads
// the resident memory of the process each 100 ms and stops the process with
// a message when it is over 2 GiB. An address space limit (RLIMIT_AS) of
// this size is not possible: the race detector needs more address space.
// Call it first in TestMain of a package that loads the spec. The watchdog
// runs until the test process ends.
func LimitMemory() {
	debug.SetMemoryLimit(heapLimit)
	watchOnce.Do(func() {
		go watchMemory(residentLimit, watchInterval, make(chan struct{}), func(message string) {
			fmt.Fprintln(os.Stderr, "FAIL: "+message)
			os.Exit(2)
		})
	})
}

// watchMemory reads the resident memory at each interval. When it is over
// limit, it calls stop one time with a message that names the limit and the
// measured value, and returns. It also returns when done is closed.
func watchMemory(limit uint64, interval time.Duration, done <-chan struct{}, stop func(message string)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if rss, ok := residentMemory(); ok && rss > limit {
			stop(fmt.Sprintf("resident memory of the test process is %d MiB, over the limit of %d MiB: find what holds the memory, do not raise the limit", rss>>20, limit>>20))
			return
		}
		select {
		case <-done:
			return
		case <-ticker.C:
		}
	}
}

// residentMemory returns VmRSS of this process in bytes.
func residentMemory() (uint64, bool) {
	status, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0, false
	}
	for _, line := range strings.Split(string(status), "\n") {
		if value, found := strings.CutPrefix(line, "VmRSS:"); found {
			kb, err := strconv.ParseUint(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(value), "kB")), 10, 64)
			return kb << 10, err == nil
		}
	}
	return 0, false
}
