---
type: Issue
title: "ISSUE 0035: Prove full resource contract coverage"
description: "Verify that every resource in the supplied spec has a contract, including resources without relationships."
tags: [issue, conformance, discovery]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0035: Prove full resource contract coverage

- **Type**: task
- **Status**: done
- **Priority**: high
- **Labels**: [conformance, discovery]
- **Assignee**: contracts-proof
- **Related**: [ADR 0004](../adr/0004-full-spec-object-coverage.md)
- **Related code**: [`pkg/kcapi/conformance_contract_coverage_test.go`](../../pkg/kcapi/conformance_contract_coverage_test.go)
- **Closing commits**: `928cd3b`

## Summary

Verify that every resource in the supplied spec has a contract, including resources without relationships.

## Details

Run the offline checks with the Keycloak 26.6.2 and 26.7.4 specs.
Build the expected inventory from the raw spec independently of the contract builder. Distinguish actions from resources. Live collection availability does not establish contract coverage.

## Acceptance Criteria

- [x] Compare each spec inventory with the discovered contracts. List each missing resource and cause and fail the test if any contract is missing.
- [x] Add a resource with no parent or child to a copy of the spec. Verify discovery, fetch and apply against a fake server without a product code change or a registry entry for the new type.
- [x] Fetch and apply handle requested resource types or report why they cannot. The checks reject silent omissions and a fixed list of supported types.

## Out of Scope

- Treating an HTTP response from a disabled feature as proof that a resource contract is missing.

## Notes

The raw inventories contained 75 and 76 resource contracts, with zero missing. The new, independent collection worked without a realm. Live HTTP errors are separate from contract coverage.

Tests: `TestConformance_EverySpecResourceHasAContract`, `TestADR0004IndependentResource`, `TestADR0004UnsupportedOperationsAreReported`, `TestADR0004ClientDepthAuthorizationCollections`.

See the [ADR conformance report](../adr/conformance-2026-12-20.md) for the commands, results and limits.
