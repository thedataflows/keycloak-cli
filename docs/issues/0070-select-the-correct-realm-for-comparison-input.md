---
type: Issue
title: Select the correct realm for comparison input
description: "Mixed input can produce false missing objects. Escaped realm names can also look like two different realms."
tags: [issue, audit, compare]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0070: Select the correct realm for comparison input

- **Type**: bug
- **Status**: in-progress
- **Priority**: medium
- **Labels**: [audit, compare]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#compare)
- **Related code**: [`cmd/compare.go:40–49`](../../cmd/compare.go#L40-L49), [`cmd/compare.go:73–116`](../../cmd/compare.go#L73-L116), [`pkg/manifest/compare.go:23–29`](../../pkg/manifest/compare.go#L23-L29), [`pkg/manifest/manifest.go:801–807`](../../pkg/manifest/manifest.go#L801-L807), [`pkg/kcapi/relationships.go:278–289`](../../pkg/kcapi/relationships.go#L278-L289)
- **Closing commits**: none

## Summary

Mixed input can produce false missing objects. Escaped realm names can also look like two different realms.

## Details

For users in A and B the error recommends `--realm A`, but comparison sends both expected users to a read of A. Also, a path beginning with `team%20one/` is compared literally with the realm `team one`. Decode a path segment once and select the matching input before comparison.

## Acceptance Criteria

- [ ] For mixed resources and links, selecting A compares only A. No selection asks for a realm. An absent selection cannot return a false match.
- [ ] Infer `team one` for a relationship alone or with a resource from the same realm. Do not double-decode path values.

## Out of Scope

- Comparing multiple servers in one command.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
