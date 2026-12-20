---
type: Issue
title: "ISSUE 0019: Reject incomplete comparisons"
description: "Do not report a match after a required read fails."
tags: [issue, compare, fetch]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0019: Reject incomplete comparisons

- **Type**: bug
- **Status**: done
- **Priority**: high
- **Labels**: [compare, fetch]
- **Assignee**: red-fields
- **Related**: [ADR 0003](../adr/0003-idempotent-export-import-round-trip.md)
- **Related code**: [`pkg/manifest/compare.go`](../../pkg/manifest/compare.go), [`pkg/manifest/fetch_relationships.go`](../../pkg/manifest/fetch_relationships.go), [`cmd/compare_test.go`](../../cmd/compare_test.go)
- **Closing commits**: `04414f6`

## Summary

Do not report a match after a required read fails.

## Details

Audit finding 8 at `738def5`.

Fetch can return a nil error and a nonempty failure list. If the read of Bob’s groups fails while Alice’s memberships match the input, comparison can miss an unexpected membership of Bob.

## Acceptance Criteria

- [x] A test returns 500 for Bob’s groups and matching results for Alice. The service reports the failed read, not a match.
- [x] The CLI exits with an error that identifies the affected request.

## Out of Scope

- Changing the handling of optional missing collections.

## Notes

Verified by `TestAuditCompareRejectsFailedMembershipRead`.
