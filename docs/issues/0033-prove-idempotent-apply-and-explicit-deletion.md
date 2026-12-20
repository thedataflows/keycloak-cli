---
type: Issue
title: "ISSUE 0033: Prove idempotent apply and explicit deletion"
description: "Verify that a repeated apply preserves server state and that omission does not request deletion."
tags: [issue, conformance, apply]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0033: Prove idempotent apply and explicit deletion

- **Type**: task
- **Status**: done
- **Priority**: high
- **Labels**: [conformance, apply]
- **Assignee**: write-proof
- **Related**: [ADR 0002](../adr/0002-idempotent-apply-explicit-delete.md)
- **Related code**: [`pkg/manifest/conformance_apply_idempotent_test.go`](../../pkg/manifest/conformance_apply_idempotent_test.go)
- **Closing commits**: `928cd3b`

## Summary

Verify that a repeated apply preserves server state and that omission does not request deletion.

## Details

Run the offline checks with the Keycloak 26.6.2 and 26.7.4 specs.
Start with an empty realm. Compare exports before and after the second apply as well as the operation results. Check the same behavior on a disposable Keycloak realm.

## Acceptance Criteria

- [x] Apply the same manifest twice. The second apply reports zero creates and zero failures, makes no duplicate, and leaves an equal export.
- [x] Remove an object from the manifest and apply again. A read confirms that the object remains. After an explicit delete, a read confirms that it is absent.
- [x] Tests cover omitted nested defaults, zero values and write-only fields. Report writes separately from observed state and identify values that the server does not return.

## Out of Scope

- Storing plaintext secrets to infer the previous server state.

## Notes

The second live apply created nothing and had no failures. Four write-only values were sent again. The public exports matched. Reapplying the canonical export sent no writes. The offline credential test checked the hidden values.

Tests: `TestConformance_ApplyTwiceIsIdempotent`, `TestLive_ApplyTwiceAndRoundTrip`, `TestLive_OmittedObjectStaysAndDeleteIsExplicit`, `TestADRStoredAndOmittedZeroValues`, `TestADRWriteOnlyReplayAndRotation`.

See the [ADR conformance report](../adr/conformance-2026-12-20.md) for the commands, results and limits.
