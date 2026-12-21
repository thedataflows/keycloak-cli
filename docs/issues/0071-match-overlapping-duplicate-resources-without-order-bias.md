---
type: Issue
title: Match overlapping duplicate resources without order bias
description: "The first compatible match can consume the only candidate for a more specific request."
tags: [issue, audit, compare]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0071: Match overlapping duplicate resources without order bias

- **Type**: bug
- **Status**: in-progress
- **Priority**: medium
- **Labels**: [audit, compare]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#compare)
- **Related code**: [`pkg/manifest/manifest.go:426–460`](../../pkg/manifest/manifest.go#L426-L460), [`pkg/manifest/manifest.go:796–807`](../../pkg/manifest/manifest.go#L796-L807)
- **Closing commits**: none

## Summary

The first compatible match can consume the only candidate for a more specific request.

## Details

Use two components named `directory`. One expected object requires `providerId: ldap`, the other `subType: a`. Both actual components use LDAP, with subtypes `a` and `b`. If the broader match consumes `a`, comparison reports a false mismatch. Allow reassignment inside duplicate-key groups.

## Acceptance Criteria

- [ ] Both orders of the expected and returned items match when a one-to-one pairing exists.
- [ ] An extra copy, a missing copy or an impossible pairing still fails. Ordered fields keep their order.

## Out of Scope

- Changing identity rules for unique resources.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
