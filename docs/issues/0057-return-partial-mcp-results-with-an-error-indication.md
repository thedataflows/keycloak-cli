---
type: Issue
title: Return partial MCP results with an error indication
description: "MCP can discard completed work or signal success after failed operations. Agents need both the data and the failure."
tags: [issue, audit, mcp]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0057: Return partial MCP results with an error indication

- **Type**: bug
- **Status**: in-progress
- **Priority**: high
- **Labels**: [audit, mcp]
- **Assignee**: lead
- **Related**: [MCP tool contracts](../design/mcp-server.md)
- **Related code**: [`pkg/mcpserver/server.go:307–314`](../../pkg/mcpserver/server.go#L307-L314), [`pkg/mcpserver/server.go:353–374`](../../pkg/mcpserver/server.go#L353-L374), [`pkg/mcpserver/server.go:393–405`](../../pkg/mcpserver/server.go#L393-L405), [`pkg/manifest/apply.go:269–281`](../../pkg/manifest/apply.go#L269-L281), [`pkg/kcapi/paging.go:44–49`](../../pkg/kcapi/paging.go#L44-L49)
- **Closing commits**: none

## Summary

MCP can discard completed work or signal success after failed operations. Agents need both the data and the failure.

## Details

A successful create followed by a failed one loses the report in stop mode. In continue mode `Failed` can be positive with a nil error. Required fetch failures also leave `isError` false. A list schema mismatch discards items returned with an error. Preserve each available result and set the error flag for incomplete work.

## Acceptance Criteria

- [ ] In both apply modes return prior successes, the failing entry, its cause and `isError: true`. No successful item appears to need a retry.
- [ ] A required collection 500 returns the available resources and an error. An optional 404 alone does not fail the tool.
- [ ] A list schema mismatch retains the returned items and typed error. Complete success keeps the existing response shape.

## Out of Scope

- Automatically retrying writes or making a partial response look complete.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
