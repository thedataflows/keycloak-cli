---
type: Issue
title: "ISSUE 0034: Prove export and import round trips"
description: "Verify that exports can restore the selected objects and relationships without changing the source."
tags: [issue, conformance, round-trip]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0034: Prove export and import round trips

- **Type**: task
- **Status**: done
- **Priority**: high
- **Labels**: [conformance, round-trip]
- **Assignee**: replay-proof
- **Related**: [ADR 0003](../adr/0003-idempotent-export-import-round-trip.md)
- **Related code**: [`pkg/manifest/conformance_roundtrip_each_type_test.go`](../../pkg/manifest/conformance_roundtrip_each_type_test.go)
- **Closing commits**: `928cd3b`

## Summary

Verify that exports can restore the selected objects and relationships without changing the source.

## Details

Run the offline checks with the Keycloak 26.6.2 and 26.7.4 specs.
Use the resource inventory for each spec. Test individual types and mixed subsets, including relationships. Distinguish a new destination from one that already contains matching objects.

## Acceptance Criteria

- [x] Account for each object type in each spec. Test each applicable type and state the spec constraint for any type that cannot be replayed. Do not count exclusions as passes.
- [x] Fetch, apply the export to its source, then fetch again. For each tested type and mixed subset, the two exports are equal, with zero creates and zero failures on apply.
- [x] Apply exports to an empty destination with any required parents supplied explicitly. Fetch the same selection and compare canonical exports, including writable fields and relationship identities and payloads.

## Out of Scope

- Restricting supported types to a fixed test list or changing an ADR to allow lost data.

## Notes

Each spec had 29 directly replayed types. The tests compared all 66 selections on pre-populated servers and 72 cases on fresh targets with explicit prerequisites. The report lists each other contract by category.

Tests: `TestConformance_RoundTripEachType`, `TestConformance_RoundTripSubsets`, `TestADR3MixedSubsetsOnEmptyServer`, `TestADR3ExecutionReplay`, `TestADR3ExecutionConfigRoundTrip`, `TestADR3WritableSettings`, `TestADR3AllRelationshipKinds`.

See the [ADR conformance report](../adr/conformance-2026-12-20.md) for the commands, results and limits.
