---
type: Issue
title: Keep same-name roles from different parents
description: "Depth traversal can drop a client role when another client or the realm has a role with the same name."
tags: [issue, audit, export]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0048: Keep same-name roles from different parents

- **Type**: bug
- **Status**: in-progress
- **Priority**: high
- **Labels**: [audit, export]
- **Assignee**: lead
- **Related**: [ADR 0003](../adr/0003-idempotent-export-import-round-trip.md)
- **Related code**: [`pkg/manifest/fetch.go:997–1039`](../../pkg/manifest/fetch.go#L997-L1039), [`pkg/manifest/fetch.go:1131–1147`](../../pkg/manifest/fetch.go#L1131-L1147), [`pkg/manifest/fetch.go:1165–1174`](../../pkg/manifest/fetch.go#L1165-L1174), [`pkg/kcapi/identity.go:30–38`](../../pkg/kcapi/identity.go#L30-L38)
- **Closing commits**: none

## Summary

Depth traversal can drop a client role when another client or the realm has a role with the same name.

## Details

Seed two clients with distinct `reader` roles and fetch clients and roles at depth one. The duplicate key uses type, realm, identifier and collection. A role uses its name, and ordinary role keys lack the client. Include the parent identity when distinguishing scoped objects.

## Acceptance Criteria

- [ ] Two clients and the realm can each export their own `reader` role with its correct scope. Verify both traversal orders.
- [ ] Reaching the same role twice still exports it once. Canonical export and replay retain all three assignments.

## Out of Scope

- Changing the public name of a role.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
