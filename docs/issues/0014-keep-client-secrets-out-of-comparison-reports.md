---
type: Issue
title: "ISSUE 0014: Keep client secrets out of comparison reports"
description: "Prevent a client secret from appearing in a report for a missing or different resource."
tags: [issue, security, compare]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0014: Keep client secrets out of comparison reports

- **Type**: bug
- **Status**: done
- **Priority**: critical
- **Labels**: [security, compare]
- **Assignee**: red-fields
- **Related**: [ADR 0003](../adr/0003-idempotent-export-import-round-trip.md)
- **Related code**: [`pkg/kcapi/identity.go`](../../pkg/kcapi/identity.go), [`pkg/kcapi/knowledge.go`](../../pkg/kcapi/knowledge.go), [`pkg/output/output.go`](../../pkg/output/output.go)
- **Closing commits**: `04414f6`

## Summary

Prevent a client secret from appearing in a report for a missing or different resource.

## Details

Audit finding 3 at `738def5`.

The bundled client schema calls the field `secret`. The client registry names `clientSecret`. Structured reports include the expected data of missing and mismatched clients.

## Acceptance Criteria

- [x] A test places a unique dummy value in `client.secret` and compares a missing client and a mismatched client. No JSON, YAML or table report contains the value.
- [x] Canonical client exports omit the secret. An explicit write still sends it.

## Out of Scope

- Changing token storage or the identity provider secret rule.

## Notes

Verified by `TestAuditClientSecretIsWriteOnly`.
