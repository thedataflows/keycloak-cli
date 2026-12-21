---
type: Issue
title: Respect cancellation and token rotation while waiting for renewal
description: "A waiting renewal can outlive its caller or reuse a refresh token another process has already replaced."
tags: [issue, audit, auth]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0063: Respect cancellation and token rotation while waiting for renewal

- **Type**: bug
- **Status**: in-progress
- **Priority**: high
- **Labels**: [audit, auth]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#environment-setup)
- **Related code**: [`pkg/auth/internal/service.go:148–186`](../../pkg/auth/internal/service.go#L148-L186), [`pkg/auth/internal/envfile.go:15–24`](../../pkg/auth/internal/envfile.go#L15-L24), [`pkg/auth/internal/lock_unix.go:10–12`](../../pkg/auth/internal/lock_unix.go#L10-L12), [`pkg/kcapi/runtime.go:78–84`](../../pkg/kcapi/runtime.go#L78-L84), [`pkg/auth/internal/audit_renewal_test.go:19–57`](../../pkg/auth/internal/audit_renewal_test.go#L19-L57)
- **Closing commits**: none

## Summary

A waiting renewal can outlive its caller or reuse a refresh token another process has already replaced.

## Details

Both the process mutex and file lock block without observing cancellation. Two commands can read the same old pair before either locks. The second then sends the old refresh token even after the first saves a new pair. Allow cancellation while waiting and recheck file-backed state under the lock for the same server and realm.

## Acceptance Criteria

- [ ] A cancelled waiter returns before the held process or file lock is released and makes no token request.
- [ ] Two processes starting from the same file with a single-use refresh token can share the renewed pair without password fallback.
- [ ] Do not override explicit process credentials or reuse a pair for a different server or realm.

## Out of Scope

- Sharing credentials between unrelated workspaces.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
