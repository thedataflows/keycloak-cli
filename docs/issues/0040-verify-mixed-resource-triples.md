---
type: Issue
title: Verify mixed resource triples
description: Extend the existing export and import cases to all selections of three distinct types.
tags: [issue, round-trip]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0040: Verify mixed resource triples

- **Type**: task
- **Status**: done
- **Priority**: low
- **Labels**: [round-trip]
- **Assignee**: lead
- **Related**: [ADR 0003](../adr/0003-idempotent-export-import-round-trip.md)
- **Related code**: [`pkg/manifest/`](../../pkg/manifest/)
- **Closing commits**: `6b503de`

## Summary

Extend the existing export and import cases to all selections of three distinct types.

## Details

Use the same 11 types as TestConformance_RoundTripSubsets and TestADR3MixedSubsetsOnEmptyServer. Count selections before adding prerequisites.

## Acceptance Criteria

- [x] Exercise all 165 unique triples once per destination and spec. Keep all 11 singles, 55 pairs and six additional fresh destination cases.
- [x] For each of 26.6.2 and 26.7.4, verify 231 selections on populated destinations and 237 cases on fresh destinations. Report distinct expanded sets separately.
- [x] Compare canonical resources and relationships, including identities and payloads. Check the source again. On fresh destinations, supply prerequisites, load the serialized export and verify zero repeat writes.

## Out of Scope

- Selections of four or more requested types and new resource types.

## Notes

`TestConformance_RoundTripSubsets` and `TestADR3MixedSubsetsOnEmptyServer` passed on both specs. The 231 selections gave 184 distinct sets after adding prerequisites. Including the six fixed cases gave 237 fresh cases and 185 distinct sets. See the [verification report](../adr/followups-2026-12-20.md).
