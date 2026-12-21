---
type: Issue
title: Keep generated realm and relationship files together
description: "A failure while writing relationships leaves the new realm with an old or missing relationship file."
tags: [issue, audit, generate]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0065: Keep generated realm and relationship files together

- **Type**: bug
- **Status**: in-progress
- **Priority**: high
- **Labels**: [audit, generate]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#generate)
- **Related code**: [`cmd/generate.go:68–87`](../../cmd/generate.go#L68-L87), [`cmd/generate.go:127–145`](../../cmd/generate.go#L127-L145)
- **Closing commits**: none

## Summary

A failure while writing relationships leaves the new realm with an old or missing relationship file.

## Details

Generate into a directory containing a valid pair with overwrite enabled. Let the second temporary file fail to write. The first rename has already replaced the realm. Prepare and close both files before publishing either. Restore the original pair on a recoverable publication failure.

## Acceptance Criteria

- [ ] Force a second-file preparation failure and a second-file replacement failure. The original pair remains usable in each case.
- [ ] A fresh destination does not retain one half of a failed generation. Successful output reloads as one complete selection.

## Out of Scope

- Guaranteeing atomic replacement of two files across a system crash.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
