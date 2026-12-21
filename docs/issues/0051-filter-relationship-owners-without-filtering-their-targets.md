---
type: Issue
title: Filter relationship owners without filtering their targets
description: "Filtering one client can omit its mapping to another client. Filtering realm roles can include unrelated client-role composites."
tags: [issue, audit, export]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0051: Filter relationship owners without filtering their targets

- **Type**: bug
- **Status**: in-progress
- **Priority**: high
- **Labels**: [audit, export]
- **Assignee**: lead
- **Related**: [ADR 0003](../adr/0003-idempotent-export-import-round-trip.md), [Command reference](../../README.md#fetch)
- **Related code**: [`pkg/manifest/fetch_relationships.go:25–59`](../../pkg/manifest/fetch_relationships.go#L25-L59), [`pkg/manifest/fetch.go:634–650`](../../pkg/manifest/fetch.go#L634-L650), [`pkg/manifest/fetch.go:704–725`](../../pkg/manifest/fetch.go#L704-L725), [`pkg/kcapi/relationship_registry.go:531–536`](../../pkg/kcapi/relationship_registry.go#L531-L536)
- **Closing commits**: none

## Summary

Filtering one client can omit its mapping to another client. Filtering realm roles can include unrelated client-role composites.

## Details

The limited parent list restricts every top-level placeholder of a selected type. With client `app` selected, `api` drops out as a target of its scope mapping. Nested owners have the opposite problem: a matching type alone is enough. Match the exact owner and its parent scope, and resolve the other endpoint separately.

## Acceptance Criteria

- [ ] Select `app` alone and retain its mapping to `api` without exporting mappings owned by `api`.
- [ ] Selecting a realm role at depth zero does not read or export composites of a client role with the same name. Repeat for realm and organization groups.
- [ ] An empty selection still has no relationships.

## Out of Scope

- Changing unfiltered full-realm exports.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
