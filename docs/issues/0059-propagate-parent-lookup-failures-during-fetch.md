---
type: Issue
title: Propagate parent lookup failures during fetch
description: "A parent filter can hide a failed lookup. A failed owner listing can also omit service-account users."
tags: [issue, audit, fetch]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0059: Propagate parent lookup failures during fetch

- **Type**: bug
- **Status**: in-progress
- **Priority**: high
- **Labels**: [audit, fetch]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#fetch)
- **Related code**: [`pkg/manifest/fetch.go:634–655`](../../pkg/manifest/fetch.go#L634-L655), [`pkg/manifest/fetch.go:704–708`](../../pkg/manifest/fetch.go#L704-L708), [`pkg/manifest/fetch.go:765–783`](../../pkg/manifest/fetch.go#L765-L783), [`cmd/fetch.go:62–87`](../../cmd/fetch.go#L62-L87)
- **Closing commits**: none

## Summary

A parent filter can hide a failed lookup. A failed owner listing can also omit service-account users.

## Details

Fetch protocol mappers with `--parent app`. A 403 on the client list becomes a request using `app` as an ID. A later optional 404 hides the 403. The owner expansion also discards errors from binding service-account parents. Only use a raw parent value when the spec has no listing operation.

## Acceptance Criteria

- [ ] A 403, 500 or malformed parent response is visible with and without a filter. Do not retry an unresolved name as an ID.
- [ ] An available raw path still works for a type without a listing operation.
- [ ] A failed client listing while expanding service-account users appears in the fetch failures. Optional missing accounts remain optional.

## Out of Scope

- Changing which accounts Keycloak permits the caller to read.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
