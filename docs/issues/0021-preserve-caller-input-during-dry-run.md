---
type: Issue
title: "ISSUE 0021: Preserve caller input during dry run"
description: "Allow a library caller to reuse the previewed manifest without reloading it."
tags: [issue, apply, dry-run]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0021: Preserve caller input during dry run

- **Type**: bug
- **Status**: done
- **Priority**: high
- **Labels**: [apply, dry-run]
- **Assignee**: red-apply
- **Related**: [ADR 0002](../adr/0002-idempotent-apply-explicit-delete.md)
- **Related code**: [`pkg/manifest/apply.go`](../../pkg/manifest/apply.go), [`pkg/manifest/conformance_apply_idempotent_test.go`](../../pkg/manifest/conformance_apply_idempotent_test.go)
- **Closing commits**: `04414f6`

## Summary

Allow a library caller to reuse the previewed manifest without reloading it.

## Details

Audit finding 10 at `738def5`.

Apply assigns sanitized data to the caller’s slice. Deferred fields such as `browserFlow` and `defaultRole` can disappear before a real apply with the same slice.

## Acceptance Criteria

- [x] A dry run leaves the serialized input resources and relationships identical and sends no writes.
- [x] A real apply using those same slices sends the deferred realm configuration.

## Out of Scope

- Changing the order of the realm finalization pass.

## Notes

Verified by `TestAuditDryRunPreservesInput`.
