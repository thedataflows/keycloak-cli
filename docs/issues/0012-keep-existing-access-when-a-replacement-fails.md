---
type: Issue
title: "ISSUE 0012: Keep existing access when a replacement fails"
description: "Do not remove an existing relationship when its replacement fails."
tags: [issue, apply, reconcile]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0012: Keep existing access when a replacement fails

- **Type**: bug
- **Status**: done
- **Priority**: critical
- **Labels**: [apply, reconcile]
- **Assignee**: red-apply
- **Related**: [ADR 0002](../adr/0002-idempotent-apply-explicit-delete.md)
- **Related code**: [`pkg/manifest/apply.go`](../../pkg/manifest/apply.go), [`pkg/manifest/apply_reconcile_e2e_test.go`](../../pkg/manifest/apply_reconcile_e2e_test.go)
- **Closing commits**: `04414f6`

## Summary

Do not remove an existing relationship when its replacement fails.

## Details

Audit finding 1 at `738def5`.

Alice belongs to `old`. Reconciliation queues the addition of `new` before the removal of `old`, but checks failures only after both requests. A 403 on the first request can leave Alice with neither group.

## Acceptance Criteria

- [x] A test makes the PUT for `new` return 403. Apply reports one failure and sends no DELETE for `old`.
- [x] With `ContinueOnError`, no removal runs for the affected parent.
- [x] After a successful addition, reconciliation still removes the obsolete membership.

## Out of Scope

- Rolling back successful writes to other parents.

## Notes

Verified by `TestAuditReconcileFailedAddition`, `TestAuditReconcileOrganizationMembers`.
