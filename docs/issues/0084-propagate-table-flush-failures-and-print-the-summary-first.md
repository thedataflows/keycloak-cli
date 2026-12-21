---
type: Issue
title: Propagate table flush failures and print the summary first
description: "A table can fail to reach the output stream while the command reports success. Comparison details can appear before the summary."
tags: [issue, audit, output]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0084: Propagate table flush failures and print the summary first

- **Type**: bug
- **Status**: in-progress
- **Priority**: medium
- **Labels**: [audit, output]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#compare)
- **Related code**: [`pkg/output/output.go:186–200`](../../pkg/output/output.go#L186-L200), [`pkg/output/output.go:211–242`](../../pkg/output/output.go#L211-L242), [`pkg/output/output.go:255–266`](../../pkg/output/output.go#L255-L266)
- **Closing commits**: none

## Summary

A table can fail to reach the output stream while the command reports success. Comparison details can appear before the summary.

## Details

The table buffers rows and defers the final flush without checking the result. Comparison also writes sections directly before that flush. Finish and check each table before returning or starting another section.

## Acceptance Criteria

- [ ] A writer that rejects the buffered table makes resource, apply and comparison output return errors.
- [ ] A comparison with details prints its summary first. A failed summary stops later sections.

## Out of Scope

- Changing table layout or structured output.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
