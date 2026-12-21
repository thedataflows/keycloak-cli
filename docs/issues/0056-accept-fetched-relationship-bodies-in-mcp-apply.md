---
type: Issue
title: Accept fetched relationship bodies in MCP apply
description: "The inferred MCP input schema treats a raw JSON relationship body as a byte array. A valid role mapping can fail before apply."
tags: [issue, audit, mcp]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0056: Accept fetched relationship bodies in MCP apply

- **Type**: bug
- **Status**: in-progress
- **Priority**: high
- **Labels**: [audit, mcp]
- **Assignee**: lead
- **Related**: [MCP tool contracts](../design/mcp-server.md), [Command reference](../../README.md#relationship-manifest)
- **Related code**: [`pkg/mcpserver/server.go:118–127`](../../pkg/mcpserver/server.go#L118-L127), [`pkg/kcapi/types.go:24–33`](../../pkg/kcapi/types.go#L24-L33), [`vendor/github.com/modelcontextprotocol/go-sdk/mcp/server.go:400–420`](../../vendor/github.com/modelcontextprotocol/go-sdk/mcp/server.go#L400-L420), [`vendor/github.com/modelcontextprotocol/go-sdk/mcp/server.go:518–529`](../../vendor/github.com/modelcontextprotocol/go-sdk/mcp/server.go#L518-L529), [`vendor/github.com/google/jsonschema-go/jsonschema/infer.go:219–232`](../../vendor/github.com/google/jsonschema-go/jsonschema/infer.go#L219-L232), [`vendor/github.com/google/jsonschema-go/jsonschema/infer.go:382–396`](../../vendor/github.com/google/jsonschema-go/jsonschema/infer.go#L382-L396), [`vendor/github.com/google/jsonschema-go/jsonschema/infer.go:171–174`](../../vendor/github.com/google/jsonschema-go/jsonschema/infer.go#L171-L174)
- **Closing commits**: none

## Summary

The inferred MCP input schema treats a raw JSON relationship body as a byte array. A valid role mapping can fail before apply.

## Details

Send the documented role mapping with `data: [{"name":"admin-role"}]` through `kc_apply`. Schema inference sees a slice of bytes, not arbitrary JSON. The SDK validates before unmarshalling. Describe the data field as JSON at the tool boundary and keep the OpenAPI check in the service.

## Acceptance Criteria

- [ ] Fetch then apply a role mapping through an MCP session. The array of objects passes input validation unchanged.
- [ ] Exercise declared object and string payloads and a bodyless link. Invalid operation bodies still fail before a write.
- [ ] Without confirmation, no write is sent.

## Out of Scope

- Weakening manifest validation or changing the JSON manifest format.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
