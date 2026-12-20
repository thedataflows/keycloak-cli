---
type: Issue
title: "ISSUE 0028: Read all pages of graph neighbors"
description: "Return every child of a paged collection in the graph command and MCP tool."
tags: [issue, graph, paging]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0028: Read all pages of graph neighbors

- **Type**: bug
- **Status**: done
- **Priority**: medium
- **Labels**: [graph, paging]
- **Assignee**: red-transport
- **Related**: [ADR 0001](../adr/0001-spec-driven-dynamic-api-access.md), [ADR 0004](../adr/0004-full-spec-object-coverage.md)
- **Related code**: [`pkg/kcapi/graph.go`](../../pkg/kcapi/graph.go), [`pkg/kcapi/paging.go`](../../pkg/kcapi/paging.go), [`cmd/graph.go`](../../cmd/graph.go), [`pkg/mcpserver/server.go`](../../pkg/mcpserver/server.go)
- **Closing commits**: `04414f6`

## Summary

Return every child of a paged collection in the graph command and MCP tool.

## Details

Audit finding 17 at `738def5`.

The neighbor walk invokes each collection once. A realm with 101 users can return only the first 100 and mark the edge as read.

## Acceptance Criteria

- [x] With 100 users on page one and one on page two, the walk returns 101 users and one walked edge.
- [x] The server receives offsets 0 and 100. A non-paged operation still uses a single request.

## Out of Scope

- Changing the graph vocabulary or adding new commands.

## Notes

Verified by `TestAuditNeighborsReadsEveryPage`.
