---
type: Issue
title: "ISSUE 0034: Prove export and import round trips"
description: "Verify that exports can restore the selected objects and relationships without changing the source."
tags: [issue, conformance, round-trip]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0034: Prove export and import round trips

- **Type**: task
- **Status**: in-progress
- **Priority**: high
- **Labels**: [conformance, round-trip]
- **Assignee**: replay-proof
- **Related**: [ADR 0003](../adr/0003-idempotent-export-import-round-trip.md)
- **Related code**: [`pkg/manifest/conformance_roundtrip_each_type_test.go`](../../pkg/manifest/conformance_roundtrip_each_type_test.go)
- **Closing commits**: none

## Summary

Verify that exports can restore the selected objects and relationships without changing the source.

## Details

Run the offline checks with the Keycloak 26.6.2 and 26.7.4 specs.
Use the resource inventory for each spec. Test individual types and mixed subsets, including relationships. Distinguish a new destination from one that already contains matching objects.

## Acceptance Criteria

- [ ] Account for each object type in each spec. Test each applicable type and state the spec constraint for any type that cannot be replayed. Do not count exclusions as passes.
- [ ] Fetch, apply the export to its source, then fetch again. For each tested type and mixed subset, the two exports are equal, with zero creates and zero failures on apply.
- [ ] Apply exports to an empty destination with any required parents supplied explicitly. Fetch the same selection and compare canonical exports, including writable fields and relationship identities and payloads.

## Out of Scope

- Restricting supported types to a fixed test list or changing an ADR to allow lost data.
