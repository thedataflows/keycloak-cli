---
type: Issue
title: Scope reference discovery by realm and avoid repeated reads
description: "A reference in one realm can add an unrelated object from another. Deeper traversal can reread entire collections."
tags: [issue, audit, export]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0052: Scope reference discovery by realm and avoid repeated reads

- **Type**: bug
- **Status**: in-progress
- **Priority**: high
- **Labels**: [audit, export]
- **Assignee**: lead
- **Related**: [ADR 0003](../adr/0003-idempotent-export-import-round-trip.md)
- **Related code**: [`pkg/manifest/references.go:30–82`](../../pkg/manifest/references.go#L30-L82), [`pkg/manifest/references.go:103–135`](../../pkg/manifest/references.go#L103-L135), [`pkg/manifest/fetch.go:1070–1079`](../../pkg/manifest/fetch.go#L1070-L1079), [`pkg/manifest/manifest.go:241–255`](../../pkg/manifest/manifest.go#L241-L255)
- **Closing commits**: none

## Summary

A reference in one realm can add an unrelated object from another. Deeper traversal can reread entire collections.

## Details

A client in A refers to a flow ID also present in B. Missing IDs are grouped by type only, then queried in every realm. Each depth scans earlier objects again, including their own IDs. Group references by realm and type, and reuse collection results within a fetch.

## Acceptance Criteria

- [ ] Only the referenced flow in A is selected when B has the same ID with another alias. Names and IDs resolve in the correct realm.
- [ ] Count collection reads across several levels. Previously resolved or absent IDs do not trigger another full scan. An object ID alone does not trigger unrelated lookups.
- [ ] Newly discovered references at later levels are still resolved.

## Out of Scope

- Keeping a cache across commands or assuming every identifier is globally unique.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
