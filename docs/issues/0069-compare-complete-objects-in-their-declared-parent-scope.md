---
type: Issue
title: Compare complete objects in their declared parent scope
description: "An unchanged export can fail comparison because a brief read omits attributes or the comparison fetch selects a different parent."
tags: [issue, audit, compare]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0069: Compare complete objects in their declared parent scope

- **Type**: bug
- **Status**: in-progress
- **Priority**: medium
- **Labels**: [audit, compare]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#compare), [ADR 0003](../adr/0003-idempotent-export-import-round-trip.md)
- **Related code**: [`pkg/manifest/compare.go:23–29`](../../pkg/manifest/compare.go#L23-L29), [`pkg/manifest/compare.go:74–93`](../../pkg/manifest/compare.go#L74-L93), [`pkg/manifest/fetch.go:490–496`](../../pkg/manifest/fetch.go#L490-L496), [`pkg/manifest/fetch.go:1131–1146`](../../pkg/manifest/fetch.go#L1131-L1146), [`pkg/manifest/manifest.go:801–807`](../../pkg/manifest/manifest.go#L801-L807), [`pkg/manifest/fake_keycloak_test.go:586–597`](../../pkg/manifest/fake_keycloak_test.go#L586-L597)
- **Closing commits**: none

## Summary

An unchanged export can fail comparison because a brief read omits attributes or the comparison fetch selects a different parent.

## Details

The comparison omits full representation. Direct reads can replace depth children tagged with the realm parent, although the comparison key distinguishes them. A client-role-only selection starts with realm roles and cannot reach an omitted sibling client. Read complete objects and seed the required scopes without comparing lookup-only parents.

## Acceptance Criteria

- [ ] An unchanged full user or group with attributes matches. A changed attribute fails.
- [ ] A depth-one realm export matches its source when direct children are also fetched. Treat only the root parent as equivalent to no parent.
- [ ] A client role specified without its client matches under the named parent. Same-name realm and other client roles cannot satisfy it.

## Out of Scope

- Treating all parent scopes as equivalent.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
