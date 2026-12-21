---
type: Issue
title: Set the expiry of client credentials tokens
description: "A caller can reuse an expired token because the returned OAuth token lacks an absolute expiry."
tags: [issue, audit, auth]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0083: Set the expiry of client credentials tokens

- **Type**: bug
- **Status**: in-progress
- **Priority**: medium
- **Labels**: [audit, auth]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#environment-setup)
- **Related code**: [`pkg/auth/internal/service.go:89–105`](../../pkg/auth/internal/service.go#L89-L105), [`vendor/golang.org/x/oauth2/token.go:45–57`](../../vendor/golang.org/x/oauth2/token.go#L45-L57), [`vendor/golang.org/x/oauth2/token.go:138–152`](../../vendor/golang.org/x/oauth2/token.go#L138-L152), [`pkg/auth/auth_test.go:100–145`](../../pkg/auth/auth_test.go#L100-L145)
- **Closing commits**: none

## Summary

A caller can reuse an expired token because the returned OAuth token lacks an absolute expiry.

## Details

A successful client credentials reply with `expires_in: 300` is decoded directly. The token library stores that duration but uses `Expiry` for its validity check. Set the absolute expiry from a positive lifetime when the reply is received.

## Acceptance Criteria

- [ ] A 300-second reply produces an expiry about five minutes after issuance. Check validity using a controlled time or adjusted expiry.
- [ ] A missing lifetime retains the documented zero-expiry behavior. Access token and token type stay unchanged.

## Out of Scope

- Changing the password grant or requesting new tokens in a background process.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
