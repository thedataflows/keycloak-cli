---
type: Issue
title: Keep directory exports complete and free of stale manifests
description: "Do not leave a mixed set of old and new manifests that a later upload can import."
tags: [issue, audit, export]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0046: Keep directory exports complete and free of stale manifests

- **Type**: bug
- **Status**: done
- **Priority**: high
- **Labels**: [audit, export]
- **Assignee**: lead
- **Related**: [Diagnostic record](../aegis/work/2026-12-20-followups/audit-observations.md#other-notes-from-the-original-command-inspection), [ADR 0003](../adr/0003-idempotent-export-import-round-trip.md)
- **Related code**: [`pkg/output/output.go:343–376`](../../pkg/output/output.go#L343-L376), [`cmd/fetch.go:91–104`](../../cmd/fetch.go#L91-L104), [`pkg/manifest/manifest.go:924–959`](../../pkg/manifest/manifest.go#L924-L959)
- **Closing commits**: `6c4947c`, `ac60020`

## Summary

Do not leave a mixed set of old and new manifests that a later upload can import.

## Details

In the earlier directory test, Bob already existed. Exporting Alice and Bob stopped at Bob but left Alice on disk. A forced Alice-only export then succeeded and reloaded both users. Each file is written independently. Check the whole selection first and refuse ambiguous reuse, or publish a complete new set.

## Acceptance Criteria

- [x] A late name collision leaves the previous set unchanged. A failed write does not leave a partial upload source.
- [x] After a smaller export, loading the directory returns exactly the new resources and relationships, or the export rejects reuse before changing the directory.
- [x] Test a previous relationships file and a format change. Never delete unrelated files.

## Out of Scope

- Removing existing user files to make room for a new export.

## Notes

Repository audit at `1687f8f`. The linked diagnostic record describes earlier test runs. No new test ran in this audit.
