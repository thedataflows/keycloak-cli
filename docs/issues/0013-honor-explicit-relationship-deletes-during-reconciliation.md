---
type: Issue
title: "ISSUE 0013: Honor explicit relationship deletes during reconciliation"
description: "Keep deletion requests out of the set of relationships to retain."
tags: [issue, apply, reconcile]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0013: Honor explicit relationship deletes during reconciliation

- **Type**: bug
- **Status**: done
- **Priority**: critical
- **Labels**: [apply, reconcile]
- **Assignee**: red-apply
- **Related**: [ADR 0002](../adr/0002-idempotent-apply-explicit-delete.md)
- **Related code**: [`pkg/manifest/apply.go`](../../pkg/manifest/apply.go), [`pkg/kcapi/relationships.go`](../../pkg/kcapi/relationships.go), [`pkg/manifest/apply_reconcile_test.go`](../../pkg/manifest/apply_reconcile_test.go)
- **Closing commits**: `04414f6`

## Summary

Keep deletion requests out of the set of relationships to retain.

## Details

Audit finding 2 at `738def5`.

The relationship key does not distinguish an explicit DELETE from a PUT for the same membership. If Alice belongs to A and B and the input marks A for deletion, reconciliation can retain A and remove B.

## Acceptance Criteria

- [x] With A marked `delete: true` and B listed for retention, the only write is DELETE A.
- [x] A request that only marks A for deletion does not remove B.

## Out of Scope

- Changing the meaning of a positive desired relationship.

## Notes

Verified by `TestAuditReconcileExplicitDelete`, `TestAuditReconcileOrganizationMembers`.
