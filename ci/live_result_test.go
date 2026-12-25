package main

import "testing"

func TestAudit0067LiveResults(t *testing.T) {
	// Before the fix, e2e-2662 exited 0 for ^TestLive_ExportMatchesItsRealm$/^missing$.
	// Go reported the parent as passed even though no realm comparison ran.
	const missingChild = "--- PASS: TestLive_ExportMatchesItsRealm (0.63s)\n" +
		"testing: warning: no tests to run\nPASS\n" +
		"peak memory of the test process: 100532 kB\n" +
		"ok  \tgithub.com/thedataflows/keycloak-cli/v2/pkg/manifest\t0.635s [no tests to run]\n"
	const missingParent = "testing: warning: no tests to run\nPASS\n" +
		"ok  \tgithub.com/thedataflows/keycloak-cli/v2/pkg/manifest\t0.002s [no tests to run]\n"
	const master = "--- PASS: TestLive_ExportMatchesItsRealm (70.51s)\n" +
		"    --- PASS: TestLive_ExportMatchesItsRealm/master (69.84s)\n"

	for _, tt := range []struct {
		name        string
		out         string
		wantFailure bool
	}{
		{"no matching realm", missingChild, true},
		{"no matching top-level test", missingParent, true},
		{"master passes", master, false},
		{"skip alongside pass", master + "--- SKIP: TestLive_FetchCostOfLargeRealm (0.00s)\n", true},
		{"only a non-live test passes", "--- PASS: TestAuditFederatedIdentityExportAndReplay (0.14s)\n", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := liveResultsFailed(tt.out); got != tt.wantFailure {
				t.Errorf("liveResultsFailed() = %t, want %t for output:\n%s", got, tt.wantFailure, tt.out)
			}
		})
	}
}
