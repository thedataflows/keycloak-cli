---
type: Issue
title: "ISSUE 0016: Preserve federated login account data on export"
description: "Keep the external account identity when a provider name also supplies a path parameter."
tags: [issue, export, relationships]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0016: Preserve federated login account data on export

- **Type**: bug
- **Status**: done
- **Priority**: high
- **Labels**: [export, relationships]
- **Assignee**: red-fetch
- **Related**: [ADR 0003](../adr/0003-idempotent-export-import-round-trip.md), [ADR 0005](../adr/0005-deduced-relationships-from-admin-guide.md)
- **Related code**: [`pkg/kcapi/relationship_registry.go`](../../pkg/kcapi/relationship_registry.go), [`pkg/manifest/fetch_relationships.go`](../../pkg/manifest/fetch_relationships.go), [`pkg/manifest/conformance_fetch_relationships_test.go`](../../pkg/manifest/conformance_fetch_relationships_test.go)
- **Closing commits**: `04414f6`

## Summary

Keep the external account identity when a provider name also supplies a path parameter.

## Details

Audit finding 5 at `738def5`.

The provider alias goes into the path. The current payload builder then discards the object, although the POST operation declares a federated identity body. Counting the kind does not check the body.

## Acceptance Criteria

- [x] The existing `corp` fixture retains `userId: ext-1` and `userName: alice` in the fetched and canonical relationships.
- [x] A replay sends both fields in the body and uses `corp` in the path.

## Out of Scope

- Adding provider-specific request paths.

## Notes

Verified by `TestAuditFederatedIdentityExportAndReplay`.
