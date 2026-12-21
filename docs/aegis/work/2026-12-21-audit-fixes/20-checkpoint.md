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

- Ledger: issues 0041, 0042, 0046, 0047, 0048, 0049, 0050, 0053, 0056, 0058, 0060 and 0067 are `in-progress` with assignee `lead`. All other issues, including 0039, are `open`.
- Batch 1: six acceptance tests are in preparation. Shared tasks: task-162 (0041), task-163 (0046), task-164 (0047), task-165 (0048), task-166 (0056), task-167 (0058).
- Source is unchanged, except issue 0067 (in progress).
- Issue 0067 RED, guarded live 26.6.2 run: `CI_RUN=^TestLive_ExportMatchesItsRealm$/^missing$` finds no matching child. The parent test passes, the output says "no tests to run" and the exit code is 0 (wrong). Evidence: `tmp/audit49-red-0067.log:1-12,87`. No OOM.
- Issue 0067 GREEN: After the one-line fix, the guard rejected the missing child on 26.6.2 and 26.7.1. Both jobs exited with status 1. Neither recorded an OOM event or an OOM kill. Evidence: `tmp/audit49-green-0067-2662-child.log:8-13,96` and `tmp/audit49-green-0067-2671-child.log:8-13,100`. Full live checks are pending.
- Batch 2 (0042, 0049, 0050, 0053, 0060, 0067) tests can start independently before the first batch 1 GREEN, after the RED snapshot. They must not test a moving file or change the same production file. Batches can overlap in read-only work and in independent test-only files.
- Architecture: use the existing ADRs. Changes that the issues need are approved within their scope, including the 0056 schema correction. No migration. No ADR change.
- No issue is closed. No work is complete.

## Next

1. The lead integrates the batch 1 tests and runs the guarded suites serially. The lead records each result in a new `90-evidence.md`.
2. Start the production fixes for batch 1 after the lead accepts the failing tests. Run each suite with the runner call in the [intent](10-intent.md#gates).
3. Start batch 2 to 9 in order, as the [intent](10-intent.md#batches) lists. The lead can change the batches after the RED results. Update this file after each batch.

## Risks

- Several issues name the same file. Obey the group ownership in the [intent](10-intent.md#owner-groups).
- Issues 0056, 0057, 0078 and 0081 can change MCP or output contracts. Ask for architecture review first.
- Issue 0039 is not part of this work.
