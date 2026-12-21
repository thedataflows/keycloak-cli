---
type: Issue
title: Exclude lookup objects from relationship-only comparisons
description: "Compare only the resources requested by the manifest, not extra objects fetched to resolve link endpoints."
tags: [issue, audit, compare]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0068: Exclude lookup objects from relationship-only comparisons

- **Type**: bug
- **Status**: done
- **Priority**: medium
- **Labels**: [audit, compare]
- **Assignee**: lead
- **Related**: [Diagnostic record](../aegis/work/2026-12-20-followups/audit-observations.md#three-findings-from-the-original-reviewer-reports), [Command reference](../../README.md#compare)
- **Related code**: [`pkg/manifest/compare.go:39–67`](../../pkg/manifest/compare.go#L39-L67), [`pkg/manifest/compare.go:74–92`](../../pkg/manifest/compare.go#L74-L92), [`cmd/compare.go:49–59`](../../cmd/compare.go#L49-L59)
- **Closing commits**: `f1ff0eb`

## Summary

Compare only the resources requested by the manifest, not extra objects fetched to resolve link endpoints.

## Details

The earlier offline test applied group `devs` and its default-group link. Both together matched. With only the link, the same state had zero missing or extra links but an unexpected group. The filter excludes owners and nested types, not all lookup-only endpoints. Filter after resolving names and IDs.

## Acceptance Criteria

- [x] On both bundled specs the link-only case matches, and the same request with the group included still matches.
- [x] Removing or changing that link fails the comparison. Extra copies of an explicitly requested resource remain visible.
- [x] A failed required read remains an error.

## Out of Scope

- Ignoring differences in explicitly selected resources or relationships.

## Notes

Repository audit at `1687f8f`. The linked diagnostic record describes earlier test runs. No new test ran in this audit.
