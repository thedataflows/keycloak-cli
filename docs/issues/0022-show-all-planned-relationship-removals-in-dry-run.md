---
type: Issue
title: "ISSUE 0022: Show all planned relationship removals in dry run"
description: "Resolve existing relationship names before calculating the preview."
tags: [issue, apply, dry-run, reconcile]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0022: Show all planned relationship removals in dry run

- **Type**: bug
- **Status**: done
- **Priority**: high
- **Labels**: [apply, dry-run, reconcile]
- **Assignee**: red-apply
- **Related**: [ADR 0002](../adr/0002-idempotent-apply-explicit-delete.md)
- **Related code**: [`pkg/manifest/apply.go`](../../pkg/manifest/apply.go), [`pkg/manifest/references.go`](../../pkg/manifest/references.go), [`pkg/manifest/apply_reconcile_e2e_test.go`](../../pkg/manifest/apply_reconcile_e2e_test.go)
- **Closing commits**: `04414f6`

## Summary

Resolve existing relationship names before calculating the preview.

## Details

Audit finding 11 at `738def5`.

A desired path can name Alice, while the actual path uses her UUID. Without name resolution, the dry run can show the new membership but omit the removal of the old one.

## Acceptance Criteria

- [x] Seed Alice and both groups with UUIDs. Supply names in the manifest. The preview lists the same PUT and DELETE targets as the real run.
- [x] The preview sends zero writes.

## Out of Scope

- Creating missing resources during a preview.

## Notes

Verified by `TestAuditReconcilePreviewByName`.
