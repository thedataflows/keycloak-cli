---
type: Issue
title: Preserve password bytes and identify rejected logins
description: "Automatic login trims significant spaces. A rejected grant can then be reported as a network error."
tags: [issue, audit, auth]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0082: Preserve password bytes and identify rejected logins

- **Type**: bug
- **Status**: done
- **Priority**: medium
- **Labels**: [audit, auth]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#environment-setup)
- **Related code**: [`pkg/auth/internal/service.go:168–179`](../../pkg/auth/internal/service.go#L168-L179), [`pkg/auth/internal/service.go:212–235`](../../pkg/auth/internal/service.go#L212-L235), [`pkg/kcapi/invoke.go:152–154`](../../pkg/kcapi/invoke.go#L152-L154), [`pkg/kcapi/errors.go:114–159`](../../pkg/kcapi/errors.go#L114-L159)
- **Closing commits**: `daa6270`, `e5d25c1`

## Summary

Automatic login trims significant spaces. A rejected grant can then be reported as a network error.

## Details

A configured password ending with a space is trimmed by the helper for names and realms. A wrapped OAuth rejection is not a typed API error and falls back to status zero. Read the password unchanged and classify an authentication rejection separately from a transport failure.

## Acceptance Criteria

- [x] A local test endpoint receives leading and trailing spaces unchanged for both supported password variables. Keep the existing precedence.
- [x] A rejected grant matches `ErrAuth` with its HTTP status. A connection failure stays a network error. Neither error includes credentials.

## Out of Scope

- Adding new authentication methods.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
