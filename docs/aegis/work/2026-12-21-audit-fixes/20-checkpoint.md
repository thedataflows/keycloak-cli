---
type: Checkpoint
title: Audit fixes checkpoint
description: Current state, next step and open risks for issues 0041 through 0089.
tags: [audit, issues, checkpoint]
timestamp: 2026-12-21T00:00:00Z
---

# Audit fixes checkpoint

Baseline: clean `main` at `1595d20`. See the [intent](10-intent.md) for groups, gates and the status lifecycle.

## State

- Ledger: issues 0041, 0046, 0047, 0048, 0056, 0058 and 0067 are `in-progress` with assignee `lead`. All other issues, including 0039, are `open`.
- Batch 1 (tests only) is in progress for the first six issues. Shared tasks: task-162 (0041), task-163 (0046), task-164 (0047), task-165 (0048), task-166 (0056), task-167 (0058). The lead runs a guarded negative live selector scenario for 0067 as an early RED exercise.
- No test result exists for this work. No issue is closed.

## Next

1. The lead integrates the batch 1 tests and runs the guarded suites serially. The lead records each result in a new `90-evidence.md`.
2. Start the production fixes for batch 1 after the lead accepts the failing tests.
3. Start batch 2 to 9 in order, as the [intent](10-intent.md#batches) lists. The lead can change the batches after the RED results. Update this file after each batch.

## Risks

- Several issues name the same file. Obey the group ownership in the [intent](10-intent.md#owner-groups).
- Issues 0056, 0057, 0078 and 0081 can change MCP or output contracts. Ask for architecture review first.
- Issue 0039 is not part of this work.
