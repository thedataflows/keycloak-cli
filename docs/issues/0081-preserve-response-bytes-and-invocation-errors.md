---
type: Issue
title: Preserve response bytes and invocation errors
description: "A text reply that resembles JSON can change on output. Malformed JSON can suppress the received body and its original error."
tags: [issue, audit, invoke]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0081: Preserve response bytes and invocation errors

- **Type**: bug
- **Status**: done
- **Priority**: medium
- **Labels**: [audit, invoke]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#invoke)
- **Related code**: [`cmd/invoke.go:68–87`](../../cmd/invoke.go#L68-L87), [`pkg/mcpserver/server.go:233–249`](../../pkg/mcpserver/server.go#L233-L249), [`pkg/mcpserver/server.go:517–523`](../../pkg/mcpserver/server.go#L517-L523), [`pkg/mcpserver/server.go:591–598`](../../pkg/mcpserver/server.go#L591-L598), [`pkg/kcapi/invoke.go:173–181`](../../pkg/kcapi/invoke.go#L173-L181), [`pkg/output/output.go:55–61`](../../pkg/output/output.go#L55-L61)
- **Closing commits**: `e5d25c1`, `1720da7`

## Summary

A text reply that resembles JSON can change on output. Malformed JSON can suppress the received body and its original error.

## Details

A `text/plain` reply of `123` gains a newline on stdout. JSON-shaped text loses whitespace in MCP. A truncated body marked JSON goes to a JSON encoder, which can replace the original diagnostic. Respect an explicit media type, format only valid JSON and preserve the original error kind.

## Acceptance Criteria

- [x] CLI output preserves numeric text, spaced JSON-shaped text and a non-JSON download byte for byte. MCP preserves the text.
- [x] A malformed JSON reply returns the original text and original error. MCP marks it as an error with the normal kind and status when available.
- [x] Valid JSON still formats correctly. Empty successful responses still produce `null`.

## Out of Scope

- Changing how the raw API stores response bytes.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
