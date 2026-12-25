package manifest_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
)

// TestMain limits the memory of the test process, and prints its peak memory
// (VmHWM of Linux) after the tests, so that a run shows a memory regression.
func TestMain(m *testing.M) {
	testutil.LimitMemory()
	code := m.Run()
	if status, err := os.ReadFile("/proc/self/status"); err == nil {
		for _, line := range strings.Split(string(status), "\n") {
			if strings.HasPrefix(line, "VmHWM:") {
				fmt.Fprintln(os.Stderr, "peak memory of the test process:", strings.TrimSpace(strings.TrimPrefix(line, "VmHWM:")))
			}
		}
	}
	os.Exit(code)
}
