---
type: Issue
title: "ISSUE 0020: Limit volatile field overrides to their resource type"
description: "Do not remove a writable field because a different resource type declares it server-managed."
tags: [issue, registry, export]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0020: Limit volatile field overrides to their resource type

- **Type**: bug
- **Status**: done
- **Priority**: high
- **Labels**: [registry, export]
- **Assignee**: red-fields
- **Related**: [ADR 0003](../adr/0003-idempotent-export-import-round-trip.md), [ADR 0005](../adr/0005-deduced-relationships-from-admin-guide.md)
- **Related code**: [`pkg/kcapi/field_overrides.go`](../../pkg/kcapi/field_overrides.go), [`pkg/kcapi/knowledge.go`](../../pkg/kcapi/knowledge.go), [`pkg/manifest/apply.go`](../../pkg/manifest/apply.go)
- **Closing commits**: `04414f6`

## Summary

Do not remove a writable field because a different resource type declares it server-managed.

## Details

Audit finding 9 at `738def5`.

The field table merges volatile names across types. Adding `description` to the client rules also strips it from roles in exports and update comparisons.

## Acceptance Criteria

- [x] In one spec, add `description` as volatile for clients only. The client export omits it and the role export retains it.
- [x] Changing only the role description sends an update.
- [x] Removing a volatile field for one type works even if another type retains the same rule.

## Out of Scope

- Changing which fields are volatile by default.

## Notes

Verified by `TestAuditClientOverrideDoesNotHideRoleUpdate`, `TestAuditRemoveVolatileOnlyForClient`, `TestAuditDisplayOverridePreservesIDStripping`, `TestAuditRealmDefaultRoleUsesRoleFields`.
