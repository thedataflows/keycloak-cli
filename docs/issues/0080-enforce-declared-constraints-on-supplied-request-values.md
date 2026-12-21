---
type: Issue
title: Enforce declared constraints on supplied request values
description: "Explicit nulls, empty numeric parameters and duplicate set entries can pass validation against incompatible schemas."
tags: [issue, audit, kcapi]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0080: Enforce declared constraints on supplied request values

- **Type**: bug
- **Status**: in-progress
- **Priority**: medium
- **Labels**: [audit, kcapi]
- **Assignee**: lead
- **Related**: [ADR 0001](../adr/0001-spec-driven-dynamic-api-access.md)
- **Related code**: [`pkg/kcapi/contracts.go:566–591`](../../pkg/kcapi/contracts.go#L566-L591), [`pkg/kcapi/contracts.go:819–833`](../../pkg/kcapi/contracts.go#L819-L833), [`pkg/kcapi/invoke.go:329–356`](../../pkg/kcapi/invoke.go#L329-L356), [`pkg/kcapi/invoke.go:574–597`](../../pkg/kcapi/invoke.go#L574-L597), [`keycloak-oapi/26.7.4.spec.json:16078–16085`](../../keycloak-oapi/26.7.4.spec.json#L16078-L16085), [`keycloak-oapi/26.7.4.spec.json:16130–16143`](../../keycloak-oapi/26.7.4.spec.json#L16130-L16143), [`keycloak-oapi/26.7.4.spec.json:22182–22188`](../../keycloak-oapi/26.7.4.spec.json#L22182-L22188)
- **Closing commits**: none

## Summary

Explicit nulls, empty numeric parameters and duplicate set entries can pass validation against incompatible schemas.

## Details

A raw JSON `null` decodes to nil, skips optional body validation and is still sent. `max=` skips integer validation. The array validator checks size and elements but not `uniqueItems`, so duplicate supported locales pass. Track presence separately from value and enforce the declared constraints.

## Acceptance Criteria

- [ ] Reject explicit null for an optional non-nullable user object. Allow omission or null only where declared.
- [ ] Reject empty integer and boolean values, retain permitted empty strings and distinguish omitted parameters.
- [ ] Reject duplicate locales and equivalent objects with reordered keys only for unique arrays. Invalid requests never reach the server.

## Out of Scope

- Hard-coding rules for individual Keycloak operations.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
