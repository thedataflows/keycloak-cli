---
type: Issue
title: Verify relationship reads and conflicts before reporting success
description: "A failed membership read can lead to a write. An unrelated conflict can then look like success."
tags: [issue, audit, apply]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0045: Verify relationship reads and conflicts before reporting success

- **Type**: bug
- **Status**: in-progress
- **Priority**: high
- **Labels**: [audit, apply]
- **Assignee**: lead
- **Related**: [ADR 0002](../adr/0002-idempotent-apply-explicit-delete.md), [Command reference](../../README.md#upload)
- **Related code**: [`pkg/manifest/apply.go:540–555`](../../pkg/manifest/apply.go#L540-L555), [`pkg/manifest/apply.go:600–632`](../../pkg/manifest/apply.go#L600-L632), [`pkg/manifest/fetch_relationships.go:102–109`](../../pkg/manifest/fetch_relationships.go#L102-L109), [`pkg/manifest/admin_test.go:101–124`](../../pkg/manifest/admin_test.go#L101-L124)
- **Closing commits**: none

## Summary

A failed membership read can lead to a write. An unrelated conflict can then look like success.

## Details

An HTTP 500 from the groups lookup is discarded and the empty result is cached. An ordinary addition then sends a PUT. Even after a successful empty list, any 409 becomes `unchanged` outside reconciliation. The existing duplicate test returns an empty list and a conflict. Propagate failed reads and verify membership after a conflict.

## Acceptance Criteria

- [ ] A failed lookup returns a failed result and sends no write for that relationship. A successful empty read still allows creation.
- [ ] A 409 followed by a missing link or failed verification is not success. A fresh read that confirms the link avoids a duplicate write.
- [ ] Exercise both ordinary and reconciled requests, including two links sharing a failed lookup.

## Out of Scope

- Changing explicitly requested DELETE behavior or treating a missing read operation as an HTTP error.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
