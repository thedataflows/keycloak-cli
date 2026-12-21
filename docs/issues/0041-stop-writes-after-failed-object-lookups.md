---
type: Issue
title: Stop writes after failed object lookups
description: "A failed item read can result in a create or update. A delete preflight also ignores errors."
tags: [issue, audit, apply]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0041: Stop writes after failed object lookups

- **Type**: bug
- **Status**: in-progress
- **Priority**: high
- **Labels**: [audit, apply]
- **Assignee**: lead
- **Related**: [ADR 0002](../adr/0002-idempotent-apply-explicit-delete.md)
- **Related code**: [`pkg/manifest/apply.go:1605–1649`](../../pkg/manifest/apply.go#L1605-L1649), [`pkg/manifest/apply.go:1687–1696`](../../pkg/manifest/apply.go#L1687-L1696), [`pkg/manifest/apply.go:749–783`](../../pkg/manifest/apply.go#L749-L783), [`pkg/manifest/apply.go:257–267`](../../pkg/manifest/apply.go#L257-L267), [`pkg/kcapi/runtime.go:403–420`](../../pkg/kcapi/runtime.go#L403-L420)
- **Closing commits**: none

## Summary

A failed item read can result in a create or update. A delete preflight also ignores errors.

## Details

Return 404 for a user name, find Alice in the list, then return 403 or 500 for her ID. The second error is discarded and the empty result allows a PUT. A malformed first item response can also pass the narrow error check and look absent. Propagate actual read errors, including the first pass that locates parents before deleting children.

## Acceptance Criteria

- [ ] No POST, PUT or DELETE for a resource after a failed or malformed item read. Report the failed lookup in both continuation modes.
- [ ] A failed parent lookup prevents dependent deletes and reports the cause, even if a later GET would succeed.
- [ ] Preserve collection fallback on a genuine 404 and the route for types without a single GET.

## Out of Scope

- Adding rollback of already completed operations.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
