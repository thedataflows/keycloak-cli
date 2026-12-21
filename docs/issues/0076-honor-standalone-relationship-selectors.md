---
type: Issue
title: Honor standalone relationship selectors
description: "The parser recognizes `relationships` but can return an empty result without reading any memberships."
tags: [issue, audit, fetch]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0076: Honor standalone relationship selectors

- **Type**: bug
- **Status**: in-progress
- **Priority**: medium
- **Labels**: [audit, fetch]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#fetch)
- **Related code**: [`pkg/manifest/fetch.go:127–128`](../../pkg/manifest/fetch.go#L127-L128), [`pkg/manifest/fetch.go:235–269`](../../pkg/manifest/fetch.go#L235-L269), [`pkg/manifest/fetch.go:952–967`](../../pkg/manifest/fetch.go#L952-L967), [`pkg/manifest/audit_fetch_test.go:99–107`](../../pkg/manifest/audit_fetch_test.go#L99-L107)
- **Closing commits**: none

## Summary

The parser recognizes `relationships` but can return an empty result without reading any memberships.

## Details

With `resources: relationships` and depth zero or one the outer condition accepts the selector. The inner branch checks only the separate flag or a depth over one. Use the parsed selection in the explicit branch.

## Acceptance Criteria

- [ ] Both spellings, `relationship` and `relationships`, return the fixture memberships at depths zero and one without the additional flag.
- [ ] Mixed `user,relationships` has the same scope as a user selection with the flag. Filtering to zero users still returns no links.

## Out of Scope

- Changing implicit traversal at larger depths.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
