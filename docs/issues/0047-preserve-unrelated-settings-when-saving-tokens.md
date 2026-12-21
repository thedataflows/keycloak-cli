---
type: Issue
title: Preserve unrelated settings when saving tokens
description: "A token update can erase another setting in a file with mixed line endings."
tags: [issue, audit, auth]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0047: Preserve unrelated settings when saving tokens

- **Type**: bug
- **Status**: in-progress
- **Priority**: high
- **Labels**: [audit, auth]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#environment-setup)
- **Related code**: [`pkg/auth/internal/envfile.go:28–69`](../../pkg/auth/internal/envfile.go#L28-L69), [`pkg/auth/internal/service.go:181–185`](../../pkg/auth/internal/service.go#L181-L185)
- **Closing commits**: none

## Summary

A token update can erase another setting in a file with mixed line endings.

## Details

Use a token assignment ending in LF followed by `KEEP=yes` ending in CRLF. One CRLF makes the writer split only on CRLF. It treats both assignments as one line and replaces them together. Split at every LF and preserve unrelated lines and their endings.

## Acceptance Criteria

- [ ] Renew both token values in mixed LF and CRLF files. Unrelated settings before, between and after them remain byte-for-byte unchanged.
- [ ] Test a missing final newline and uniform LF and CRLF files. Keep the existing protected file replacement and pair update.

## Out of Scope

- Changing the environment file format or the grant flow.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
