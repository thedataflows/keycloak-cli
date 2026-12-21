---
type: Issue
title: Apply the request timeout to automatic token requests
description: "Bound automatic token refresh and password fallback before a raw API request."
tags: [issue, audit, auth]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0060: Apply the request timeout to automatic token requests

- **Type**: bug
- **Status**: done
- **Priority**: high
- **Labels**: [audit, auth]
- **Assignee**: lead
- **Related**: [Diagnostic record](../aegis/work/2026-12-20-followups/audit-observations.md#three-findings-from-the-original-reviewer-reports), [Command reference](../../README.md#global-flags)
- **Related code**: [`pkg/kcapi/runtime.go:67–84`](../../pkg/kcapi/runtime.go#L67-L84), [`pkg/kcapi/invoke.go:152–157`](../../pkg/kcapi/invoke.go#L152-L157), [`pkg/auth/internal/service.go:168–179`](../../pkg/auth/internal/service.go#L168-L179), [`cmd/invoke.go:64–65`](../../cmd/invoke.go#L64-L65)
- **Closing commits**: `daa6270`, `e5d25c1`

## Summary

Bound automatic token refresh and password fallback before a raw API request.

## Details

With `--timeout 400ms` and an expired or missing access token, authorization runs before the timed API client sends its request. The earlier recording transport saw no deadline on either grant. A stalled login can hold up the command. Give each exchange a deadline and honor earlier cancellation.

## Acceptance Criteria

- [x] Record a bounded refresh request and password fallback with a 400 ms limit. A stalled token response stops within a bounded test interval.
- [x] An earlier caller cancellation stops the exchange. A valid cached token needs no exchange.
- [x] A successful login still gives the API request its own budget.

## Out of Scope

- Changing token lifetimes, grant selection or stored credentials.

## Notes

Repository audit at `1687f8f`. The linked diagnostic record describes earlier test runs. No new test ran in this audit.
