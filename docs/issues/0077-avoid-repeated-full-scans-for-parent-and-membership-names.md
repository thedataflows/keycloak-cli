---
type: Issue
title: Avoid repeated full scans for parent and membership names
description: "Large uploads and comparisons repeatedly scan the same objects even after collection reads are cached."
tags: [issue, audit, performance]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0077: Avoid repeated full scans for parent and membership names

- **Type**: task
- **Status**: in-progress
- **Priority**: medium
- **Labels**: [audit, performance]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#upload), [Command reference](../../README.md#compare)
- **Related code**: [`pkg/manifest/compare.go:100–133`](../../pkg/manifest/compare.go#L100-L133), [`pkg/manifest/references.go:205–231`](../../pkg/manifest/references.go#L205-L231), [`pkg/manifest/references.go:450–463`](../../pkg/manifest/references.go#L450-L463), [`pkg/manifest/apply.go:409–419`](../../pkg/manifest/apply.go#L409-L419), [`pkg/manifest/apply.go:1497–1531`](../../pkg/manifest/apply.go#L1497-L1531)
- **Closing commits**: none

## Summary

Large uploads and comparisons repeatedly scan the same objects even after collection reads are cached.

## Details

With 10,000 users and 10,000 named memberships, the ambiguity loop alone can examine 100 million entries. Parent ordering and comparison depth also scan the entire input per reference or nested resource. These are loop counts, not timings. Index candidates by scope and name or ID, retaining duplicate counts.

## Acceptance Criteria

- [ ] Use bounded operation counts or benchmarks for increasing sibling and membership counts. Show that unique names no longer require a full scan for each item.
- [ ] Preserve ambiguous-name errors, parent ordering, cycle handling and same-name children of different parents.

## Out of Scope

- Global caches, speculative parallelism or changing API request limits.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
