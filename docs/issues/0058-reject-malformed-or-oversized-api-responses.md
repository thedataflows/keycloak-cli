---
type: Issue
title: Reject malformed or oversized API responses
description: "Success responses can be accepted as complete after a null item, a second JSON value or a response beyond the size limit."
tags: [issue, audit, kcapi]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0058: Reject malformed or oversized API responses

- **Type**: bug
- **Status**: done
- **Priority**: high
- **Labels**: [audit, kcapi]
- **Assignee**: lead
- **Related**: [ADR 0001](../adr/0001-spec-driven-dynamic-api-access.md)
- **Related code**: [`pkg/kcapi/runtime.go:278–305`](../../pkg/kcapi/runtime.go#L278-L305), [`pkg/kcapi/runtime.go:396–420`](../../pkg/kcapi/runtime.go#L396-L420), [`pkg/kcapi/contracts.go:238–268`](../../pkg/kcapi/contracts.go#L238-L268), [`pkg/kcapi/paging.go:82–95`](../../pkg/kcapi/paging.go#L82-L95), [`pkg/kcapi/invoke.go:162–171`](../../pkg/kcapi/invoke.go#L162-L171), [`pkg/kcapi/runtime.go:856–859`](../../pkg/kcapi/runtime.go#L856-L859)
- **Closing commits**: `e5d25c1`, `f1ff0eb`

## Summary

Success responses can be accepted as complete after a null item, a second JSON value or a response beyond the size limit.

## Details

A single decode accepts `[] {"error":"incomplete"}` as an empty list. A 200 `null` decodes into a nil map or slice and can look like an existing object or empty page. Manifest reads have no byte cap at these decoders. Raw invocation also reads up to 10 MiB plus one on errors, versus 4 KiB on the other path. Check size, shape and end of input before using results.

## Acceptance Criteria

- [x] A 200 null item or null list, trailing text and a second value are errors. Preserve valid arrays, object routes, empty-body rules and 404 handling.
- [x] Reject an oversized object or collection page explicitly. Never use a partial result as a basis for a write.
- [x] Check bytes read from a large 500 response. Bound the error excerpt and preserve status and error kind.

## Out of Scope

- Changing the maximum number of items across valid pages.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
