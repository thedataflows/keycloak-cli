---
type: Issue
title: "ISSUE 0029: Keep one spec snapshot for each request"
description: "Use one spec and runtime pair through authorization of the operation and all pages of its response."
tags: [issue, spec, concurrency, mcp]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0029: Keep one spec snapshot for each request

- **Type**: bug
- **Status**: done
- **Priority**: medium
- **Labels**: [spec, concurrency, mcp]
- **Assignee**: red-transport
- **Related**: [ADR 0001](../adr/0001-spec-driven-dynamic-api-access.md)
- **Related code**: [`pkg/kcapi/kcapi.go`](../../pkg/kcapi/kcapi.go), [`pkg/kcapi/paging.go`](../../pkg/kcapi/paging.go), [`pkg/kcapi/invoke.go`](../../pkg/kcapi/invoke.go), [`pkg/mcpserver/server.go`](../../pkg/mcpserver/server.go), [`pkg/kcapi/reload_test.go`](../../pkg/kcapi/reload_test.go)
- **Closing commits**: `04414f6`

## Summary

Use one spec and runtime pair through authorization of the operation and all pages of its response.

## Details

Audit finding 18 at `738def5`.

Each page can read the current spec again. MCP also checks the verb separately from dispatch. A reload can change an operation between these steps.

## Acceptance Criteria

- [x] Pause after page one and reload a spec that moves the same operation ID. The remaining pages use the original path.
- [x] The next independent request uses the new path.
- [x] An MCP operation runs under the same spec that supplied its confirmation check.

## Out of Scope

- Changing the spec format or the confirmation policy.

## Notes

Verified by `TestAuditMCPListPinsCheckedOperationAcrossReload`.
