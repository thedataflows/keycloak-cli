//go:build linux

package testutil

import (
	"regexp"
	"runtime/debug"
	"strconv"
	"testing"
	"time"
)

// TestLimitMemory: after LimitMemory the Go memory limit is 1500 MiB.
func TestLimitMemory(t *testing.T) {
	LimitMemory()
	if got := debug.SetMemoryLimit(-1); got != 1500<<20 {
		t.Fatalf("Go memory limit is %d, want %d", got, 1500<<20)
	}
}

// TestResidentMemory: the resident memory of this process is readable and plausible.
func TestResidentMemory(t *testing.T) {
	rss, ok := residentMemory()
	if !ok || rss < 1<<20 || rss > 2<<30 {
		t.Fatalf("resident memory = %d, ok = %v", rss, ok)
	}
}

// TestWatchMemory_StopsOverTheLimit: the watchdog calls its stop function
// when the resident memory is over the limit. The message names the limit
// and the measured value.
func TestWatchMemory_StopsOverTheLimit(t *testing.T) {
	stopped := make(chan string, 1)
	go watchMemory(1<<20, 10*time.Millisecond, make(chan struct{}), func(message string) { stopped <- message })
	select {
	case message := <-stopped:
		rss, _ := residentMemory()
		measured := regexp.MustCompile(`resident memory of the test process is (\d+) MiB, over the limit of 1 MiB`).FindStringSubmatch(message)
		if measured == nil {
			t.Fatalf("message = %q", message)
		}
		if value, _ := strconv.ParseUint(measured[1], 10, 64); value < 1 || value > rss>>20+64 {
			t.Fatalf("measured value in the message is %d MiB, the resident memory is %d MiB", value, rss>>20)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the watchdog did not stop a process that is over the limit")
	}
}

// TestWatchMemory_EndsWithDone: under the limit the watchdog does not call
// stop, and it returns when done is closed.
func TestWatchMemory_EndsWithDone(t *testing.T) {
	done, returned := make(chan struct{}), make(chan struct{})
	go func() {
		watchMemory(64<<30, 10*time.Millisecond, done, func(message string) { t.Errorf("the watchdog stopped a process under the limit: %s", message) })
		close(returned)
	}()
	select {
	case <-returned:
		t.Fatal("the watchdog returned before done")
	case <-time.After(100 * time.Millisecond):
	}
	close(done)
	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Fatal("the watchdog did not return after done")
	}
}

// TestWatchInterval: the watchdog reads the memory each 100 ms.
func TestWatchInterval(t *testing.T) {
	if watchInterval != 100*time.Millisecond {
		t.Fatalf("watchInterval = %v", watchInterval)
	}
}
