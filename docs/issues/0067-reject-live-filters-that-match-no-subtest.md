---
type: Issue
title: Reject live filters that match no subtest
description: "A misspelled realm filter can pass the live suite without running a single export comparison."
tags: [issue, audit, ci]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0067: Reject live filters that match no subtest

- **Type**: bug
- **Status**: in-progress
- **Priority**: medium
- **Labels**: [audit, ci]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#development)
- **Related code**: [`ci/main.go:97–102`](../../ci/main.go#L97-L102), [`ci/main.go:127–133`](../../ci/main.go#L127-L133), [`pkg/manifest/live_conformance_test.go:28–55`](../../pkg/manifest/live_conformance_test.go#L28-L55), [`pkg/manifest/live_env_test.go:221–227`](../../pkg/manifest/live_env_test.go#L221-L227), [`ci/main.go:147–152`](../../ci/main.go#L147-L152)
- **Closing commits**: none

## Summary

A misspelled realm filter can pass the live suite without running a single export comparison.

## Details

Set `CI_RUN=^TestLive_ExportMatchesItsRealm$/^missing$`. Both live suites supply only `master`. Go reports the parent as passed even when the child does not match. It also reports no tests to run. The new guard accepts the parent line alone. Reject the empty-run diagnostic as the offline conformance check does. This case does not invalidate full runs that executed `master`.

## Acceptance Criteria

- [ ] Both live suites reject a nonmatching child selector and a nonmatching top-level selector. Test a captured parent PASS plus the empty-run diagnostic.
- [ ] A filter selecting the existing `master` child succeeds when it passes. A skipped test still fails the suite.

## Out of Scope

- Requiring every live test for a deliberate subset.

## Notes

OCR delegation, `01cfe56..1687f8f`, `ci/main.go:131–133`. Category: test. Severity: medium. Source review only.
