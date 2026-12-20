---
type: Issue
title: "ISSUE 0027: Compare ordered lists and count duplicate resources"
description: "Use the same order rules in compare and apply, and account for each actual object once."
tags: [issue, compare, apply]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0027: Compare ordered lists and count duplicate resources

- **Type**: bug
- **Status**: in-progress
- **Priority**: medium
- **Labels**: [compare, apply]
- **Assignee**: red-fields
- **Related**: [ADR 0002](../adr/0002-idempotent-apply-explicit-delete.md), [ADR 0003](../adr/0003-idempotent-export-import-round-trip.md)
- **Related code**: [`pkg/manifest/manifest.go`](../../pkg/manifest/manifest.go), [`pkg/manifest/apply.go`](../../pkg/manifest/apply.go), [`pkg/manifest/conformance_apply_compare_test.go`](../../pkg/manifest/conformance_apply_compare_test.go), [`pkg/manifest/conformance_review3_test.go`](../../pkg/manifest/conformance_review3_test.go)
- **Closing commits**: none

## Summary

Use the same order rules in compare and apply, and account for each actual object once.

## Details

Audit finding 16 at `738def5`.

Compare treats every string list as unordered and can ignore extra objects with an expected identity. Apply treats only fields marked `unordered` as sets.

## Acceptance Criteria

- [ ] Reverse `webAuthnPolicySignatureAlgorithms`. Compare reports a mismatch and apply sends one update.
- [ ] Reordering a field marked `unordered` produces no difference.
- [ ] One expected object and two matching actual objects give one unexpected resource.

## Out of Scope

- Changing the identity rules for names shared by different parents.
