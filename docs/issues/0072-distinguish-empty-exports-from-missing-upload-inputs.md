---
type: Issue
title: Distinguish empty exports from missing upload inputs
description: "Reject directories with no supported input. Recognize an explicit empty export as a valid manifest."
tags: [issue, audit, upload]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0072: Distinguish empty exports from missing upload inputs

- **Type**: bug
- **Status**: in-progress
- **Priority**: medium
- **Labels**: [audit, upload]
- **Assignee**: lead
- **Related**: [Diagnostic record](../aegis/work/2026-12-20-followups/audit-observations.md#other-notes-from-the-original-command-inspection), [Command reference](../../README.md#upload), [ADR 0003](../adr/0003-idempotent-export-import-round-trip.md)
- **Related code**: [`cmd/upload.go:25–44`](../../cmd/upload.go#L25-L44), [`pkg/manifest/manifest.go:124–154`](../../pkg/manifest/manifest.go#L124-L154), [`pkg/manifest/manifest.go:924–959`](../../pkg/manifest/manifest.go#L924-L959), [`cmd/compare.go:32–38`](../../cmd/compare.go#L32-L38), [`pkg/manifest/manifest.go:969–983`](../../pkg/manifest/manifest.go#L969-L983), [`cmd/fetch.go:137–145`](../../cmd/fetch.go#L137-L145)
- **Closing commits**: none

## Summary

Reject directories with no supported input. Recognize an explicit empty export as a valid manifest.

## Details

The earlier diagnostic passed an empty directory. Upload returned success without requests. A directory with only unsupported files has the same result because the loader skips them. A job that points at the wrong directory can pass without applying anything. Conversely, the loader rejects the explicit `resources: []` that fetch emits for an empty selection. Detect whether a supported file and an array are present, not just the number of items.

## Acceptance Criteria

- [ ] An empty directory or a directory with only unsupported files, including TOML, fails before any API request or report replacement.
- [ ] A mixed input with at least one valid manifest still works. A relationship-only input is valid.
- [ ] An explicit empty JSON or YAML export loads and replays as a no-op with zero writes. An unrelated object is rejected.

## Out of Scope

- Adding support for new input formats.

## Notes

Repository audit at `1687f8f`. The linked diagnostic record describes earlier test runs. No new test ran in this audit.
