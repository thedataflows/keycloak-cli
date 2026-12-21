---
type: Issue
title: Give each HTTP request its own timeout
description: "A page or a write can time out even when no individual request exceeds the configured limit."
tags: [issue, audit, fetch]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0064: Give each HTTP request its own timeout

- **Type**: bug
- **Status**: done
- **Priority**: high
- **Labels**: [audit, fetch]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#global-flags)
- **Related code**: [`pkg/manifest/fetch.go:850–857`](../../pkg/manifest/fetch.go#L850-L857), [`pkg/kcapi/runtime.go:231–259`](../../pkg/kcapi/runtime.go#L231-L259), [`pkg/kcapi/runtime.go:146–162`](../../pkg/kcapi/runtime.go#L146-L162), [`pkg/manifest/apply.go:730–783`](../../pkg/manifest/apply.go#L730-L783), [`pkg/manifest/apply.go:1747–1759`](../../pkg/manifest/apply.go#L1747-L1759)
- **Closing commits**: `e5d25c1`, `f1ff0eb`

## Summary

A page or a write can time out even when no individual request exceeds the configured limit.

## Details

One context covers a complete page walk. Another covers lookup and update together. Three 150 ms pages can exceed a 400 ms limit although each page fits. Start the timeout for each actual HTTP request while preserving caller cancellation.

## Acceptance Criteria

- [x] Use a controlled server to complete several pages, keyed reads and a lookup plus write whose total exceeds the limit but whose individual requests fit.
- [x] A single slow request fails. An explicitly cancelled caller does not start another page or write.

## Out of Scope

- Giving the entire command a fixed time budget.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
