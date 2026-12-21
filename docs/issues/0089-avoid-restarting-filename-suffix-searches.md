---
type: Issue
title: Avoid restarting filename suffix searches
description: "Many same-name roles require a growing number of filename probes during directory export."
tags: [issue, audit, output]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0089: Avoid restarting filename suffix searches

- **Type**: task
- **Status**: in-progress
- **Priority**: low
- **Labels**: [audit, output]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#fetch)
- **Related code**: [`pkg/output/output.go:352–363`](../../pkg/output/output.go#L352-L363), [`pkg/output/output.go:424–435`](../../pkg/output/output.go#L424-L435), [`pkg/kcapi/identity.go:31–37`](../../pkg/kcapi/identity.go#L31-L37)
- **Closing commits**: none

## Summary

Many same-name roles require a growing number of filename probes during directory export.

## Details

For 1,000 `reader` roles under different clients in one realm, the role identifier is the name. Restarting at suffix one takes about 500,000 probes. This is a count from the loop, not a timing measurement. Remember the next suffix per base and keep the global collision check.

## Acceptance Criteria

- [ ] Assign distinct names for repeated roles and for an input already ending in `-1`. Preserve deterministic names for the same order.
- [ ] Count probes or use a bounded benchmark to show that doubling a repeated base no longer quadruples the work.

## Out of Scope

- Changing role identity or the manifest format.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
