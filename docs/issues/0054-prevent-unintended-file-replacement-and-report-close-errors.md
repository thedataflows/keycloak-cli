---
type: Issue
title: Prevent unintended file replacement and report close errors
description: "An output file created by another process can be truncated without an overwrite flag. Commands also ignore late file errors."
tags: [issue, audit, output]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0054: Prevent unintended file replacement and report close errors

- **Type**: bug
- **Status**: done
- **Priority**: high
- **Labels**: [audit, output]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#fetch)
- **Related code**: [`pkg/output/output.go:39–52`](../../pkg/output/output.go#L39-L52), [`pkg/output/output.go:378–386`](../../pkg/output/output.go#L378-L386), [`cmd/compare.go:62–70`](../../cmd/compare.go#L62-L70), [`cmd/fetch.go:105–116`](../../cmd/fetch.go#L105-L116), [`cmd/upload.go:77–87`](../../cmd/upload.go#L77-L87), [`cmd/generate.go:127–145`](../../cmd/generate.go#L127-L145)
- **Closing commits**: `6c4947c`, `ac60020`, `f1ff0eb`

## Summary

An output file created by another process can be truncated without an overwrite flag. Commands also ignore late file errors.

## Details

Two commands targeting the same path can both pass the existence check before either calls `os.Create`. The second create truncates the first file. Each caller also discards the close result, so a delayed write failure can look successful. Use exclusive creation when overwrite is off and return close errors for owned files. Generation also checks before renaming. Stage and close replacements before publication.

## Acceptance Criteria

- [x] Two writers without `--force` produce one complete file and one collision error. The losing writer cannot truncate the file.
- [x] Inject a close failure for single-file and directory output. Preserve write and close errors together.
- [x] Explicit overwrite still works. Never close standard output.
- [x] A failed forced write preserves the previous file. A competing generator cannot replace a file without `--overwrite`.

## Out of Scope

- Changing the format or applying a transaction to a group of files.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
