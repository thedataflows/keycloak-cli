---
type: Issue
title: Keep relationships of retained objects in the delete plan
description: "Delete a listed link when both endpoints stay. Report successful removals as deletions."
tags: [issue, audit, apply]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0061: Keep relationships of retained objects in the delete plan

- **Type**: bug
- **Status**: in-progress
- **Priority**: high
- **Labels**: [audit, apply]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#upload)
- **Related code**: [`pkg/manifest/apply.go:140–175`](../../pkg/manifest/apply.go#L140-L175), [`pkg/manifest/apply.go:445–467`](../../pkg/manifest/apply.go#L445-L467), [`pkg/manifest/apply.go:479–506`](../../pkg/manifest/apply.go#L479-L506), [`pkg/manifest/apply.go:600–621`](../../pkg/manifest/apply.go#L600-L621), [`pkg/output/output.go:172–184`](../../pkg/output/output.go#L172-L184), [`pkg/manifest/manifest.go:535–543`](../../pkg/manifest/manifest.go#L535-L543)
- **Closing commits**: none

## Summary

Delete a listed link when both endpoints stay. Report successful removals as deletions.

## Details

A delete run lists the built-in `account` client and its default-scope link, but not the realm. The plan assumes the client will go, skips the link, then keeps the client. Include only objects scheduled for deletion in the skip set. Also use the actual DELETE operation to choose the action: without global delete, successful removals currently say `applied`.

## Acceptance Criteria

- [ ] The retained built-in client gets no DELETE. Its listed link to a retained scope gets exactly one DELETE.
- [ ] Explicit, reconciled and global relationship removals report `deleted` on 204 and `not-found` on 404. Additions still report `applied`.
- [ ] A link that will disappear with its deleted owner remains skipped.

## Out of Scope

- Deleting built-in objects or unrelated links.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
