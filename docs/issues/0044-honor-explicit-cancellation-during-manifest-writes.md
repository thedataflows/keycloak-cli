---
type: Issue
title: Honor explicit cancellation during manifest writes
description: "A library caller that cancels an upload can still send later writes when a positive timeout is set."
tags: [issue, audit, apply]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0044: Honor explicit cancellation during manifest writes

- **Type**: bug
- **Status**: done
- **Priority**: high
- **Labels**: [audit, apply]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#global-flags)
- **Related code**: [`pkg/manifest/apply.go:1747–1759`](../../pkg/manifest/apply.go#L1747-L1759), [`pkg/manifest/apply.go:730–783`](../../pkg/manifest/apply.go#L730-L783), [`pkg/manifest/apply.go:608–609`](../../pkg/manifest/apply.go#L608-L609), [`pkg/manifest/apply_internal_test.go:124–144`](../../pkg/manifest/apply_internal_test.go#L124-L144), [`pkg/mcpserver/server.go:157–167`](../../pkg/mcpserver/server.go#L157-L167)
- **Closing commits**: `f1ff0eb`, `1720da7`

## Summary

A library caller that cancels an upload can still send later writes when a positive timeout is set.

## Details

Cancel a context created with `context.WithCancel` before applying a user or between two operations. The helper strips cancellation as well as the deadline and starts a fresh timeout. The existing test covers independence from a parent deadline, not a caller that explicitly stops the work. Preserve that distinction and stop scheduling requests on explicit cancellation.

## Acceptance Criteria

- [x] A pre-cancelled call sends no write. Cancelling during a batch prevents subsequent writes, even with continue-on-error.
- [x] A waiting request stops on explicit cancellation. The caller can identify cancellation in the returned error.
- [x] Keep the tested per-operation timeout behavior and context values.
- [x] Cancel a queued `kc_apply` before it acquires the service lock. No write starts when the lock becomes available.

## Out of Scope

- Undoing completed requests or imposing one timeout on the whole command.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
