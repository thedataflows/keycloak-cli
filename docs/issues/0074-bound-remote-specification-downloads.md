---
type: Issue
title: Bound remote specification downloads
description: "Apply the library timeout when constructing a client from a specification URL."
tags: [issue, audit, kcapi]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0074: Bound remote specification downloads

- **Type**: bug
- **Status**: in-progress
- **Priority**: medium
- **Labels**: [audit, kcapi]
- **Assignee**: lead
- **Related**: [ADR 0001](../adr/0001-spec-driven-dynamic-api-access.md)
- **Related code**: [`pkg/kcapi/kcapi.go:76–106`](../../pkg/kcapi/kcapi.go#L76-L106), [`pkg/kcapi/kcapi.go:195–215`](../../pkg/kcapi/kcapi.go#L195-L215)
- **Closing commits**: none

## Summary

Apply the library timeout when constructing a client from a specification URL.

## Details

Call `New` with `SpecSource.URL`, no custom HTTP client and a short timeout. A server that accepts the request and never responds can block construction. The initial fetch uses a background context and the default client before the configured client exists. Resolve the client first and reuse it for the initial fetch. The 32 MiB reader can also accept a complete prefix of a larger response. Read one extra byte to detect overflow.

## Acceptance Criteria

- [ ] A stalled initial GET fails within the configured budget. A zero timeout selects the normal default.
- [ ] A supplied HTTP client is still used. Local paths and raw specifications require no HTTP requests.
- [ ] A normal initial fetch and a subsequent reload both succeed.
- [ ] A valid document padded to 32 MiB plus one byte fails explicitly. No truncated document replaces the active spec on reload.

## Out of Scope

- Changing CLI specification paths or adding a retry policy.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
