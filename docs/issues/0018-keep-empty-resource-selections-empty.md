---
type: Issue
title: "ISSUE 0018: Keep empty resource selections empty"
description: "Do not scan a realm for relationships when a resource filter matches nothing."
tags: [issue, fetch, relationships]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0018: Keep empty resource selections empty

- **Type**: bug
- **Status**: done
- **Priority**: high
- **Labels**: [fetch, relationships]
- **Assignee**: red-fetch
- **Related**: [ADR 0003](../adr/0003-idempotent-export-import-round-trip.md)
- **Related code**: [`pkg/manifest/fetch.go`](../../pkg/manifest/fetch.go), [`pkg/manifest/fetch_relationships.go`](../../pkg/manifest/fetch_relationships.go), [`pkg/manifest/conformance_subset_test.go`](../../pkg/manifest/conformance_subset_test.go)
- **Closing commits**: `04414f6`

## Summary

Do not scan a realm for relationships when a resource filter matches nothing.

## Details

Audit finding 7 at `738def5`.

An empty parent-type set disables the relationship filter. The parent reader can then load whole collections, even when the caller selected an absent user.

## Acceptance Criteria

- [x] Seed Alice with one membership. Fetch an absent username with relationships enabled. The result has zero resources and zero relationships.
- [x] The request log contains no membership GET. An intentional relationship-only fetch still works.

## Out of Scope

- Changing the results of a nonempty selection.

## Notes

Verified by `TestAuditEmptyUserSelectionSkipsMemberships`.
