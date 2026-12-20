---
type: Issue
title: "ISSUE 0023: Save renewed token pairs together"
description: "Preserve unrelated environment settings and keep the access and refresh tokens from the same renewal."
tags: [issue, auth, concurrency]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0023: Save renewed token pairs together

- **Type**: bug
- **Status**: done
- **Priority**: high
- **Labels**: [auth, concurrency]
- **Assignee**: red-io
- **Related**: none
- **Related code**: [`pkg/auth/internal/service.go`](../../pkg/auth/internal/service.go), [`pkg/auth/internal/envfile.go`](../../pkg/auth/internal/envfile.go), [`pkg/auth/auth_test.go`](../../pkg/auth/auth_test.go)
- **Closing commits**: `04414f6`

## Summary

Preserve unrelated environment settings and keep the access and refresh tokens from the same renewal.

## Details

Audit finding 12 at `738def5`.

Parallel requests can renew an expired token at the same time. Each writer updates the file twice. Reading during truncation can lose other settings, and interleaved writes can mix tokens.

## Acceptance Criteria

- [x] Two simultaneous requests with expired credentials cause one renewal after a recheck.
- [x] The environment file keeps its unrelated setting, the matching token pair and mode `0600`.
- [x] Writers sharing the file cannot expose a partially written replacement or lose settings.

## Out of Scope

- Changing the authentication grants or credential sources.

## Notes

Verified by `TestAuditConcurrentTokenRenewal`, `TestAuditAdminTokenRejectsPartialPair`.
