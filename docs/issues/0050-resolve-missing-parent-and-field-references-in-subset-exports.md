---
type: Issue
title: Resolve missing parent and field references in subset exports
description: "Depth-zero exports can keep server-specific IDs instead of portable names. A failed realm lookup can also go unnoticed."
tags: [issue, audit, export]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0050: Resolve missing parent and field references in subset exports

- **Type**: bug
- **Status**: in-progress
- **Priority**: high
- **Labels**: [audit, export]
- **Assignee**: lead
- **Related**: [ADR 0003](../adr/0003-idempotent-export-import-round-trip.md), [Command reference](../../README.md#fetch)
- **Related code**: [`pkg/manifest/fetch.go:282–323`](../../pkg/manifest/fetch.go#L282-L323), [`pkg/manifest/fetch.go:365–376`](../../pkg/manifest/fetch.go#L365-L376), [`pkg/manifest/fetch.go:534–569`](../../pkg/manifest/fetch.go#L534-L569), [`pkg/kcapi/field_rules.go:154–157`](../../pkg/kcapi/field_rules.go#L154-L157), [`pkg/manifest/manifest.go:345–368`](../../pkg/manifest/manifest.go#L345-L368)
- **Closing commits**: none

## Summary

Depth-zero exports can keep server-specific IDs instead of portable names. A failed realm lookup can also go unnoticed.

## Details

For a user with `federationLink`, only map references trigger a target collection read. A scalar triggers a realm read whose error is discarded. Ordinary nested collections and direct child fetches also discard already known parents. Keep them as lookup references and read missing targets once per type and realm.

## Acceptance Criteria

- [ ] Export a user alone at depth zero. Resolve the LDAP component by name and replay against a different component ID.
- [ ] A mapper-only export and a direct child fetch name their client or scope without adding the parent to the selected resources.
- [ ] A required realm GET returning 500 for a component parent is a reported failure, not a clean export.

## Out of Scope

- Adding lookup-only resources to the requested export.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
