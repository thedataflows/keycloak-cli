---
type: Issue
title: Publish one specification to all MCP tools
description: "A reload can leave raw API tools and manifest tools using different specifications."
tags: [issue, audit, mcp]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0078: Publish one specification to all MCP tools

- **Type**: bug
- **Status**: done
- **Priority**: medium
- **Labels**: [audit, mcp]
- **Assignee**: lead
- **Related**: [MCP tool contracts](../design/mcp-server.md)
- **Related code**: [`pkg/mcpserver/server.go:146–155`](../../pkg/mcpserver/server.go#L146-L155), [`pkg/mcpserver/server.go:409–422`](../../pkg/mcpserver/server.go#L409-L422), [`cmd/mcp.go:50–56`](../../cmd/mcp.go#L50-L56), [`pkg/kcapi/kcapi.go:158–178`](../../pkg/kcapi/kcapi.go#L158-L178), [`pkg/manifest/service.go:17–20`](../../pkg/manifest/service.go#L17-L20)
- **Closing commits**: `e5d25c1`, `f1ff0eb`, `1720da7`

## Summary

A reload can leave raw API tools and manifest tools using different specifications.

## Details

Raw reload publishes first. The manifest builder reads the file again, possibly after waiting for another operation. Replacing the file between reads can produce two versions even on success. A failed rebuild explicitly leaves the new raw version active. Build both from one loaded spec and publish only after both are ready.

## Acceptance Criteria

- [x] Replace the file between stages and verify that both tool families see the same version after success.
- [x] A failed rebuild keeps both previous versions. In-flight calls keep their original snapshot.

## Out of Scope

- Automatic file watching or changing tool permissions.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
