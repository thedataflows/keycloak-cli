---
type: Issue
title: Use the same request checks before and during invocation
description: "An offline call check can approve a request that fails before dispatch."
tags: [issue, audit, kcapi]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0079: Use the same request checks before and during invocation

- **Type**: bug
- **Status**: in-progress
- **Priority**: medium
- **Labels**: [audit, kcapi]
- **Assignee**: lead
- **Related**: [ADR 0001](../adr/0001-spec-driven-dynamic-api-access.md)
- **Related code**: [`pkg/kcapi/contracts.go:196–223`](../../pkg/kcapi/contracts.go#L196-L223), [`pkg/kcapi/invoke.go:115–137`](../../pkg/kcapi/invoke.go#L115-L137), [`pkg/kcapi/invoke.go:408–421`](../../pkg/kcapi/invoke.go#L408-L421), [`pkg/kcapi/invoke.go:574–614`](../../pkg/kcapi/invoke.go#L574-L614), [`pkg/kcapi/runtime.go:733–746`](../../pkg/kcapi/runtime.go#L733-L746)
- **Closing commits**: none

## Summary

An offline call check can approve a request that fails before dispatch.

## Details

A GET body on a route with no request body passes schema checks but fails encoding. A dot-only path value fails path construction, which preflight skips. Reuse the same path and body preparation without making a network request.

## Acceptance Criteria

- [ ] Check a forbidden GET body, a dot segment, an invalid form and non-string text. Preflight and invocation reject each, with zero requests.
- [ ] The same valid calls pass both paths without changing caller data.

## Out of Scope

- Calling Keycloak during validation.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
