package main

import "strings"

func liveResultsFailed(out string) bool {
	return strings.Contains(out, "--- SKIP:") || strings.Contains(out, "[no tests to run]") || !strings.Contains(out, "--- PASS: TestLive_")
}
