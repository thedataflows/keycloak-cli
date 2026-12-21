---
type: Issue
title: Allow invocation of verbs declared in an extended spec
description: "An operation can appear in the CLI listing yet be unreachable by path because the flag parser permits only five verbs."
tags: [issue, audit, invoke]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0085: Allow invocation of verbs declared in an extended spec

- **Type**: bug
- **Status**: in-progress
- **Priority**: medium
- **Labels**: [audit, invoke]
- **Assignee**: lead
- **Related**: [ADR 0001](../adr/0001-spec-driven-dynamic-api-access.md)
- **Related code**: [`cmd/invoke.go:24–27`](../../cmd/invoke.go#L24-L27), [`cmd/invoke.go:104–115`](../../cmd/invoke.go#L104-L115), [`pkg/kcapi/internal/spec.go:86–106`](../../pkg/kcapi/internal/spec.go#L86-L106), [`pkg/kcapi/invoke.go:408–422`](../../pkg/kcapi/invoke.go#L408-L422)
- **Closing commits**: none

## Summary

An operation can appear in the CLI listing yet be unreachable by path because the flag parser permits only five verbs.

## Details

Add a HEAD or OPTIONS operation without an operation ID to a test spec. The library enumerates the verb, but the CLI rejects it before checking the selected path. Validate the combination against the loaded contract instead of a fixed enum. This is an extension case, not a missing bundled operation.

## Acceptance Criteria

- [ ] List and invoke declared HEAD and OPTIONS operations by path without an operation ID.
- [ ] An undeclared verb fails without a request. Existing verbs and the GET default continue to work.

## Out of Scope

- Adding operations to a Keycloak release or allowing undeclared requests.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
