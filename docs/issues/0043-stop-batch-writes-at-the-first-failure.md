---
type: Issue
title: Stop batch writes at the first failure
description: "Stop sending later writes after a failed relationship or final realm update unless the caller requests `--continue-on-error`."
tags: [issue, audit, apply]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0043: Stop batch writes at the first failure

- **Type**: bug
- **Status**: in-progress
- **Priority**: high
- **Labels**: [audit, apply]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#upload), [ADR 0002](../adr/0002-idempotent-apply-explicit-delete.md)
- **Related code**: [`pkg/manifest/apply.go:227–247`](../../pkg/manifest/apply.go#L227-L247), [`pkg/manifest/apply.go:302–311`](../../pkg/manifest/apply.go#L302-L311), [`pkg/manifest/apply.go:577–642`](../../pkg/manifest/apply.go#L577-L642), [`pkg/manifest/apply.go:154–160`](../../pkg/manifest/apply.go#L154-L160)
- **Closing commits**: none

## Summary

Stop sending later writes after a failed relationship or final realm update unless the caller requests `--continue-on-error`.

## Details

Give upload two independent membership changes. Let the first write return 500. The helper sends the second request before the caller checks the first result. Reconciliation can omit that second write from the report. The final realm pass and relationship delete batch also check failures only after the loop. Check the result inside each batch before starting the next operation.

## Acceptance Criteria

- [ ] For normal upload, reconciliation, relationship deletion and two deferred realm updates, a first failure prevents the next write by default.
- [ ] With `--continue-on-error`, independent work proceeds. The report lists each attempt once and counts each failure.
- [ ] Both modes retain existing access when its replacement fails.

## Out of Scope

- Rolling back successful writes made before the first error.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
