package kcapi

import (
	"os"
	"testing"

	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
)

// TestMain limits the memory of the test process: the tests load the spec many times.
func TestMain(m *testing.M) {
	testutil.LimitMemory()
	os.Exit(m.Run())
}
