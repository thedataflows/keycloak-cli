---
type: Issue
title: "ISSUE 0017: Preserve client flow overrides in subset exports"
description: "Make a client-only export portable when the destination flow has a different ID."
tags: [issue, export, references]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0017: Preserve client flow overrides in subset exports

- **Type**: bug
- **Status**: done
- **Priority**: high
- **Labels**: [export, references]
- **Assignee**: red-fetch
- **Related**: [ADR 0003](../adr/0003-idempotent-export-import-round-trip.md)
- **Related code**: [`pkg/manifest/fetch.go`](../../pkg/manifest/fetch.go), [`pkg/manifest/manifest.go`](../../pkg/manifest/manifest.go), [`pkg/manifest/references.go`](../../pkg/manifest/references.go), [`pkg/manifest/conformance_subset_test.go`](../../pkg/manifest/conformance_subset_test.go)
- **Closing commits**: `04414f6`

## Summary

Make a client-only export portable when the destination flow has a different ID.

## Details

Audit finding 6 at `738def5`.

At depth zero the exported objects do not include the authentication flow. A source UUID in `authenticationFlowBindingOverrides.browser` can survive normalization. A different server cannot resolve that UUID and apply removes the binding.

## Acceptance Criteria

- [x] Export only a client at depth zero. The browser binding contains the unique flow alias, not the source UUID.
- [x] The referenced flow is not added to the exported resource list.
- [x] Import on another server with the same alias sends its local flow ID without a removal warning.

## Out of Scope

- Creating a flow that is absent on the target server.

## Notes

Verified by `TestAuditClientOnlyFlowBinding`.
