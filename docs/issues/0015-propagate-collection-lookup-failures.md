---
type: Issue
title: "ISSUE 0015: Propagate collection lookup failures"
description: "Fail the operation if the collection search cannot establish whether an object exists."
tags: [issue, apply, lookup]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0015: Propagate collection lookup failures

- **Type**: bug
- **Status**: done
- **Priority**: high
- **Labels**: [apply, lookup]
- **Assignee**: red-apply
- **Related**: [ADR 0002](../adr/0002-idempotent-apply-explicit-delete.md)
- **Related code**: [`pkg/manifest/apply.go`](../../pkg/manifest/apply.go), [`pkg/manifest/apply_lookup_failure_test.go`](../../pkg/manifest/apply_lookup_failure_test.go)
- **Closing commits**: `04414f6`

## Summary

Fail the operation if the collection search cannot establish whether an object exists.

## Details

Audit finding 4 at `738def5`.

After a single-object GET returns 404, a name lookup can fail with 500. The caller treats an unmarked search error as absence. An upsert can try a POST, and a delete can report `not-found`.

## Acceptance Criteria

- [x] A test returns 404 for the item and 500 for the collection. Both upsert and delete report one failed lookup with status 500.
- [x] Neither case sends a write. A successful empty collection still permits creation.

## Out of Scope

- Changing the identity rules used to search the collection.

## Notes

Verified by `TestAuditCollectionLookup`, `TestConformance_DeleteTwice`.
