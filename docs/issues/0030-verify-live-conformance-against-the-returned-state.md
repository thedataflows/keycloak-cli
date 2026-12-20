---
type: Issue
title: "ISSUE 0030: Verify live conformance against the returned state"
description: "Distinguish attempted reads from successful reads and check the content of each returned relationship."
tags: [issue, tests, conformance]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0030: Verify live conformance against the returned state

- **Type**: task
- **Status**: done
- **Priority**: medium
- **Labels**: [tests, conformance]
- **Assignee**: red-proof
- **Related**: [ADR 0001](../adr/0001-spec-driven-dynamic-api-access.md), [ADR 0002](../adr/0002-idempotent-apply-explicit-delete.md), [ADR 0003](../adr/0003-idempotent-export-import-round-trip.md), [ADR 0004](../adr/0004-full-spec-object-coverage.md), [ADR 0005](../adr/0005-deduced-relationships-from-admin-guide.md)
- **Related code**: [`pkg/manifest/live_conformance_test.go`](../../pkg/manifest/live_conformance_test.go), [`pkg/manifest/live_env_test.go`](../../pkg/manifest/live_env_test.go), [`cmd/fetch.go`](../../cmd/fetch.go), [`pkg/manifest/conformance_roundtrip_subsets_test.go`](../../pkg/manifest/conformance_roundtrip_subsets_test.go)
- **Closing commits**: `04414f6`

## Summary

Distinguish attempted reads from successful reads and check the content of each returned relationship.

## Details

Audit finding 19 at `738def5`.

The suite can count 404 or 501 as success and match relationship totals despite different members. The live export uses a different normalization call from the CLI. A fast failed fetch can pass the request budget check.

## Acceptance Criteria

- [x] Report successful, unavailable, forbidden and failed reads separately. Partial failures are visible in the results.
- [x] Check seeded relationship identities and payloads, not just totals. Use the same `NormalizeExport` path as the CLI.
- [x] A large-realm fetch with an error or incomplete required reads fails the cost check.
- [x] Report which types actually round-trip and distinguish a pre-populated destination from an empty one.

## Out of Scope

- Changing product behavior to obtain a passing test result.

## Notes

Verified by `TestLiveCostUnavailable`, `TestLive_FetchCostOfLargeRealm`, `TestLive_RelationshipKindsMatchDirectReads`, `TestLive_EveryRealmGetOperationInvokes`.

All 11 live tests passed. The cost check used the disposable `master` realm, not a production-scale fixture. It identified 16 unavailable reads and no failed required reads.
