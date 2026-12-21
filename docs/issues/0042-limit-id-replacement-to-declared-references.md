---
type: Issue
title: Limit ID replacement to declared references
description: "Do not rewrite descriptions, attributes, realm names or references from a different realm when server IDs change."
tags: [issue, audit, apply]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0042: Limit ID replacement to declared references

- **Type**: bug
- **Status**: in-progress
- **Priority**: high
- **Labels**: [audit, apply]
- **Assignee**: lead
- **Related**: [ADR 0003](../adr/0003-idempotent-export-import-round-trip.md)
- **Related code**: [`pkg/manifest/apply.go:135–136`](../../pkg/manifest/apply.go#L135-L136), [`pkg/manifest/apply.go:666–670`](../../pkg/manifest/apply.go#L666-L670), [`pkg/manifest/apply.go:1761–1814`](../../pkg/manifest/apply.go#L1761-L1814), [`pkg/manifest/admin_test.go:550–599`](../../pkg/manifest/admin_test.go#L550-L599), [`pkg/manifest/apply.go:1101–1110`](../../pkg/manifest/apply.go#L1101-L1110)
- **Closing commits**: none

## Summary

Do not rewrite descriptions, attributes, realm names or references from a different realm when server IDs change.

## Details

Use a flow with source ID `client-flow-id`. Give a client a binding to the flow and a description equal to that ID. A single map rewrites every matching string, including path parameters. Scope mappings by realm and target type. Only replace fields and parameters that identify the target.

## Acceptance Criteria

- [ ] Only the binding changes. The same text in a description, an attribute, a relationship label or a realm name stays literal.
- [ ] Two realms that reuse a source ID each resolve their own target and send requests to the intended realm.
- [ ] Retain legitimate nested and relationship ID replacements and replay without extra writes.

## Out of Scope

- Guessing new references from strings that look like IDs.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
