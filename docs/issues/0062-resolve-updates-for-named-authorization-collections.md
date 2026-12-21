---
type: Issue
title: Resolve updates for named authorization collections
description: "A named policy or permission can match during replay but fail when its settings change."
tags: [issue, audit, apply]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0062: Resolve updates for named authorization collections

- **Type**: bug
- **Status**: done
- **Priority**: high
- **Labels**: [audit, apply]
- **Assignee**: lead
- **Related**: [ADR 0001](../adr/0001-spec-driven-dynamic-api-access.md)
- **Related code**: [`pkg/manifest/collection_routes.go:18–26`](../../pkg/manifest/collection_routes.go#L18-L26), [`pkg/manifest/apply.go:1336–1348`](../../pkg/manifest/apply.go#L1336-L1348), [`pkg/kcapi/collection_routes.go:51–70`](../../pkg/kcapi/collection_routes.go#L51-L70), [`pkg/kcapi/runtime.go:642–645`](../../pkg/kcapi/runtime.go#L642-L645)
- **Closing commits**: `e5d25c1`, `f1ff0eb`

## Summary

A named policy or permission can match during replay but fail when its settings change.

## Details

Change a writable field of an existing `abstractpolicy` selected by `collection: policy` or `permission`. Lookup returns the match without copying its ID. Update selects PUT, but the named route accepts GET or POST only. Keep the matched ID and use the declared item operation where one exists.

## Acceptance Criteria

- [x] For both routes test create, unchanged replay and a changed field. A supported update reaches the matched ID, not a same-name sibling in the other collection.
- [x] If the spec lacks an update, report that limitation before trying an invalid route. Never create a duplicate.

## Out of Scope

- Inventing a write endpoint outside the loaded spec.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
